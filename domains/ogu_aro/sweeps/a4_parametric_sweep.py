"""Offline A4 sweep. Run from the repository root with python3 -m and this module.

Project control boxes to planar zonotopes. Their upper chains encode actual
control programs (interpolate adjacent sign vectors), not outer polygons.
All coordinates, supporting lines, and optimality checks are exact.
"""

import csv
import json
from bisect import bisect_left, bisect_right
from dataclasses import dataclass
from fractions import Fraction as F
from itertools import accumulate
from math import ceil, floor, lcm
from pathlib import Path

from engine.certificates import make_certificate, verify_certificate
from verification.oracles.m0.pilot.checkers import a4_check as m0


ROOT = Path(__file__).resolve().parents[3]
M0 = ROOT / "verification/oracles/m0"
WAVE = ROOT / "verification/oracles/wave4-a4-closures/certificates"
PAPER = ROOT / "papers/tier1-ogu-aro-bridge"
DOSSIER = ROOT / "papers/dossiers/tier1-ogu-aro-bridge"
CASES = ("a4_printed", "a4_reconstructed_decimal")
EPS = F(1, 10**9)
GRID = 10**12


def require(condition, message):
    if not condition:
        raise ValueError(message)


class Chain:
    """Upper boundary of a planar control zonotope, left to right."""

    def __init__(self, columns, drift=(0, 0)):
        edges = sorted(((F(y, x), abs(x), y if x > 0 else -y, t, 1 if x > 0 else -1)
                        for t, (x, y) in enumerate(columns)),
                       reverse=True)
        self.x = list(accumulate((2*e[1] for e in edges), initial=drift[0]-sum(e[1] for e in edges)))
        self.y = list(accumulate((2*e[2] for e in edges), initial=drift[1]-sum(e[2] for e in edges)))
        self.slope = [e[0] for e in edges]
        self.order = [(e[3], e[4]) for e in edges]
        self.peak = self.x[self.y.index(max(self.y))]

    def height(self, x):
        require(self.x[0] <= x <= self.x[-1], "unreachable control displacement")
        i = min(bisect_right(self.x, x)-1, len(self.slope)-1)
        return self.y[i] + self.slope[i]*(x-self.x[i])

    def block(self, x):
        """Return the actual chronological controls on the exposed edge."""
        require(self.x[0] <= x <= self.x[-1], "coordinate outside the control chain")
        i = min(bisect_right(self.x, x)-1, len(self.slope)-1)
        theta = F(x-self.x[i], self.x[i+1]-self.x[i])
        u = [0]*len(self.order)
        for j, (t, sign) in enumerate(self.order):
            u[t] = sign * (1 if j < i else 2*theta-1 if j == i else -1)
        return tuple(u)


@dataclass(frozen=True)
class Cap:
    """q - p_y <= (intercept - numerator(k)*p_x) / denominator(k)."""
    k: F
    intercept: int
    index: int

    def value(self, x):
        return (self.intercept - self.k.numerator*F(x)) / self.k.denominator

    def meet(self, other):
        a, b = self.k, other.k
        return F(other.intercept*a.denominator - self.intercept*b.denominator,
                 b.numerator*a.denominator - a.numerator*b.denominator)


def lower_envelope(caps):
    lines, cuts = [], []
    for cap in sorted(caps, key=lambda c: c.k):
        while lines:
            cross = lines[-1].meet(cap)
            if not cuts or cuts[-1] < cross:
                cuts.append(cross)
                break
            lines.pop()
            cuts.pop()
        lines.append(cap)
    return lines, cuts


@dataclass(frozen=True)
class Point:
    r: int
    reward: F
    adr: F
    basis: str
    adr_rule: str
    rows: int
    x: F  # nominal prefix abscissa in physical units


class Plane:
    def __init__(self, name):
        require(name in CASES, "unknown coefficient set")
        self.name = name
        manifest = m0.parse_json((M0 / f"pilot/inputs/{name}.json").read_text())
        cert = m0.parse_json((M0 / f"artifacts/{name}.certificate.json").read_text())
        self.static = F(m0.check_certificate(manifest, cert)["exact_reward"])
        dyn = manifest["dynamics"]
        self.matrix = tuple(tuple(map(F, row)) for row in dyn["A"])
        self.static_block = tuple(map(F, cert["controls"]))
        require(dyn["E"] == dyn["B"], "half-zonotope shortcut requires E=B")
        self.n = dyn["horizon"]
        columns, drift = m0._effects([list(map(F, row)) for row in dyn["A"]],
                                     tuple(map(F, dyn["B"])), tuple(map(F, dyn["x0"])), self.n)
        # One integer lattice for all control effects, their half-widths, and drift.
        self.scale = 2*lcm(*(v.denominator for pt in [*columns, drift] for v in pt))
        self.c = [(int(x*self.scale), int(y*self.scale)) for x, y in columns]
        self.d = tuple(int(x*self.scale) for x in drift)
        # Before choosing any date, the all-zero noise path caps every reward;
        # M0 supplies a feasible ADR. Allow two outward-rounding grid units.
        self.adr_tolerance = (F(self.d[1]+sum(abs(y) for _, y in self.c), self.scale)
                              - self.static + F(2, GRID))
        slopes = [F(y, x) for x, y in self.c]
        require(len(set([*slopes, 0])) == self.n+1, "expected nonparallel oblique A4 generators")
        self.normals = []
        for i, k in enumerate([*slopes, F(0)]):
            support = list(accumulate((abs(k.denominator*y-k.numerator*x)
                                       for x, y in self.c), initial=0))
            self.normals.append((i, k, support))

    def solve(self, r):
        require(type(r) is int and 0 < r < self.n, "closure must be interior")
        pre = Chain(self.c[:r], self.d)
        suf = Chain(self.c[r:])
        px = (pre.x[-1]-pre.x[0])//4
        sx, sy = (sum(abs(c[j]) for c in self.c[r:])//2 for j in range(2))
        lo, hi = 2*self.scale+sx, 10*self.scale-sx
        left = max(pre.x[0], lo+px-suf.x[-1])
        right = min(pre.x[-1], hi-px-suf.x[0])
        require(left <= right and lo <= hi, "empty robust x projection")

        caps = []
        for i, k, support in self.normals[r:]:
            b = (hi if k > 0 else lo)*k.numerator - sy*k.denominator
            b += support[-1] - support[r] - support[r]//2
            caps.append(Cap(k, b, i))
        lines, cuts = lower_envelope(caps)

        # The objective is concave, linear between successive events. Find the
        # first point with nonpositive right derivative (or the right boundary).
        events = sorted({F(left), F(right), *(x for x in pre.x if left < x < right),
                         *(x for x in cuts if left < x < right)})
        for x in events:
            i, j = bisect_right(pre.x, x)-1, bisect_right(cuts, x)
            if x == right or pre.slope[i] <= lines[j].k:
                break
        i_left = max(0, bisect_left(pre.x, x)-1)
        j_left = bisect_left(cuts, x)
        require(x == left or pre.slope[i_left] >= lines[j_left].k, "negative left slope")
        # The two affine majorants meet at x. At an interior optimum mix
        # their normals to cancel stationarity; at a wall pay its multiplier.
        dl = pre.slope[i_left] - lines[j_left].k
        dr = pre.slope[min(i, len(pre.slope)-1)] - lines[j].k
        if left < x < right:
            weight = -dr/(dl-dr) if dl != dr else F(1)
            require(0 <= weight <= 1 and weight*dl+(1-weight)*dr == 0, "invalid dual")
        elif left < right:
            require((x == left and dr <= 0) or (x == right and dl >= 0), "invalid wall dual")
        y = pre.height(x)
        q = y + lines[j].value(x)
        # Original projected LP: both vertical faces and every oblique cap.
        # Cross-multiply once per row rather than rounding the candidate basis.
        v = q-y
        for cap in caps:
            a, b = cap.k.as_integer_ratio()
            require((cap.intercept*x.denominator - a*x.numerator)*v.denominator
                    >= b*v.numerator*x.denominator, "violated support row")

        # On a given fibre choose the upper-chain suffix closest to its peak
        # inside the tightened slab. Interpolating the two extremal x-fibre
        # controls instead gives a globally affine (usually restricted) rule.
        def suffix_height(z):
            lower, upper = max(suf.x[0], lo-z), min(suf.x[-1], hi-z)
            require(lower <= upper, "no viable suffix at observed coordinate")
            return suf.height(max(lower, min(upper, suf.peak)))

        ym, yp = suffix_height(x-px), suffix_height(x+px)
        slope = F(yp-ym, 2*px)
        support = F(sum(abs(slope.numerator*cx+slope.denominator*cy)
                        for cx, cy in self.c[:r]), 2*slope.denominator)
        chord = (y + F(ym+yp, 2) - sy - support)/self.scale
        reward = q/self.scale
        adr = max(self.static, chord)
        require(adr <= reward, "feasible ADR exceeds relaxation")
        if r in (67, 104):
            oracle = json.loads((WAVE / f"{self.name}-r{r}/certificate.json").read_bytes())
            require(F(oracle["lower"]) <= reward <= F(oracle["upper"]), "wave-4 disagreement")
        basis = f"{i_left}:{i}:{lines[j_left].index}:{lines[j].index}"
        edge = "left" if x == left else "right" if x == right else "interior"
        return Point(r, reward, adr, edge+":"+basis,
                     "x-chord" if chord > self.static else "M0", len(caps)+r+4, F(x,self.scale))

    def prefix(self, p, method="Exact ARO"):
        if method == "Static" or (method == "ADR" and p.adr_rule == "M0"):
            return self.static_block[:p.r]
        require(method in ("Exact ARO", "ADR"), "unknown policy class")
        return Chain(self.c[:p.r], self.d).block(p.x*self.scale)

    def suffix(self, p, state, method="Exact ARO"):
        """One whole block, given only the measured closure state and frozen plan."""
        r = p.r
        if method == "Static" or (method == "ADR" and p.adr_rule == "M0"):
            return self.static_block[r:]
        require(method in ("Exact ARO", "ADR"), "unknown policy class")
        u, v = map(F, state)
        for _ in range(self.n-r):
            u, v = (a*u+b*v for a, b in self.matrix)
        z = u*self.scale
        px = sum(abs(c[0]) for c in self.c[:r])//2
        sx = sum(abs(c[0]) for c in self.c[r:])//2
        x = p.x*self.scale
        require(abs(z-x) <= px, "observation outside certified horizontal projection")
        chain = Chain(self.c[r:])

        def action(s):
            low = max(chain.x[0], 2*self.scale+sx-s)
            high = min(chain.x[-1], 10*self.scale-sx-s)
            require(low <= high, "empty suffix slab")
            return chain.block(max(low, min(high, chain.peak)))

        if method == "Exact ARO":
            return action(z)
        theta = (z-x+px)/(2*px)
        return tuple((1-theta)*a+theta*b for a, b in zip(action(x-px), action(x+px), strict=True))

    def certificates(self, p):
        # Cost orientation. Publish outward rational bounds; exact values are
        # reconstructed from the LP basis, not parsed from decimal plot points.
        for method, opt_lower, feasible, rule in (
            ("Static", -self.static, -self.static, "M0"),
            ("ADR", -p.reward, -p.adr, p.adr_rule),
            ("Exact ARO", -p.reward, -p.reward, "upper-chain selector"),
        ):
            lo, hi = F(floor(opt_lower*GRID), GRID), F(ceil(feasible*GRID), GRID)
            tol = self.adr_tolerance if method == "ADR" else EPS
            cert = make_certificate(lo, hi, feasible, tol, "exact_reformulation",
                                    "certified_relaxation", rule)
            require(verify_certificate(cert).valid, "invalid two-sided certificate")
            yield method, cert


def render(rows):
    """Typeset the captured intervals; never recompute a data point for display."""
    tex = [r"\documentclass[tikz,border=4pt]{standalone}", r"\usepackage{pgfplots}",
           r"\pgfplotsset{compat=1.18}", r"\begin{document}\begin{tikzpicture}"]
    for panel, name in enumerate(CASES):
        title = ("Printed coefficients", "Reconstructed decimals")[panel]
        tex.append(r"\begin{axis}[width=14cm,height=5cm,xmin=1,xmax=119,ymin=1.35,ymax=3.05,"
                   r"ytick={1.5,2,2.5,3},"
                   r"axis lines=left,grid=major,grid style={gray!18},"
                   r"xtick={1,20,40,67,80,104,119},xlabel={Closure date $r$},"
                   r"ylabel={Guaranteed reward},legend columns=3,"
                   r"legend style={font=\small,draw=none,at={(0.5,1.01)},anchor=south},"
                   f"title={{{title}}},title style={{yshift=14pt}},at={{(0,{-6*panel}cm)}}]")
        adr = [row for row in rows if row["instance"] == name and row["method"] == "ADR"]
        band = " ".join(f"({row['r']},{float(-F(row[key])):.9f})"
                        for side, key in ((adr, "L"), (reversed(adr), "U")) for row in side)
        tex.append(rf"\addplot[forget plot,draw=none,fill=orange!16] coordinates {{{band}}}\closedcycle;")
        for method, color, key in (("Exact ARO", "blue!65!black,thick", "L"),
                                   ("ADR", "orange!85!black,dashed,thick", "U"),
                                   ("Static", "black,densely dotted,thick", "U")):
            points = " ".join(f"({row['r']},{float(-F(row[key])):.9f})" for row in rows
                              if row["instance"] == name and row["method"] == method)
            tex.extend([rf"\addplot[{color},no marks] coordinates {{{points}}};",
                        rf"\addlegendentry{{{method if method != 'ADR' else 'ADR feasible'}}}"])
        tex.append(r"\end{axis}")
    return "\n".join([*tex, r"\end{tikzpicture}\end{document}", ""])


def main():
    rows, anchors = [], []
    for name in CASES:
        model = Plane(name)
        for r in range(1, model.n):
            p = model.solve(r)
            for method, c in model.certificates(p):
                rows.append(dict(instance=name, r=r, method=method, L=str(c.lower_bound),
                                 U=str(c.upper_bound), residual=str(c.upper_bound-c.lower_bound),
                                 policy=c.upper_method, projected_rows=p.rows, basis=p.basis,
                                 closure_gain="zero" if p.reward == model.static else "positive",
                                 adr_status="exact" if p.adr == p.reward else "bounded"))
                if r in (67, 104) and method == "Exact ARO":
                    anchors.append(dict(instance=name, r=r, lower_bound=str(c.lower_bound),
                                        upper_bound=str(c.upper_bound), policy_value=str(c.policy_value),
                                        tolerance=str(EPS), taxonomy=c.taxonomy,
                                        lower_method=c.lower_method, upper_method=c.upper_method))
    with (DOSSIER / "phase_map.csv").open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    (DOSSIER / "certificates.json").write_text(json.dumps(anchors, indent=2)+"\n")
    (PAPER / "fig_phase_map.tex").write_text(render(rows))


if __name__ == "__main__":
    main()

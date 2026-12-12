"""Exact, offline replays for the thesis. No floating-point solver is needed."""
import csv
import hashlib
from fractions import Fraction as F
from functools import cache
from itertools import combinations, product
import json
from math import ceil, floor, gcd
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
# Import the offline oracles without the domain adapter and its optional PDF reader.
sys.path.insert(0, str(ROOT / "domains/ogu_aro"))
from program_b import coupled_adaptivity_solver as pulse
from program_b import frontier_benchmark_d200 as ring
from sweeps import a4_parametric_sweep as sweep

DATA = ROOT / "research"
PHASE = ROOT / "papers/dossiers/tier1-ogu-aro-bridge/phase_map.csv"
DIMS = (20, 50, 100, 150, 200)
SCALE_DIMS = (20, 40, 80, 120, 160, 200)
GRID = 10**12


def require(ok, message):
    if not ok:
        raise ValueError(message)


def csv_data(path):
    with path.open(encoding="ascii", newline="") as file:
        return list(csv.DictReader(file, strict=True))


def support_fans(case):
    """Independently reconstruct the A4 normal fans in the model's integer units."""
    # Pin the actual matrices, initial state and bounds, not just their filenames.
    c, s = (("0.9950", "0.0998") if case.name == "a4_printed" else
            ("0.9950041652780258", "0.09983341664682815"))
    c, s = F(c), F(s)
    require(case.matrix == ((c, s), (-s, c)) and case.n == 120,
            "Unexpected A4 dynamics")
    x, y = 1-c, s
    effects = []
    for _ in range(case.n):
        effects.append((case.scale*x, case.scale*y))
        x, y = c*x + s*y, -s*x + c*y
    x, y = F(0), F(1)
    for _ in range(case.n):
        x, y = c*x+s*y, -s*x+c*y
    require(effects[::-1] == case.c and case.d == (x*case.scale, y*case.scale),
            "A4 terminal columns or drift mismatch")
    require(all(x and y and x % 2 == y % 2 == 0 for x, y in case.c),
            "A4 column is axis-aligned or lacks an exact half-width")
    # h(-m,1) for all prefix lengths. Keep the denominator implicit.
    fans = {}
    for m in [F(0)] + [F(y, x) for x, y in case.c]:
        a, b = m.as_integer_ratio()
        support = [0]
        for x, y in case.c:
            support.append(support[-1] + abs(b*y - a*x))
        fans[m] = support
    require(len(fans) == case.n + 1, "Unexpected parallel A4 columns")
    return fans


def check_open_loop(model, fans):
    """Prove the static reference with its primal block and a single support line."""
    u = model.static_block
    require(len(u) == model.n and all(abs(v) <= 1 for v in u), "Infeasible static controls")
    dx, dy = model.d
    x = dx + sum(q * a for q, (a, _) in zip(u, model.c, strict=True))
    y = dy + sum(q * b for q, (_, b) in zip(u, model.c, strict=True))
    hx = F(sum(abs(a) for a, _ in model.c), 2)
    hy = F(sum(abs(b) for _, b in model.c), 2)
    lo, hi = 2*model.scale + hx, 10*model.scale - hx
    require(lo <= x <= hi, "Static block violates the robust terminal strip")
    cap = min(F(h[-1], m.denominator) + m*((hi if m > 0 else lo)-dx)
              for m, h in fans.items())
    require(y == dy + cap and y-hy == model.static*model.scale,
            "Static A4 primal and support-line bounds differ")


def active(lines):
    """Evaluate the lower envelope and all active slopes without sorting its cuts."""
    value = min(v for v, _ in lines)
    slopes = [s for v, s in lines if v == value]
    return value, min(slopes), max(slopes)


def check_planar_optimum(model, fans, point):
    """Validate a primal and slope dual independent of the chain search."""
    r, unit = point.r, model.scale
    pre, post = model.c[:r], model.c[r:]
    dx, dy = model.d
    x = point.x * unit
    A = sum(abs(v) for v, _ in pre)
    B = sum(abs(v) for v, _ in post)
    P = F(A, 2)
    lo, hi = 2*unit+B//2, 10*unit-B//2
    sy = F(sum(abs(w) for _, w in post), 2)
    left, right = max(dx-A, lo+P-B), min(dx+A, hi-P+B)
    require(lo <= hi and left <= x <= right and P > 0, "Infeasible A4 abscissa")
    prefix, caps, lower, upper = [], [], [], []
    for i, m in enumerate(fans):
        a, b = m.as_integer_ratio()
        h = fans[m]
        if i and i <= r:
            prefix.append((dy+(h[r]+a*(x-dx))/b, m))
        else:
            wall = hi if a > 0 else lo
            base = h[-1]-h[r] + a*(wall-x)
            caps.append(((base-h[r]//2)/b-sy, -m))
            lower.append((base+a*P)/b)
            upper.append((base-a*P)/b)
    y, right_pre, left_pre = active(prefix)
    value, right_cap, left_cap = active(caps)
    dr, dl = right_pre + right_cap, left_pre + left_cap
    require(y+value == unit*point.reward and
            (x == right or dr <= 0) and (x == left or dl >= 0), "A4 support/dual mismatch")
    if left < x < right and dl != dr:
        weight = -dr/(dl-dr)
        require(0 <= weight <= 1 and weight*dl+(1-weight)*dr == 0, "A4 dual multiplier")
    # Independent active faces for the worked examples. Column indices start at zero.
    if r in (64, 67):
        indices = {F(v, u): i for i, (u, v) in enumerate(model.c)}
        first = {indices[m] for val, m in prefix if val == y}
        second = {indices.get(-m) for val, m in caps if val == value}
        if r == 64:
            printed = model.name == "a4_printed"
            require(left < x < right and dl > 0 > dr and
                    (first, second) == (({33}, {64, 96}) if printed else ({2, 33}, {96})),
                    "Wrong active faces at date 64")
        else:
            require(x == left == lo + P - B and dr < 0 and
                    (first, second) == ({33}, {68}), "Wrong wall optimum at date 67")
    # Interpolate whole suffix programs at the extreme observed abscissas.
    u, v = min(lower), min(upper)
    slope = (v-u)/(2*P)
    a, b = slope.as_integer_ratio()
    penalty = F(sum(abs(a*xx+b*yy) for xx, yy in pre), 2*b)
    chord = (y+(u+v)/2-sy-penalty)/unit
    require(point.adr == max(model.static, chord) <= point.reward,
            "A4 feasible ADR witness mismatch")


@cache
def phase_results():
    paper = ROOT / "corpus/our_papers/A4_Дмитрук_2022.pdf"
    require(hashlib.sha256(paper.read_bytes()).hexdigest() ==
            "4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420",
            "Wrong Dmitruk Example 1 version")
    rows = csv_data(PHASE)
    by_key = {(row["instance"], int(row["r"]), row["method"]): row for row in rows}
    require(len(rows) == len(by_key) == 714, "Unexpected A4 grid")
    values = {}
    for name in ("a4_printed", "a4_reconstructed_decimal"):
        model = sweep.Plane(name)
        fans = support_fans(model)
        check_open_loop(model, fans)
        pts = {}
        for r in range(1, 120):
            p = model.solve(r)
            check_planar_optimum(model, fans, p)
            pts[r] = p
            require((p.reward > model.static if r < 104 else p.reward == model.static) and
                    (p.adr == p.reward if r == 1 or r >= 104 else p.adr < p.reward),
                    f"Unexpected phase {name} {r}")
            for kind, low, high, policy in (("Static", model.static, model.static, "M0"),
                                          ("ADR", p.adr, p.reward, p.adr_rule),
                                          ("Exact ARO", p.reward, p.reward, "upper-chain selector")):
                row = by_key[name, r, kind]
                L, U = F(-ceil(high*GRID), GRID), F(-floor(low*GRID), GRID)
                require((F(row["L"]), F(row["U"]), F(row["residual"])) == (L, U, U-L)
                        and (row["policy"], row["basis"], int(row["projected_rows"])) ==
                        (policy, p.basis, p.rows)
                        and row["closure_gain"] == ("positive" if r < 104 else "zero")
                        and row["adr_status"] == ("bounded" if 2 <= r <= 103 else "exact"),
                        f"Wrong A4 row {name} {r} {kind}")
        require(pts[67].reward > pts[68].reward > max(p.reward for r, p in pts.items() if r not in (67, 68))
                and pts[89].reward-pts[89].adr >
                max(p.reward-p.adr for r, p in pts.items() if r != 89), "Wrong A4 extrema")
        values[name] = (model.static, pts)
    return values


def ring_costs(d, dates):
    m0 = adr = p7 = 0
    for t in range(1, 9):
        s = max((v for v in dates if v <= t), default=0)
        h = t-s
        m0 += 2*d*t
        adr += d*(t+max(0, h-s))
        p7 += 2*d*h + 2*max(0, s-h)
    return m0, adr, p7


@cache
def ring_segments(d, T):
    """Value of [s,u). Check the explicit LP witness at every possible stage."""
    require(d >= 2 and T >= 1, "Invalid ring")
    arcs = {}
    for s in range(T+1):
        affine = lifted = 0
        for t in range(s, T+1):
            if t == 0:
                arcs[0, 1] = (0, 0)
                continue
            h = t-s

            def pair(v):
                return max(0, h+v) + max(0, h-v)

            # With a=0 and b=1 both individual reserves are exact by definition.
            # Check the affine majorant of their sum at every breakpoint.
            c, beta = 2*h, F(max(0, s-h), s) if s else F(0)
            knots = {-s, 0, s} | {v for v in (-h, h) if abs(v) <= s}
            require(all(pair(v) <= c + beta*abs(v) for v in knots), "Invalid ring LP row")
            price, excess = beta, 0
            require(price >= 0 and excess >= 0 and price+excess >= beta, "Ring dual sign")
            upper = d*c + 2*s*price + s*d*excess
            # A repeated unit pulse has exactly two neighbours with reading s.
            lower = 2*pair(s) + (d-2)*pair(0)
            require(lower == upper, "Ring LP bound differs from the aligned path")
            lifted += lower
            # The affine pair at the zero history costs its endpoint average.
            affine += d*F(pair(-s) + pair(s), 2)
            arcs[s, t+1] = (affine, lifted)
    return arcs


def ring_minima(d, T, budget):
    """Optimise the two lists of segment costs separately, with lexical ties."""
    require(0 <= budget <= T, "Invalid measurement budget")
    arcs = ring_segments(d, T)

    @cache
    def best(s, remaining, column):
        if remaining == 0:
            return arcs[s, T+1][column], ()
        choices = []
        for u in range(s+1, T+2-remaining):
            tail, dates = best(u, remaining-1, column)
            choices.append((arcs[s, u][column] + tail, (u, *dates)))
        return min(choices)

    return best(0, budget, 0), best(0, budget, 1)



@cache
def ring_grid():
    """Replay the archive and minimize each policy class separately over dates."""
    archive = json.loads((DATA / "FRONTIER_D200_CERTIFICATES.json").read_text())["records"]
    lookup = {(r["d"], r["budget"], r["schedule"], r["method"]): r for r in archive}
    require(len(lookup) == len(archive) == 108, "Unexpected ring archive")
    results = {}
    for d, b in product(DIMS, (1, 2, 3)):
        costs = {dates: ring_costs(d, dates) for dates in combinations(range(1, 9), b)}
        adr, p7 = (min(costs, key=lambda ds: (costs[ds][k], ds)) for k in (1, 2))
        require(ring_minima(d, 8, b) == ((costs[adr][1], adr), (costs[p7][2], p7)),
                "Schedule recurrence differs from direct enumeration")
        ties = [ds for ds in costs if costs[ds][2] == costs[p7][2]]
        choices = ring.schedules(d, 8, b)
        require(choices["optimal"] == p7 == choices["uniform"], "P7 optimization mismatch")
        for schedule, dates in choices.items():
            for kind, value in zip(("M0", "ADR", "P7_lifted"), costs[dates], strict=True):
                cert = ring.certificate(d, 8, dates, kind)
                require(cert["L"] == cert["U"] == value and cert["row_checks"] == d*8,
                        "Ring stage mismatch")
                if d != 150:
                    old = lookup[d, b, schedule, kind]
                    require(tuple(old["dates"]) == dates and
                            all(old[k] == v for k, v in cert.items()), "Wrong archived ring witness")
        greedy = choices["greedy"]
        if d == 200 and b == 3:
            require(ties == [(2, 4, 6), (2, 4, 7), (2, 5, 7)], "Wrong P7 tie list")
        results[d, b] = (p7, adr, greedy, costs[p7], costs[adr][1], costs[greedy][2])
    return results


def ccg_trace():
    """Recreate each restricted master, its separation and first missed tag."""
    cert = pulse.solve(200, 2)
    require(cert.verify() and (cert.L, cert.U, cert.static_value, cert.gain) == (1, 1, 200, 199),
            "Invalid P6 certificate")
    for adaptive, log in ((False, cert.static_search), (True, cert.adaptive_search)):
        require((log.cuts, log.master_solves, log.separated_rows) == ((0, 1, 2), 4, 12),
                "Wrong P6 log")
        incumbent = 200
        for k in range(4):
            active = log.cuts[:k]
            levels = []
            for tag in range(3):
                seen = tag in (active if adaptive else active[:2])
                levels.append(max(abs(199*z - (199*z if seen else 0) + e)
                                  for z, e in product((-1, 1), repeat=2)))
            low = 1 if adaptive or k <= 2 else 200
            worst = max(levels)
            incumbent = min(worst, incumbent)
            add = levels.index(worst) if worst > low else None
            require(add == (log.cuts[k] if k < 3 else None) and low <= incumbent,
                    "Wrong P6 separation")
            yield adaptive, k, active, low, tuple(levels), incumbent, add


def intercept(m, budget, t, r):
    """Check the scalar optimum by primal and dual witnesses, including g=M-H=0."""
    g, M, H = (min(budget, m*i) for i in (r, t, t-r))
    den = g + M - H
    a = min(1, F(M, den)) if den else 0
    # Two lower bounds: slope <= 1, and a convex mixture cancelling slope.
    low = H
    if den:
        weight = F(g, den)
        require(0 <= weight <= 1 and (1-weight)*g == weight*(M-H), "Bad lag dual")
        low = max(low, weight*M)
    # A worst path fills the larger service coefficients first.
    service = H + (1-a)*min(m*r, budget-H)
    require(0 <= a <= 1 and max(g*a, service) == low, "Wrong affine row")
    return low


def scale_value(d, T, m, budget, kind):
    n = T-1
    total = d*(d+1)//2
    if kind == "lifted_adr":
        # Accumulate B^T c by routing each customer's weight to the m sources.
        column = [0]*d
        for i in range(d):
            for h in range(m):
                column[(i+h) % d] += i+1
        weights = sorted(((n-s)*v for s in range(n) for v in column), reverse=True)
        price = weights[budget-1] if budget else max(weights, default=0)
        value = sum(weights[:budget])
        require(value == budget*price + sum(max(0, v-price) for v in weights),
                "Wrong budget dual")
        return value, (d*n, 1, d*n)
    lag = {"static": 0, "adr": n, "lag_adr": 1}[kind]
    value = 2 * total * sum(intercept(m, budget, t, min(t, lag)) for t in range(1, T))
    # Each dated, visible column adds one slope, two excess variables,
    # two support rows and eight nonzeros. A hidden group adds one bound.
    visible = m*n if lag else 0
    hidden = n-lag
    return value, (3*n+3*visible+hidden, 2*n+2*visible+hidden, 4*n+8*visible+3*hidden)


def check_scale():
    for method in ("static", "adr", "lag_adr", "lifted_adr"):
        require(scale_value(3, 2, 2, 0, method)[0] == 0, "Zero budget must give zero cost")
    rows = csv_data(DATA / "ASTRA_S1_SCALE.csv")
    require(len(rows) == 72, "Unexpected supply archive")
    totals = {}
    for row in rows:
        d, T, m, gamma = (int(row[k]) for k in ("d", "T", "m", "gamma"))
        require(m == min((j for j in range(2, d) if gcd(j, d) == 1), key=lambda j: (abs(2*j-d), j))
                and gamma == m*(T-1)//2, "Supply routing or budget mismatch")
        kind = row["policy"]
        value, size = scale_value(d, T, m, gamma, kind)
        require(tuple(int(row[k]) for k in ("LP_vars", "LP_rows", "LP_nnz")) == size and
                F(row["L"]) == F(row["U"]) == value, f"Wrong supply certificate {d} {T} {kind}")
        totals[d, T, kind] = value
    require(set(totals) == set(product(SCALE_DIMS, (10, 20, 30),
                                      ("static", "lag_adr", "adr", "lifted_adr"))),
            "Incomplete supply grid")
    # Direct ternary vertices on tiny integer budgets. No projection or LP solver.
    for m, t in product((1, 2), (1, 2, 3)):
        for r, G in product(range(t+1), range(m*t+1)):
            b = intercept(m, G, t, r)
            vertices = [z for z in product((-1, 0, 1), repeat=m*t) if sum(map(abs, z)) <= G]
            samples = {(sum(z[m*(t-r):]), max(0, sum(z))) for z in vertices}
            slopes = {F(y-w, x-v) for (x, y), (v, w) in combinations(samples, 2) if x != v} | {F(0)}
            require(b == min(max(y-a*x for x, y in samples) for a in slopes),
                    "Small-budget separation failed")
    return totals


if __name__ == "__main__":
    results = phase_results()
    print("A4: 238 primal/dual optima, 714 plot rows, maxima 67, runners-up 68, widest ADR 89")
    print("Ring:", len(ring_grid())*9, "certificates; 460 schedules, 30 class minima and 220 LP stage witnesses")
    print("P6:", len(list(ccg_trace())), "masters, 24 tag checks")
    print("Supply:", len(check_scale()), "exact values and LP sizes; small vertex controls passed")

import csv
import json
from fractions import Fraction as F
from itertools import product

import pytest

from domains.ogu_aro.sweeps import a4_parametric_sweep as sweep
from engine.certificates import verify_certificate


@pytest.mark.parametrize("name", sweep.CASES)
def test_oracle_anchors(name):
    model = sweep.Plane(name)
    saved = json.loads((sweep.DOSSIER / "certificates.json").read_bytes())
    for r in (1, 67, 104, 119):
        point = model.solve(r)
        assert model.static <= point.adr <= point.reward
        for _, cert in model.certificates(point):
            assert verify_certificate(cert).valid
        if r in (67, 104):
            anchor = json.loads((sweep.WAVE / f"{name}-r{r}/certificate.json").read_bytes())
            assert F(anchor["lower"]) <= point.reward <= F(anchor["upper"])
            [entry] = [p for p in saved if (p["instance"], p["r"]) == (name, r)]
            assert F(entry["policy_value"]) == -point.reward
        if r == 104:
            assert point.reward == model.static
    with pytest.raises(ValueError):
        model.solve(120)


def test_published_grid_and_certificates():
    with (sweep.DOSSIER / "phase_map.csv").open() as stream:
        rows = list(csv.DictReader(stream))
    grid = [(name, r, method) for name in sweep.CASES for r in range(1, 120)
            for method in ("Static", "ADR", "Exact ARO")]
    assert [(p["instance"], int(p["r"]), p["method"]) for p in rows] == grid
    data = iter(rows)
    for name in sweep.CASES:
        model = sweep.Plane(name)
        for r in range(1, model.n):
            point = model.solve(r)
            for _, cert in model.certificates(point):
                p = next(data)
                assert (F(p["L"]), F(p["U"])) == (cert.lower_bound, cert.upper_bound)
                assert F(p["residual"]) == verify_certificate(cert).optimality_gap
                assert p["basis"] == point.basis
                assert p["policy"] == cert.upper_method and int(p["projected_rows"]) == point.rows
                assert (p["closure_gain"] == "zero") == (point.reward == model.static)
                assert (p["adr_status"] == "exact") == (point.reward == point.adr)
    assert sweep.render(rows) == (sweep.PAPER / "fig_phase_map.tex").read_text()


def test_causal_blocks_in_original_dynamics():
    name = "a4_printed"
    model = sweep.Plane(name)
    point = model.solve(2)
    dyn = json.loads((sweep.M0 / f"pilot/inputs/{name}.json").read_bytes())["dynamics"]
    A = [list(map(F, row)) for row in dyn["A"]]
    B, E = (tuple(map(F, dyn[k])) for k in ("B", "E"))

    def step(x, u, w):
        return tuple(a*x[0]+b*x[1]+bi*u+ei*w for (a, b), bi, ei in zip(A, B, E, strict=True))

    for method, guarantee in (("ADR", point.adr), ("Exact ARO", point.reward)):
        rewards = []
        for noise in product((F(-1, 2), F(1, 2)), repeat=2):
            x = (0, 1)
            for u, w in zip(model.prefix(point, method), noise, strict=True):
                x = step(x, u, w)
            block = model.suffix(point, x, method)
            assert len(block) == 118 and max(map(abs, block)) <= 1
            for u in block:
                x = step(x, u, 0)
            sx, sy = (F(sum(abs(c[j]) for c in model.c[2:]), 2*model.scale) for j in range(2))
            assert 2+sx <= x[0] <= 10-sx
            rewards.append(x[1]-sy)
        assert min(rewards) == guarantee

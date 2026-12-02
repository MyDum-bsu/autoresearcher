"""Independent small unreduced scenario LP, budget controls, and the live scale grid."""
import csv
import itertools
import json
from fractions import Fraction as F
from pathlib import Path

import numpy as np
import pytest
from scipy.optimize import linprog

from domains.ogu_aro.program_b import scale_benchmark_d20_200 as scale


def _scenario_value(model, length, *, lift=False, knockout=False):
    """No orbit ties, sign pairing, slope bounds, or constant-cost constraint.

    Integral G: vertices in each orthant are signed zero/one paths. For the
    nonlinear lift these scenarios give a relaxation (sufficient as a lower check).
    """
    d, T, G, m = (model[k] for k in ("d", "T", "gamma", "m"))
    rows, n, deleted = [], 1, None  # column 0: free worst-cost epigraph
    for t in range(1, T):
        for i in range(d):
            for sign in (-1, 1):
                start = d*max(0, t-length)
                width = 1+d*t-start+(d if lift else 0)
                rows.append((t, i, sign, start, slice(n, n+width)))
                if (t, i, sign) == (2, 0, 1) and start == 0:
                    deleted = n+1  # input (s=0,j=0) belongs to region 0
                n += width
    A, b = [], []
    for path in itertools.product((-1, 0, 1), repeat=d*(T-1)):
        if sum(map(abs, path)) > G:
            continue
        total = np.zeros(n)
        total[0] = -1
        for t, i, sign, start, sl in rows:
            routed = [sum(path[d*s+(j+k) % d] for s in range(t) for k in range(m))
                      for j in range(d)]
            phi = [1, *path[start:d*t]]
            if lift:
                phi.extend(map(abs, routed))
            row = np.zeros(n)
            row[sl] = phi
            A.append(-row)
            b.append(-max(0, sign*routed[i]))
            total += (i+1)*row
        A.append(total)
        b.append(0)
    bounds = [(None, None)]*n
    if knockout:
        assert deleted is not None
        bounds[deleted] = (0, 0)
    sol = linprog([1]+[0]*(n-1), A_ub=A, b_ub=b, bounds=bounds, method="highs")
    assert sol.success, sol.message
    return sol.fun


def test_full_scenario_lp_and_a_necessary_entry():
    r = scale.benchmark(3, 3, gamma=2)
    for name, lag, lift in (("static", 0, False), ("adr", 2, False),
                            ("lag_adr", 1, False), ("lifted_adr", 2, True)):
        cert = r["methods"][name]
        assert F(cert["L"]) == F(cert["U"])
        assert _scenario_value(r, lag, lift=lift) == pytest.approx(float(F(cert["L"])))
    assert r["dimensions"]["necessary_raw_support_at_least"] == 24
    assert _scenario_value(r, 2, knockout=True) > float(F(r["methods"]["adr"]["U"])) + 1e-6


def test_global_budget_not_scalar_replicas_and_box_control():
    tight = scale.benchmark(5, 4, gamma=3, lag=2)
    loose = scale.benchmark(5, 4, gamma=15, lag=3)
    # Enumerate all positive triples using direct routed path costs, not slot weights.
    B = np.array([[int((j-i) % 5 < 2) for j in range(5)] for i in range(5)])
    assert np.linalg.matrix_rank(B) == 5
    costs = []
    for slots in itertools.combinations(range(15), 3):
        z = np.zeros(15, dtype=int)
        z[list(slots)] = 1
        demand = z.reshape(3, 5).cumsum(axis=0) @ B.T
        costs.append(int((abs(demand) @ np.arange(1, 6)).sum()))
    assert max(costs) == F(tight["methods"]["lifted_adr"]["L"])
    assert F(tight["product_of_site_projections_control"]["excess_over_joint_lifted"]) > 0
    assert loose["product_of_site_projections_control"]["excess_over_joint_lifted"] == "0"
    assert loose["sparsification_gap_lag_minus_dense"]["U"] == "0"
    assert loose["dimensions"]["necessary_raw_support_at_least"] == 0
    # Non-half-integral elimination in a visible/hidden window.
    assert F(tight["methods"]["lag_adr"]["row_witnesses"][-1]["intercept"]) == F(9, 4)


def test_live_default_grid(capsys):
    scale.main([])
    records = [json.loads(line) for line in capsys.readouterr().out.splitlines()]
    assert [(r["d"], r["T"]) for r in records] == list(itertools.product(
        (20, 40, 80, 120, 160, 200), (10, 20, 30)))
    csv_path = Path(__file__).resolve().parents[3] / 'research' / 'ASTRA_S1_SCALE.csv'
    with csv_path.open(newline='') as f:
        rows = list(csv.DictReader(f))
    assert len(rows) == 4 * len(records)
    archived = {(int(v['d']), int(v['T']), v['policy']): v for v in rows}
    for r in records:
        values = {}
        for name, cert in r["methods"].items():
            values[name] = F(cert["L"])
            assert values[name] == F(cert["U"]) and cert["width"] == cert["tolerance"] == "0"
            lp = cert["lp"]
            assert lp["method"] == "highs" and lp["status"] == 0
            assert lp["variables"] > 0 and lp["nnz"] >= lp["inequalities"] > 0
            assert lp["objective"] == pytest.approx(float(values[name]), rel=1e-9)
            v = archived[r['d'], r['T'], name]
            assert (v['L'], v['U']) == (cert['L'], cert['U'])
            assert (int(v['m']), int(v['gamma'])) == (r['m'], r['gamma'])
            assert tuple(int(v[k]) for k in ('LP_vars', 'LP_rows', 'LP_nnz')) == (
                lp['variables'], lp['inequalities'], lp['nnz'])
            assert (int(v['raw_support_lower']), int(v['raw_support_upper'])) == (
                r['dimensions']['necessary_raw_support_at_least'],
                r['dimensions']['dense_witness_raw_support'])
        assert values["static"] > values["lag_adr"] > values["adr"] > values["lifted_adr"]
        gap = r["sparsification_gap_lag_minus_dense"]
        assert F(gap["L"]) == values["lag_adr"]-values["adr"] == F(gap["U"])
        class_gap = r["policy_class_gap_adr_minus_lifted"]
        assert F(class_gap["L"]) == values["adr"]-values["lifted_adr"] == F(class_gap["U"])
        dims = r["dimensions"]
        assert r["methods"]["lifted_adr"]["lp"]["variables"] == dims["joint_uncertainty"]
        assert 0 < dims["necessary_raw_support_at_least"] <= dims["dense_witness_raw_support"]
        assert dims["dense_witness_raw_support"] < dims["raw_adr_slope_slots"]


@pytest.mark.parametrize("args", [(2, 3), (3, 1), (3, 2, 4), (3, 3, 0), (3, 2, 1, 2)])
def test_invalid_instance(args):
    with pytest.raises(ValueError):
        scale.benchmark(*args)


def test_inherited_level_four_is_value_exact_not_a_nested_class():
    from domains.ogu_aro.program_b import p7_causal_lifting as p7

    # In one dimension, level 3 contains |x|. The inherited level 4 on the
    # box is a single simplex: matching both endpoint values forces y(0)=1.
    ys = {(-F(1),): (F(1),), (F(1),): (F(1),)}
    feature = p7._lifting_features(3, (F(0),))
    assert feature[-1] == 0
    assert p7._eval_simplicial_pwa('box', 1, ys, (F(0),)) == (F(1),)

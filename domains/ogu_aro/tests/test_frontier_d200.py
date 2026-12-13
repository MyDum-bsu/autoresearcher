"""Offline replay of the generator hierarchy and its ring-integrator frontier."""
import csv
import itertools
import json
import re
import subprocess
import sys
from fractions import Fraction
from pathlib import Path

import pytest

from domains.ogu_aro.program_b import frontier_benchmark_d200 as bench

ROOT = Path(__file__).resolve().parents[3]
LEAN = ROOT / 'verification/lean/AroProofs'
CSV = 'FRONTIER_D200_BENCHMARK.csv'
JSON = 'FRONTIER_D200_CERTIFICATES.json'
SCRIPT = ROOT / 'domains/ogu_aro/program_b/frontier_benchmark_d200.py'
METHODS = ('M0', 'ADR', 'P7_lifted')


def test_generator_kernel_manifest():
    prefix = 'AroProofs.P7GeneratorHierarchy.'
    inv = (LEAN / 'Inventory.lean').read_text()
    names = re.findall(r'^#print axioms ' + re.escape(prefix) + r'(\w+)$', inv, re.M)
    assert {'feature_dimension_bound', 'lifted_policy_causal', 'worst_case_monotone'} <= set(names)
    source = (LEAN / 'P7GeneratorHierarchy.lean').read_text()
    assert not re.search(r'\b(sorry|admit|axiom|unsafe|sorryAx)\b', source)
    assert sorted(names) == sorted(re.findall(r'^theorem (\w+)', source, re.M))
    audit = (ROOT / 'scripts/verify_lean_axioms.sh').read_text()
    assert all('``' + prefix + n in audit for n in names)


def oracle(d, T, dates, method):
    # Rowwise lower bounds: indistinguishable hidden innovations (all methods),
    # opposite observed prefixes (ADR), or the common routed +e_0 path (P7).
    cost = 0
    for t in range(1, T + 1):
        s = max((0, *(u for u in dates if u <= t))) if method != 'M0' else 0
        h = t - s
        if method == 'P7_lifted':
            for x in [s, s] + [0] * (d - 2):
                cost += max(0, h + x) + max(0, h - x)
        else:
            cost += d * (h + s + max(0, h - s))
    return cost


def test_frontier_replay(tmp_path):
    assert (ROOT / 'research' / CSV).is_file(), 'certified frontier table is absent'
    subprocess.run([sys.executable, str(SCRIPT), '--output-dir', str(tmp_path)], check=True)
    for name in (CSV, JSON):
        raw = (tmp_path / name).read_bytes()
        assert raw.isascii() and raw == (ROOT / 'research' / name).read_bytes()
        assert b'/home/' not in raw and b'/tmp/' not in raw
    payload = json.loads((tmp_path / JSON).read_text())
    assert set(payload) == {'schema', 'records'} and payload['schema'] == 'ring-frontier-v1'
    with (tmp_path / CSV).open(newline='') as stream:
        reader = csv.DictReader(stream)
        assert reader.fieldnames == ['d', 'T', 'budget', 'schedule', 'dates', 'method',
                                     'features', 'row_checks', 'L', 'U']
        rows = list(reader)
    keys = set(itertools.product((20, 50, 100, 200), (1, 2, 3),
                                 ('optimal', 'uniform', 'greedy'), METHODS))
    for row, rec in zip(rows, payload['records'], strict=True):
        d, T, b, mode, method = (rec[k] for k in ('d', 'T', 'budget', 'schedule', 'method'))
        assert set(rec) == set(row) | {'stages'} and T == 8
        keys.remove((d, b, mode, method))
        dates = rec['dates']
        assert len(set(dates)) == b and all(1 <= u <= T for u in dates)
        assert {**{k: str(rec[k]) for k in row}, 'dates': ';'.join(map(str, dates))} == row
        assert rec['L'] == oracle(d, T, dates, method) == rec['U']
        assert rec['features'] == {'M0': 0, 'ADR': d, 'P7_lifted': d + 2*d}[method]
        assert rec['row_checks'] == T*d and len(rec['stages']) == T
        for t, stage in enumerate(rec['stages'], 1):
            s = max([0] + [u for u in dates if method != 'M0' and u <= t])
            h = t - s
            assert (stage['t'], stage['observed_date'], stage['hidden_radius']) == (t, s, h)
            fields = {'t', 'observed_date', 'hidden_radius', 'L', 'U'}
            assert stage['L'] == stage['U'] == (oracle(d, t, dates, method) -
                                                 oracle(d, t-1, dates, method))
            if method == 'P7_lifted':
                assert set(stage) == fields | {'knot'} and stage['knot'] == -h
            else:
                assert set(stage) == fields | {'bias', 'slope'}
                bias, slope = (Fraction(stage[k]) for k in ('bias', 'slope'))
                assert 2*d*bias == stage['U']
                assert all(bias + slope*v >= max(0, h+v) for v in (-s, s))
        assert sum(stage['L'] for stage in rec['stages']) == rec['L']
        assert sum(stage['U'] for stage in rec['stages']) == rec['U']
        if method == 'P7_lifted':
            assert oracle(d, T, dates, 'M0') > oracle(d, T, dates, 'ADR') > rec['U']
            if mode == 'optimal':
                assert rec['U'] == min(oracle(d, T, s, method) for s in
                                       itertools.combinations(range(1, T + 1), b))
    assert not keys


def test_schedule_boundaries_and_insertion_oracle():
    for d, T in itertools.product((2, 3, 20), range(1, 7)):
        universe = range(1, T+1)
        greedy = ()
        for b in range(T+1):
            schedules = bench.schedules(d, T, b)
            def rank(s):
                return oracle(d, T, s, 'P7_lifted'), s
            candidates = itertools.combinations(universe, b)
            assert schedules['optimal'] == min(candidates, key=rank)
            assert schedules['uniform'] == tuple(i*(T+1)//(b+1) for i in range(1, b+1))
            if b:
                greedy = min((tuple(sorted((*greedy, u))) for u in universe if u not in greedy), key=rank)
            assert schedules['greedy'] == greedy
            for dates, m in itertools.product(schedules.values(), METHODS):
                cert = bench.certificate(d, T, dates, m)
                assert cert['L'] == oracle(d, T, dates, m) == cert['U']


@pytest.mark.parametrize('dates', [None, (0,), (3,), (2, 1), (1, 1), (True,)])
def test_reject_invalid_information_schedule(dates):
    with pytest.raises(ValueError, match='dates'):
        bench.certificate(2, 2, dates, 'ADR')

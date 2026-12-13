"""Exact frontier for a ring of d coupled multi-agent integrators.

Run: python3 domains/ogu_aro/program_b/frontier_benchmark_d200.py --output-dir research
At each date t=1,...,T the state increments by B z_t, (Bz)_i=z_i+z_{i-1}
(cyclic), with a fresh ||z_t||_1 <= 1. Only at a purchased closure do we
observe the whole current state before acting. At each site allocate two
nonnegative reserves y+ and y- covering x_t and -x_t respectively. Minimize
worst total reserve over sites and dates. M0 ignores all measurements; ADR
may use the entire measured history. Schedules optimize P7 on this same
instance (optimal by segment DP, greedy by best single insertion).

If the latest observation was x_s, the unseen radius per site is h=t-s.
Each reserve must majorize f(+/- x_s,i) with f(v)=(h+v)_+. These row tests
are necessary even if their worst hidden suffixes differ: no observation
intervenes. P7 uses precisely those hinges (2d signed generators, one knot
per generator). Sum of the two rows is 2h+(|v|-h)_+. Since ||x_s||_inf<=s
and ||x_s||_1<=2s, the excess summed over sites is at most 2(s-h)_+ by
the secant on [0,s]. Repeated z=e_0 attains the upper bound at all dates.

For ADR use the chord between f(-s) and f(s). The two opposite chords
have constant sum. Conversely, for EACH row the histories of repeated +e_i
and -e_i average to the zero history, even at earlier closures. Thus every
feasible affine row at zero costs at least the mean of its two endpoint
requirements. The common zero path pays all these lower bounds. M0 is
the same calculation with s=0. All certificates use integer/rational
arithmetic. row_checks counts actual site/date witness checks, not seconds;
with fixed horizon/budget this replay scales linearly in d. No scenario
or vertex enumeration is used in the benchmark or schedule optimizer.
"""
import argparse
import csv
import json
from fractions import Fraction
from functools import cache
from pathlib import Path


METHODS = ('M0', 'ADR', 'P7_lifted')
FIELDS = ('d', 'T', 'budget', 'schedule', 'dates', 'method', 'features', 'row_checks', 'L', 'U')


def _check_instance(d, T):
    if type(d) is not int or d < 2 or type(T) is not int or T < 1:
        raise ValueError('require d >= 2 and T >= 1')


def schedules(d, T, budget):
    """Fixed-budget P7 schedules; ties use lexicographically first dates."""
    _check_instance(d, T)
    if type(budget) is not int or not 0 <= budget <= T:
        raise ValueError('require 0 <= budget <= T')

    # segment[s][end] is the total cost from s through end-1, including
    # the observed date but excluding the next closure. Date zero costs zero.
    segment = []
    for s in range(T + 1):
        row = [0] * (T + 2)
        for t in range(s, T + 1):
            h = t - s
            row[t + 1] = row[t] + 2*d*h + 2*max(0, s-h)
        segment.append(row)

    @cache
    def best(s, remaining):
        if not remaining:
            return segment[s][T + 1], ()
        candidates = []
        for u in range(s + 1, T + 2 - remaining):
            cost, tail = best(u, remaining - 1)
            candidates.append((segment[s][u] + cost, (u,) + tail))
        return min(candidates)

    def value(dates):
        boundaries = (0, *dates, T + 1)
        return sum(segment[s][u] for s, u in zip(boundaries, boundaries[1:]))

    greedy = ()
    for _ in range(budget):
        trials = (tuple(sorted((*greedy, j))) for j in range(1, T + 1) if j not in greedy)
        greedy = min(trials, key=lambda trial: (value(trial), trial))
    uniform = tuple(i * (T+1) // (budget+1) for i in range(1, budget+1))
    return {'optimal': best(0, budget)[1], 'uniform': uniform, 'greedy': greedy}


def certificate(d, T, dates, method):
    """Replay an attainable lower bound and a continuum upper bound per date."""
    _check_instance(d, T)
    if (not isinstance(dates, (tuple, list)) or
            any(type(t) is not int or not 1 <= t <= T for t in dates) or
            list(dates) != sorted(set(dates))):
        raise ValueError('dates must be strictly increasing integers in [1,T]')
    if method not in METHODS:
        raise ValueError('unknown policy class')
    z = [1] + [0]*(d-1)
    increment = [a + z[i-1] for i, a in enumerate(z)]
    state = observed = [0]*d
    s = checks = 0
    stages = []
    for t in range(1, T+1):
        state = [x + b for x, b in zip(state, increment)]
        if method != 'M0' and t in dates:
            observed, s = state, t
        h = t - s
        bottom, top = max(0, h-s), h+s
        stage = {'t': t, 'observed_date': s, 'hidden_radius': h}
        lifted = method == 'P7_lifted'
        if lifted:
            # The norm secant also covers s=0 without division.
            stage['knot'] = -h
            upper = 2*d*h + 2*max(0, s-h)
        else:
            bias = Fraction(bottom + top, 2)
            slope = Fraction(top - bottom, 2*s) if s else 0
            stage.update(bias=str(bias), slope=str(slope))
            # The affine upper witness dominates both linear pieces on the
            # entire interval iff it dominates them at both endpoints.
            if any(bias + slope*v < max(0, h+v) for v in (-s, s)):
                raise ArithmeticError('infeasible chord')
            upper = 2*d*bias
        lower = 0
        for x in observed:
            positive, negative = max(0, h+x), max(0, h-x)
            if lifted:
                lower += positive + negative  # cost forced at the aligned pulse
            else:
                lower += bottom + top  # two midpoint inequalities on zero history
                if bias + slope*x < positive or bias - slope*x < negative:
                    raise ArithmeticError('reserve violated on pulse path')
            checks += 1
        if lower != upper:
            raise ArithmeticError('primal and adversarial certificates disagree')
        stages.append(dict(stage, L=lower, U=int(upper)))
    features = {'M0': 0, 'ADR': d, 'P7_lifted': d+2*d}[method] if dates else 0
    return dict(features=features, row_checks=checks, stages=stages,
                L=sum(t['L'] for t in stages), U=sum(t['U'] for t in stages))


def export(directory):
    records = []
    T = 8
    for d in (20, 50, 100, 200):
        for budget in (1, 2, 3):
            for name, dates in schedules(d, T, budget).items():
                group = [dict(d=d, T=T, budget=budget, schedule=name, dates=dates,
                              method=m, **certificate(d, T, dates, m)) for m in METHODS]
                if not (group[0]['L'] > group[1]['U'] and group[1]['L'] > group[2]['U']):
                    raise ArithmeticError('policy classes not strictly separated')
                records.extend(group)
    directory.mkdir(parents=True, exist_ok=True)
    with (directory / 'FRONTIER_D200_BENCHMARK.csv').open('w', encoding='ascii', newline='') as f:
        writer = csv.DictWriter(f, FIELDS, lineterminator='\n')
        writer.writeheader()
        for rec in records:
            writer.writerow({**{k: rec[k] for k in FIELDS}, 'dates': ';'.join(map(str, rec['dates']))})
    payload = {'schema': 'ring-frontier-v1', 'records': records}
    (directory / 'FRONTIER_D200_CERTIFICATES.json').write_text(
        json.dumps(payload, indent=2) + '\n', encoding='ascii')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument('--output-dir', type=Path, required=True)
    export(parser.parse_args().output_dir)

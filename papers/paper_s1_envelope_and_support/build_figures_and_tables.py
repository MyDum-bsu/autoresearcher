#!/usr/bin/env python3
"""Replay the ring certificates, render the pinned sweeps and typeset the paper offline."""
import argparse
import csv
import hashlib
from fractions import Fraction
import json
import os
import shutil
import subprocess
import sys
import tempfile
from itertools import product
from pathlib import Path

PAPER = Path(__file__).resolve().parent
ROOT = PAPER.parents[1]
sys.path.insert(0, str(ROOT))
from domains.ogu_aro.program_b.frontier_benchmark_d200 import METHODS, certificate, schedules

DIMS = (20, 50, 100, 200)
BUDGETS = (1, 2, 3)
DESIGNS = ('optimal', 'uniform', 'greedy')


def frontier():
    research = ROOT / 'research'
    with (research / 'FRONTIER_D200_BENCHMARK.csv').open(newline='') as stream:
        rows = list(csv.DictReader(stream))
    payload = json.loads((research / 'FRONTIER_D200_CERTIFICATES.json').read_text())
    if payload['schema'] != 'ring-frontier-v1':
        raise ValueError('Unexpected certificate schema')
    values = {}
    for row, rec in zip(rows, payload['records'], strict=True):
        d, t, b, design, method = (rec[k] for k in ('d', 'T', 'budget', 'schedule', 'method'))
        key = (d, b, design, method)
        if key in values or d not in DIMS or b not in BUDGETS or t != 8:
            raise ValueError('Duplicate or unexpected frontier key')
        dates = schedules(d, t, b)[design]
        witness = certificate(d, t, dates, method)
        if (rec['dates'] != list(dates) or any(rec[k] != v for k, v in witness.items())
                or row != {k: (';'.join(map(str, dates)) if k == 'dates' else str(v))
                           for k, v in rec.items() if k != 'stages'}):
            raise ValueError(f'Certificate mismatch: {key}')
        values[key] = rec['U']
    if values.keys() != set(product(DIMS, BUDGETS, DESIGNS, METHODS)):
        raise ValueError('Incomplete grid')
    return values


def table(v):
    lines = [r'\begin{tabular}{rrrrrrr}\toprule',
             r' & & & \multicolumn{2}{c}{Optimal / uniform} & \multicolumn{2}{c}{Greedy} \\',
             r'\cmidrule(lr){4-5}\cmidrule(lr){6-7}',
             r'$d$ & Purchases & Static & Affine & Lifted & Affine & Lifted \\ \midrule']
    for d in DIMS:
        for b in BUDGETS:
            def costs(design):
                return [v[d, b, design, m] for m in METHODS]
            opt, greedy = costs('optimal'), costs('greedy')
            if costs('uniform') != opt or greedy[0] != opt[0]:
                raise ValueError('Schedules cannot share a table column')
            lines.append(' & '.join(map(str, [d, b, *opt, *greedy[1:]])) + r' \\')
        lines.append(r'\addlinespace')
    return '\n'.join(lines + [r'\bottomrule\end{tabular}', ''])


def figure(v):
    lines = [r'\begin{tikzpicture}\begin{axis}[width=.84\linewidth,height=5cm,',
             r'axis lines*=left,xlabel={Purchased observations},ylabel={Total reserve},',
             r'xmin=.95,xmax=3.65,ymin=0,ymax=16000,xtick={1,2,3},scaled ticks=false,',
             r'ytick={0,4000,8000,12000,16000},ymajorgrids,grid style={black!12}]']
    for method, style, name in zip(METHODS, ('black,dashed', 'blue!65!black', 'teal!80!black'),
                                   ('Static', 'Affine', 'Lifted'), strict=True):
        coords = ' '.join(f'({b},{v[200,b,"optimal",method]})' for b in BUDGETS)
        lines.append(r'\addplot[thick,mark=*,' + style + '] coordinates {' + coords +
                     r'} node[right]{' + name + '};')
    return '\n'.join(lines + [r'\end{axis}\end{tikzpicture}', ''])


# Timings are observations, not reproducible outputs of an exact solver.
# Pin the measured files, including non-timing columns, before any formatting.
SOURCES = {
    'scale': ('research/ASTRA_S1_SCALE.csv', '6adde094cf1e89c2a4546ccdc35b86f5b3f392865ba5898041af573aa9fc38eb'),
    'phase': ('papers/tier2a-closure-scheduling/phase_map.csv', '4320c01fe43f082dfba68374b5327f09bdf59c58e1f6827668ff01b0c0328111'),
    'memory': ('papers/tier2a-closure-scheduling/memory_tradeoff.csv', '68f11e7709aee17403cb77138eded88a93b01a820b61f47a92650952397be056'),
}


def records(name):
    rel, digest = SOURCES[name]
    raw = (ROOT / rel).read_bytes()
    if hashlib.sha256(raw).hexdigest() != digest:
        raise ValueError(f'Unrecognized {name} measurements')
    return list(csv.DictReader(raw.decode('ascii').splitlines()))


def tabulate(head, rows):
    return '\n'.join([r'\begin{tabular}{' + 'r'*len(head) + r'}\toprule',
                      ' & '.join(head) + r' \\ \midrule',
                      *[' & '.join(map(str, row)) + r' \\' for row in rows],
                      r'\bottomrule\end{tabular}', ''])


def plot(xlabel, ylabel, series, options=''):
    lines = [r'\begin{tikzpicture}\begin{axis}[width=.91\linewidth,height=4.7cm,',
             r'axis lines*=left,ymajorgrids,grid style={black!12},legend columns=2,',
             r'legend style={draw=none,font=\scriptsize,at={(.5,1.02)},anchor=south},',
             f'xlabel={{{xlabel}}},ylabel={{{ylabel}}},{options}]']
    styles = ('black,mark=o', 'blue!65!black,mark=triangle', 'teal!80!black,mark=square', 'brown,mark=diamond')
    for (name, xy), style in zip(series, styles):
        coords = ' '.join(f'({x},{y})' for x, y in xy)
        lines += [rf'\addplot[thick,{style}] coordinates {{{coords}}};', rf'\addlegendentry{{{name}}}']
    return '\n'.join(lines + [r'\end{axis}\end{tikzpicture}', ''])


def measured_assets():
    scale, phase, memory = map(records, ('scale', 'phase', 'memory'))
    if any(Fraction(r['L']) != Fraction(r['U']) for r in scale + memory):
        raise ValueError('Open interval in a single-value table')
    for r in phase:
        if r['r'] and len({Fraction(r[key]) for key in ('L', 'U', 'adaptive_L', 'adaptive_U', 'brute_value')}) != 1:
            raise ValueError('Scheduling witnesses disagree')
    for r in memory:
        loss = Fraction(r['T']) * Fraction(r['a']) / 2**int(r['bits'])
        if loss != Fraction(r['loss_U']) or loss + Fraction(r['d']) != Fraction(r['U']):
            raise ValueError('Quantization certificate mismatch')
    methods = ('static', 'lag_adr', 'adr', 'lifted_adr')
    names = ('Static', 'Lag one', 'Affine', 'Lifted')
    for field, title, filename, factor in [('LP_vars', 'Variables', 'size', 1),
                                           ('linprog_s', 'Solve time (ms)', 'time', 1000)]:
        series = [(name, [(r['d'], format(float(r[field])*factor, '.6g')) for r in scale
                          if r['T'] == '30' and r['policy'] == m]) for name, m in zip(names, methods)]
        yield f'figures/{filename}.tex', plot('Sites', title, series, 'ymode=log')
    for m, name in zip(methods, ('static', 'lag', 'affine', 'lifted')):
        rows = [(r['d'], r['T'], r['L'], r['LP_vars'], r['LP_rows'], r['LP_nnz'], r['nit'],
                 f"{float(r['linprog_s'])*1000:.1f}") for r in scale if r['policy'] == m]
        yield f'tables/{name}.tex', tabulate(('$d$', '$T$', '$L=U$', 'Vars', 'Rows', 'NNZ', 'Iter', 'ms'), rows)
    sweep = [r for r in phase if r['r']]
    regimes = ('decoupled', 'shift_bottleneck')
    for key, name in zip(regimes, ('additive', 'shift')):
        rows = [(r['T'], r['r'], r['chosen_dates'].replace(';', ','), r['L'], r['uniform_L'],
                 r['greedy_L'], r['bb_nodes']) for r in sweep if r['regime'] == key]
        yield f'tables/{name}.tex', tabulate(('$T$', '$r$', 'Dates', 'Opt.', 'Even', 'Greedy', 'Nodes'), rows)
    yield 'figures/phase.tex', plot('Horizon', 'Worst cost', [(name, [(r['T'], float(Fraction(r[key])))
        for r in sweep if r['regime'] == regimes[1] and r['r'] == '2'])
        for name, key in [('Best pair', 'L'), ('Even', 'uniform_L'), ('Greedy', 'greedy_L')]])
    yield 'tables/defect.tex', tabulate(('Pattern', '$V_0$', '$V_i$', '$V_j$', '$V_{ij}$', 'Defect'),
        [(name, *(r[c] for c in ('V_empty','V_i','V_j','V_ij','defect'))) for name, r in
         zip(('Early scalar','Late scalar','Four-state shift'), (r for r in phase if not r['r']), strict=True)])
    series = []
    rows = []
    for t in ('1', '3', '5', '10'):
        group = sorted((r for r in memory if r['T'] == t), key=lambda r: (int(r['bits']), -Fraction(r['epsilon'])))
        series.append(('$T='+t+'$', [(r['bits'], float(Fraction(r['loss_U']))) for r in group if r['dyadic_boundary']=='1']))
        rows.append([t, *(r['bits'] for r in group if r['dyadic_boundary']=='0'),
                     *(r['loss_U'] for r in group if r['dyadic_boundary']=='1')])
    yield 'figures/memory.tex', plot('Retained bits', 'Excess cost', series, 'ymode=log,log basis y=2,xtick={0,2,4,6,8}')
    yield 'tables/memory.tex', tabulate(('$T$', '$b^*(1/20)$', *[f'$b={i}$' for i in range(9)]), rows)


def build(out):
    data = frontier()
    for rel, text in [('tables/ring.tex', table(data)), ('figures/ring.tex', figure(data)), *measured_assets()]:
        path = out / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding='ascii')
    if shutil.which('pdflatex'):
        with tempfile.TemporaryDirectory() as tmp:
            work = Path(tmp)
            shutil.copyfile(PAPER / 'main.tex', work / 'main.tex')
            shutil.copy(PAPER / 'references.bib', work)
            for sub in ('tables', 'figures'):
                shutil.copytree(out / sub, work / sub)
            env = dict(os.environ, SOURCE_DATE_EPOCH='946684800', FORCE_SOURCE_DATE='1')
            latex = ['pdflatex', '-no-shell-escape', '-halt-on-error', '-interaction=nonstopmode', 'main.tex']
            for cmd in (latex, ['bibtex', 'main'], latex, latex):
                subprocess.run(cmd, cwd=work, env=env, check=True)
            shutil.copyfile(work / 'main.pdf', out / 'main.pdf')


if __name__ == '__main__':
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--output-dir', type=Path, default=PAPER)
    build(ap.parse_args().output_dir)

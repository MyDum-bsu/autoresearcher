#!/usr/bin/env python3
"""Rebuild the exact ring frontier and (if available) typeset the paper."""
import argparse
import csv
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


def build(out):
    data = frontier()
    for rel, text in [('tables/ring.tex', table(data)), ('figures/ring.tex', figure(data))]:
        path = out / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding='ascii')
    if shutil.which('pdflatex'):
        with tempfile.TemporaryDirectory() as tmp:
            work = Path(tmp)
            shutil.copyfile(PAPER / 'main.tex', work / 'main.tex')
            for sub in ('tables', 'figures'):
                (work / sub).mkdir()
                shutil.copyfile(out / sub / 'ring.tex', work / sub / 'ring.tex')
            env = dict(os.environ, SOURCE_DATE_EPOCH='946684800', FORCE_SOURCE_DATE='1')
            for _ in range(2):
                subprocess.run(['pdflatex', '-no-shell-escape', '-halt-on-error',
                                '-interaction=nonstopmode', 'main.tex'], cwd=work, env=env, check=True)
            shutil.copyfile(work / 'main.pdf', out / 'main.pdf')


if __name__ == '__main__':
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--output-dir', type=Path, default=PAPER)
    build(ap.parse_args().output_dir)

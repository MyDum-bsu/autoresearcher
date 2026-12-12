"""Check and typeset the BSU manuscript, offline. No third-party Python packages."""
import argparse
from collections import Counter
import csv
from decimal import Decimal
from fractions import Fraction
from itertools import groupby, product
from math import ceil, floor
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory


HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
CHAPTERS = ('ch1_survey', 'ch2_bridge_formal', 'ch3_adaptivity_lifting',
            'ch4_experiments', 'appendix_lean')
INPUTS = tuple('chapters/' + name for name in CHAPTERS)
DATA = ROOT / 'research'
ID = r'[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z][A-Za-z0-9_]*)+'
FORBIDDEN = re.compile(
    r'\b(?:run[-_ ]?0[12]|graveyard|unattested[-_ ]draft|darkfactory)\b|[a-f0-9]{64}|'
    r'(?:\.\./|~/|/(?:home|root|tmp|mnt|media|Users|opt|workspace)/|[A-Z]:[\\/])|'
    r'\b(?:verification|research|engine|domains|pipeline|corpus|artifacts|papers|\.git)/', re.I)


def require(ok, message):
    if not ok:
        raise ValueError(message)


def read(path):
    return path.read_text(encoding='utf-8')


# Tokenize escaped symbols before interpreting braces or comment characters.
# This is a lexical hygiene check, not a general TeX macro expander.
TEX_MARKUP = re.compile(r'\\[A-Za-z@]+|\\[^\n]|[{}]|%[^\n]*(?:\n[ \t]*)?')


def artifact_text(source):
    def visible(match):
        token = match[0]
        if token in (r'\{', r'\}', r'\_', r'\%'):
            return token[1:]
        if token == r'\\':
            return ' '
        return ''

    return TEX_MARKUP.sub(visible, source)


def manuscript(path):
    require(path.resolve() == path, 'Unexpected manuscript symlink')
    raw = read(path)
    # Keep the source check (including comments). Also scan across grouping
    # tokens, which print nothing, even when groups are nested or adjacent.
    require(not FORBIDDEN.search(raw.replace(r'\_', '_')) and
            not FORBIDDEN.search(artifact_text(raw)), 'Internal artifact in ' + path.name)
    # Structural parity must use the original groups, not the hygiene view.
    return re.sub(r'(?<!\\)%[^\n]*', '', raw)


def arguments(text, command, optional=False):
    token = r'\\' + command + r'\b(?!\})'  # Exclude the name inside newcommand{...}.
    suffix = (r'(?:\s*\[[^\[\]]*\])?' if optional else '') + r'\s*\{([^{}]+)\}'
    values = re.findall(token + suffix, text)
    require(len(values) == len(re.findall(token, text)), 'Malformed command: ' + command)
    return values


def environments(text, name):
    stack = []
    tokens = re.findall(r'\\(begin|end)\s*\{([A-Za-z*]+)\}', text)
    require(len(tokens) == len(re.findall(r'\\(?:begin|end)\b', text)), 'Malformed environment')
    for cmd, env in tokens:
        if cmd == 'begin':
            stack.append(env)
        else:
            require(stack and stack.pop() == env, 'Mismatched environment: ' + name)
    require(not stack, 'Unclosed environment: ' + name)


def inventory_parity(text, appendix):
    inventory = read(ROOT / 'verification/lean/AroProofs/Inventory.lean')
    targets = re.findall(r'^#print\s+axioms\s+(\S+)\s*$', inventory, re.M)
    require(targets and all(re.fullmatch(ID, n) for n in targets) and
            len(targets) == len(set(targets)), 'Empty, malformed or duplicate inventory')
    refs = arguments(text, 'leanref')
    require(Counter(targets) == Counter(refs) == Counter(arguments(appendix, 'leanref')),
            'Lean declaration registry mismatch')
    # Keep the analytic results numbered and proved without inventing Lean links.
    analytic_labels = []
    for match in re.finditer(r'\\begin\{analytic\}(.*?)\\end\{analytic\}', text, re.S):
        labels = arguments(match[1], 'label')
        require(len(labels) == 1 and re.match(r'\s*\\begin\{proof\}', text[match.end():]),
                'Missing analytic theorem label or proof')
        analytic_labels.extend(labels)
    require(analytic_labels == ['an:o2', 'an:memory', 'an:ring', 'an:ccg'],
            'Analytic theorem inventory mismatch')
    theorems = re.findall(r'\\begin\{(theorem|formalaux)\}(.*?)\\end\{\1\}', text, re.S)
    require(theorems, 'No numbered theorems')
    names = []
    for _, statement in theorems:
        labels = arguments(statement, 'label')
        require(len(labels) == 1 and labels[0].startswith('th:'), 'Unmapped thesis theorem')
        names.append(labels[0][3:])
    linked = re.findall(r'\\theoremnumber\{(' + ID + r')\}\s*\\leanref\{\1\}', appendix)
    require(len(set(names)) == len(names) and Counter(names) == Counter(linked) ==
            Counter(arguments(text, 'theoremnumber')), 'Invalid theorem mapping')
    return len(refs), len(names)


def ring_rows():
    """Join both artifacts on instance, schedule and policy, not line number."""
    payload = json.loads(read(DATA / 'FRONTIER_D200_CERTIFICATES.json'))
    require(payload['schema'] == 'ring-frontier-v1', 'Unknown ring schema')
    summaries = []
    values = {}
    for r in payload['records']:
        stages = r['stages']
        require([s['t'] for s in stages] == list(range(1, 9)) and r['T'] == 8 and
                sum(s['L'] for s in stages) == r['L'] == r['U'] == sum(s['U'] for s in stages)
                and all(s['L'] == s['U'] for s in stages), 'Invalid stage certificate')
        dates = r['dates']
        require(dates == sorted(set(dates)) and len(dates) == r['budget'] and
                all(1 <= t <= 8 for t in dates), 'Invalid purchase dates')
        key = (r['d'], r['budget'], r['schedule'], r['method'])
        require(key not in values, 'Duplicate ring certificate')
        values[key] = (dates, r['L'])
        summaries.append(tuple(str(r[k]) for k in ('d', 'T', 'budget', 'schedule')) +
                         (';'.join(map(str, dates)),) + tuple(str(r[k]) for k in
                         ('method', 'features', 'row_checks', 'L', 'U')))
    with (DATA / 'FRONTIER_D200_BENCHMARK.csv').open(encoding='ascii', newline='') as f:
        reader = csv.reader(f)
        require(next(reader, []) == 'd T budget schedule dates method features row_checks L U'.split()
                and Counter(map(tuple, reader)) == Counter(summaries), 'CSV/certificate mismatch')
    methods = ('M0', 'ADR', 'P7_lifted')
    grid = list(product((20, 50, 100, 200), (1, 2, 3), ('optimal', 'uniform', 'greedy')))
    require(set(values) == {(*g, m) for g in grid for m in methods}, 'Incomplete ring grid')
    # The archive has four dimensions. Certify the intermediate point with the
    # same deterministic stage witnesses; never interpolate or amend the CSV.
    bench = runpy.run_path(str(ROOT / 'domains/ogu_aro/program_b/frontier_benchmark_d200.py'))
    for b in (1, 2, 3):
        for schedule, dates in bench['schedules'](150, 8, b).items():
            for method in methods:
                cert = bench['certificate'](150, 8, dates, method)
                require(cert['L'] == cert['U'], 'Open supplemental ring certificate')
                values[150, b, schedule, method] = (dates, cert['L'])
    for g in product((20, 50, 100, 150, 200), (1, 2, 3), ('optimal', 'uniform', 'greedy')):
        records = [values[*g, m] for m in methods]
        dates = records[0][0]
        require(all(ts == dates for ts, _ in records), 'Incomparable ring schedules')
        yield (g[0], g[1], '\\' + g[2], ','.join(map(str, dates)), *(v for _, v in records))


def a4_rows():
    cases = json.loads(read(DATA / 'claims/bridge-transfer-v1/numeric-ledger.json'))['cases']
    names = {'a4_printed': r'\printed', 'a4_reconstructed_decimal': r'\recovered'}
    expected = {f'{name}-r{r}' for name in names for r in (67, 104)}
    require(Counter(c['case'] for c in cases) == Counter(expected), 'Incomplete A4 ledger')
    for c in sorted(cases, key=lambda c: (c['closure'], c['case'])):
        r = c['closure']
        lo, hi = c['reward_interval_outward_12']
        low, high = Fraction(lo), Fraction(hi)
        lower, upper = Fraction(c['reward_lower']), Fraction(c['reward_upper'])
        require(lower <= upper and low * 10**12 == floor(lower * 10**12) and
                high * 10**12 == ceil(upper * 10**12), 'Invalid A4 outward rounding')
        yield (names[c['case'].removesuffix(f'-r{r}')], r, lo, hi, (high - low) * 10**12)


def scale_rows():
    rows = csv_rows(DATA / 'ASTRA_S1_SCALE.csv')
    grid = product((20, 40, 80, 120, 160, 200), (10, 20, 30), ('static', 'lag_adr', 'adr', 'lifted_adr'))
    require([(int(r['d']), int(r['T']), r['policy']) for r in rows] == list(grid), 'Incomplete scale grid')
    for r in rows:
        require(Fraction(r['L']) == Fraction(r['U']), 'Open scale certificate')
        times = [Decimal(r[k]) * 1000 for k in ('linprog_s', 'build_solve_s')]
        require(0 <= times[0] <= times[1], 'Invalid scale timing')
        yield (r['d'], r['T'], r['policy'].replace('_', r'\_'), *(r[k] for k in
               ('LP_vars', 'LP_rows', 'LP_nnz', 'nit')), *(f'{t:.3f}' for t in times), r['L'])


def phase_summary_rows():
    rows = [r for r in csv_rows(DOSSIERS / 'tier1-ogu-aro-bridge/phase_map.csv') if r['instance'] == 'a4_printed']
    for a, b in ((1, 1), (2, 66), (67, 67), (68, 103), (104, 119)):
        group = [r for r in rows if a <= int(r['r']) <= b]
        exact = [r for r in group if r['method'] == 'Exact ARO']
        adr = [r for r in group if r['method'] == 'ADR']
        values = (min(-Fraction(r['U']) for r in exact), max(-Fraction(r['L']) for r in exact),
                  max(Fraction(r['residual']) for r in adr))
        yield (str(a) if a == b else f'{a}--{b}', *(f'{Decimal(decimal(v)):.12f}' for v in values))


def table(text, env, label, marker, rows):
    outer = 'table' if env == 'tabular' else env
    blocks = re.findall(r'\\begin\{' + outer + r'\}(.*?)\\end\{' + outer + r'\}', text, re.S)
    blocks = [block for block in blocks if rf'\label{{tab:{label}}}' in block]
    if env != outer and len(blocks) == 1:
        blocks = re.findall(r'\\begin\{tabular\}(.*?)\\end\{tabular\}', blocks[0], re.S)
    require(len(blocks) == 1 and blocks[0].count(marker) == 1, 'Missing or duplicate table')
    body = blocks[0].split(marker)[1].strip()
    expected = [' & '.join(map(str, row)) + r' \\' for row in rows] + [r'\bottomrule']
    require(body.splitlines() == expected, 'Printed ' + env + ' rows differ from certificates')


FIGURES = HERE / 'figures'
DOSSIERS = ROOT / 'papers/dossiers'
FIGURE_ORDER = ('information_structures', 'zonotope_geometry', 'phase_diagram',
                'memory_tradeoff', 'd200_scaling', 'ccg_and_scale')
COLORS = ('navy', 'teal', 'crimson', 'slate')
MARKS = ('*', 'square*', 'triangle*', 'diamond*')


def csv_rows(path):
    with path.open(encoding='ascii', newline='') as file:
        return list(csv.DictReader(file, strict=True))


def decimal(value):
    """All plotted rationals have terminating decimal expansions."""
    f = Fraction(value)
    result = Decimal(f.numerator) / Decimal(f.denominator)
    require(Fraction(result) == f, 'Inexact plot coordinate')
    return format(result, 'f')


def series(rows, x, y, grid, style, legend=None):
    ordered = sorted(rows, key=lambda r: int(r[x]))
    require([int(r[x]) for r in ordered] == list(grid), 'Incomplete or duplicate plot grid: ' + y)
    coords = ' '.join(f'({int(r[x])},{decimal(r[y])})' for r in ordered)
    line = rf'\addplot[{style}] coordinates {{{coords}}};'
    return line + ('\n' + rf'\addlegendentry{{{legend}}}' if legend else '')


def panel(options, plots):
    return '\n'.join([r'\begin{tikzpicture}', r'\begin{axis}[thesis axis,' + options + ']',
                      *plots, r'\end{axis}', r'\end{tikzpicture}'])


def figure(name, body, short_title, caption):
    return '\n'.join([r'\begin{figure}[htbp]', r'\centering', body,
                      rf'\caption[{short_title}]{{{caption}}}\label{{fig:{name}}}', r'\end{figure}', ''])


def phase_plot():
    rows = csv_rows(DOSSIERS / 'tier1-ogu-aro-bridge/phase_map.csv')
    panels = []
    for name, title in [('a4_printed', 'Печатные коэффициенты'),
                        ('a4_reconstructed_decimal', 'Восстановленные коэффициенты')]:
        subset = [r for r in rows if r['instance'] == name]
        require(all(Fraction(r['U']) - Fraction(r['L']) == Fraction(r['residual']) >= 0
                    for r in subset), 'Invalid phase enclosure')
        plots = []
        for method, label, style in zip(('Static', 'ADR', 'Exact ARO'),
                                        ('M0', 'ADR: верхняя граница', 'Точная ARO'),
                                        ('slate,dashed', 'crimson', 'navy')):
            records = [r for r in subset if r['method'] == method]
            plots.append(series(records, 'r', 'U', range(1, 120), style, label))
        adr = sorted((r for r in subset if r['method'] == 'ADR'), key=lambda r: int(r['r']))
        exact = {r['r']: r for r in subset if r['method'] == 'Exact ARO'}
        require(all(Fraction(r['L']) == Fraction(exact[r['r']]['L']) and
                    (r['adr_status'] == 'exact') == (Fraction(r['U']) == Fraction(exact[r['r']]['U']))
                    for r in adr), 'Inconsistent ADR phase labels')
        regimes = []
        for status, group in groupby(adr, lambda r: r['adr_status']):
            dates = [r['r'] for r in group]
            span = '--'.join(dict.fromkeys([dates[0], dates[-1]]))
            regimes.append(span + ': ' + {'exact': 'точность', 'bounded': 'интервал'}[status])
        panels.append(panel(r'width=.94\linewidth,height=4.9cm,enlarge y limits=.08,xlabel={Момент $r$},ylabel={$U$},'
                            + 'title={' + title + '; ' + ', '.join(regimes) + '}', plots))
    return figure('phase', '\\par\\medskip\n'.join(panels),
                  'Зависимость стоимости A4 от даты измерения', 'Стоимость A4 при одном измерении. Внутри интервала нижняя граница ADR совпадает '
                  'с нижней границей точной ARO. Расстояние между кривыми показывает запас оценки '
                  'для допустимого правила, а не доказанный разрыв между оптимумами классов.')


def ring_plot():
    rows = csv_rows(DATA / 'FRONTIER_D200_BENCHMARK.csv')
    panels = []
    for schedule, title in [('optimal', 'Оптимальное'), ('uniform', 'Равномерное'), ('greedy', 'Жадное')]:
        axes = []
        for b in (1, 2, 3):
            plots = []
            for i, method in enumerate(('M0', 'ADR', 'P7_lifted')):
                group = [r for r in rows if (r['schedule'], int(r['budget']), r['method']) ==
                         (schedule, b, method)]
                plots.append(series(group, 'd', 'L', (20, 50, 100, 200),
                                    f'{COLORS[i]},mark={MARKS[i]}'))
            axes.append(panel(r'width=.31\linewidth,height=3.8cm,xtick={20,100,200},xlabel={$d$},'
                              r'ymin=0,ymax=15000,ytick={0,7000,14000},scaled y ticks=false,'
                              + rf'title={{{title}, $b={b}$}}', plots))
        panels.append('%\n'.join(axes))
    return figure('ring', '\\par\n'.join(panels), 'Стоимость трёх классов кольцевых стратегий', 'Кольцевая задача: стоимость $L=U$. '
                  'Круги --- M0, квадраты --- ADR, треугольники --- P7. Одинаковый масштаб '
                  'позволяет сравнить расписания внутри каждого столбца.')


def scale_plot():
    rows = [r for r in csv_rows(DATA / 'ASTRA_S1_SCALE.csv') if r['d'] == '200']
    require(all(r['L'] == r['U'] for r in rows), 'Uncertified scale objective')
    panels = []
    for y, title in [('LP_vars', 'Переменные'), ('LP_nnz', 'Ненулевые элементы'),
                     ('U', 'Стоимость $L=U$'), ('linprog_s', 'Время решения, с')]:
        plots = []
        for i, p in enumerate(('static', 'lag_adr', 'adr', 'lifted_adr')):
            plots.append(series((r for r in rows if r['policy'] == p), 'T', y, (10, 20, 30),
                                f'{COLORS[i]},mark={MARKS[i]}'))
        panels.append(panel(r'width=.48\linewidth,height=5.3cm,ymode=log,xtick={10,20,30},'
                            r'xlabel={$T$},title={' + title + '}', plots))
    return figure('scale', '%\n'.join(panels[:2]) + '\\par\\medskip\n' + '%\n'.join(panels[2:]),
                  'Размер ЛП, стоимость и время решения', 'Масштабирование при $d=200$: размер ЛП (верхняя панель), значение и время '
                  'решения (нижняя). Ординаты логарифмические. Круг --- статика, квадрат --- '
                  'ADR с задержкой, треугольник --- ADR, ромб --- подъём. Время измерено, '
                  'сертификат относится только к стоимости.')


def memory_plot():
    rows = csv_rows(DOSSIERS / 'tier2a-closure-scheduling/memory_tradeoff.csv')
    plots = []
    for i, t in enumerate((1, 3, 5, 10)):
        group = [r for r in rows if int(r['T']) == t and int(r['bits']) <= 7 and r['dyadic_boundary'] == '1']
        require(all(Fraction(r['loss_L']) == Fraction(r['loss_U']) == Fraction(t, 2**int(r['bits']))
                    for r in group), 'Invalid dyadic loss')
        plots.append(series(group, 'bits', 'loss_U', range(8), f'{COLORS[i]},mark={MARKS[i]}', f'$T={t}$'))
    body = panel(r'width=.88\linewidth,height=7cm,ymode=log,log basis y=2,xtick={0,...,7},'
                 r'xlabel={Разрядность $b$, бит},ylabel={Потеря},title={$\Delta(b)=T/2^b$}', plots)
    return figure('memory', body, 'Потеря точности при квантовании', 'Цена квантования относительно точного наблюдения: верхняя и '
                  'нижняя оценки потери совпадают. Каждый дополнительный бит уменьшает её вдвое.')


def generated_figures():
    return {'phase_diagram': phase_plot(), 'd200_scaling': ring_plot(),
            'ccg_and_scale': scale_plot(), 'memory_tradeoff': memory_plot()}


def figure_path(name):
    return FIGURES / ('fig_' + name + '.tex')


def count_figures():
    return len(list(FIGURES.glob('fig_*.tex')))


def russian_words(source):
    prose = re.sub(r'\\begin\{(longtable|tabular)\}.*?\\end\{\1\}|\$[^$]*\$|\\\[.*?\\\]', ' ', source, flags=re.S)
    return len(re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose))


def bib_keys(source):
    """Validate the manuscript's BibTeX subset: braced fields with nested TeX groups."""
    venues = {'book': 'publisher', 'article': 'journal', 'inproceedings': 'booktitle', 'misc': 'howpublished'}
    header = re.compile(r'@(\w+)\s*\{\s*([\w:-]+)\s*,\s*')
    separator = re.compile(r'\s*([,}])\s*')
    field = re.compile(r'(\w+)\s*=\s*\{')
    pos = 0
    keys = []
    source = source.strip()
    while pos < len(source):
        match = header.match(source, pos)
        require(match and match[1] in venues, 'Invalid bibliography entry')
        kind, key = match.groups()
        pos = match.end()
        values = {}
        while True:
            match = field.match(source, pos)
            require(match and match[1] not in values, 'Invalid bibliography field: ' + key)
            start = pos = match.end()
            level = 1
            while level and pos < len(source):
                ch = source[pos]
                pos += 1
                if ch == '\\':
                    pos += 1
                else:
                    level += (ch == '{') - (ch == '}')
            value = source[start:pos-1].strip()
            require(level == 0 and value, 'Empty or unbalanced field: ' + key)
            values[match[1]] = value
            delimiter = separator.match(source, pos)
            require(delimiter, 'Missing bibliography delimiter: ' + key)
            pos = delimiter.end()
            if delimiter[1] == '}':
                break
        require({'author', 'title', venues[kind]} <= values.keys() and
                re.fullmatch(r'\d{4}', values.get('year', '')), 'Incomplete bibliography entry: ' + key)
        keys.append(key)
    return keys


def ablations(chapter, ring, scale):
    # The prose compares optimal two-purchase schedules and the largest supply instance.
    opt = {d: (m, a, p) for d, b, s, _, m, a, p in ring if b == 2 and s == r'\optimal'}
    m, a, p = opt[200]
    pairs = [(m, a), (a, p), (m, p), opt[20][1:]]
    last = {r[2]: int(r[-1]) for r in scale if r[:2] == ('200', '30')}
    drops = [(last[r'lag\_adr'], last['adr']), (last['adr'], last[r'lifted\_adr'])]
    for cmd, expected, relative in [('saving', pairs, True), ('costdifference', drops, False)]:
        matches = re.findall(r'\\' + cmd + r'\{(\d+)\}\{(\d+)\}\{([\d/]+)\}', chapter)
        require([(int(x), int(y)) for x, y, _ in matches] == expected and all(
                Fraction(v) == (Fraction(100*(x-y), x) if relative else x-y)
                for (x, y), (_, _, v) in zip(expected, matches)), 'Incorrect published ablation: ' + cmd)


def verify():
    main = manuscript(HERE / 'main.tex')
    info, geometry, phase, memory, scaling, ccg = ('figures/fig_' + n for n in FIGURE_ORDER)
    expected = (INPUTS[0], info, *INPUTS[1:])
    require(tuple(arguments(main, 'input')) == expected, 'Chapter or figure input list mismatch')
    require(main.count(r'\begin{document}') == main.count(r'\end{document}') == 1 and
            main.rstrip().endswith(r'\end{document}'), 'Invalid document boundary')
    body = main.split(r'\begin{document}')[1]
    require(tuple(arguments(body, 'input')) == expected and
            tuple(arguments(body, 'bibliography')) == ('references',), 'Disconnected document body')
    require(set((HERE / 'chapters').glob('*.tex')) == {HERE / (n + '.tex') for n in INPUTS},
            'Missing or disconnected chapter')
    chapters = []
    for name in INPUTS:
        chapter = manuscript(HERE / (name + '.tex'))
        embedded = {INPUTS[1]: (geometry, phase), INPUTS[2]: (memory,), INPUTS[3]: (scaling, ccg)}.get(name, ())
        require(tuple(arguments(chapter, 'input')) == embedded and len(arguments(chapter, 'chapter')) == 1,
                'Invalid chapter structure: ' + name)
        environments(chapter, name)
        chapters.append(chapter)
    environments(main, 'main.tex')
    figures = []
    generated = generated_figures()
    require(count_figures() == len(FIGURE_ORDER), 'Unexpected figure inventory')
    for name in FIGURE_ORDER:
        path = figure_path(name)
        src = manuscript(path)
        environments(src, name)
        require(r'\begin{tikzpicture}' in src and not re.search(r'\\(?:includegraphics|input|include)\b', src),
                'Non-vector figure: ' + name)
        if name in generated:
            require(read(path) == generated[name], 'Stale generated figure: ' + name)
        figures.append(src)
    sections = re.split(r'\\section\{', chapters[3])[1:]
    conclusion = r'\frontchapter{Заключение}'
    require(len(sections) == 6 and chapters[3].count(conclusion) == 1 and conclusion in sections[-1]
            and tuple(arguments(sections[2], 'input')) == (scaling,)
            and tuple(arguments(sections[3], 'input')) == (ccg,), 'Invalid experiment or conclusion structure')
    counts = [russian_words(s) for s in chapters]
    total = sum(counts) + russian_words(body)
    require(min(counts[:4]) >= 2800 and russian_words(chapters[3].split(conclusion)[0]) >= 3500 and total >= 13500,
            f'Insufficient Russian prose: {counts}, total {total}')
    text = '\n'.join([main, *chapters, *figures])
    def blocks(src, kind):
        bodies = re.findall(r'\\begin\{' + kind + r'\}(.*?)\\end\{' + kind + r'\}', src, re.S)
        require(all(artifact_text(b).strip() for b in bodies), 'Empty ' + kind)
        return len(bodies)
    require(blocks(text, 'algorithm') >= 2 and blocks('\n'.join(chapters[1:3]), 'proof') >= 10,
            'Insufficient algorithms or proofs')
    count, theorems = inventory_parity(text, chapters[-1])
    bib = manuscript(HERE / 'references.bib')
    keys = bib_keys(bib)
    require(bib.isascii() and len(keys) >= 42, 'Invalid bibliography inventory')
    citations = {key.strip() for group in arguments(text, 'cite', True) for key in group.split(',')}
    require(len(citations) >= 40 and set(keys) == citations and len(set(keys)) == len(keys),
            'Undefined, unused or duplicate bibliography key')
    ring, scale = list(ring_rows()), list(scale_rows())
    table(chapters[3], 'tabular', 'a4', r'\midrule', a4_rows())
    table(chapters[3], 'tabular', 'phase-summary', r'\midrule', phase_summary_rows())
    table(chapters[3], 'longtable', 'ring', r'\endhead', ring)
    table(chapters[3], 'longtable', 'scale', r'\endhead', scale)
    ablations(chapters[3], ring, scale)
    print(f'VERIFIED: {theorems} Lean-linked theorems; {count} declarations; {len(keys)} references; '
          f'{len(figures)} figures; {total} Russian words; '
          f'4 A4 enclosures; {3*len(ring)} ring certificates; {len(scale)} scale records.')


def build():
    engine = shutil.which('pdflatex') or shutil.which('lualatex')
    if not engine:
        print('SKIP_PDF_NO_ENGINE')
        return
    require(shutil.which('bibtex'), 'Missing BibTeX')
    # Use a clean workspace: stale aux/bbl files cannot mask missing citations.
    with TemporaryDirectory(dir=HERE) as tmp:
        work = Path(tmp)
        (work / 'chapters').mkdir()
        shutil.copytree(FIGURES, work / 'figures')
        for file in ['main.tex', 'references.bib', *(c + '.tex' for c in INPUTS)]:
            shutil.copyfile(HERE / file, work / file)
        latex = [engine, '-no-shell-escape', '-halt-on-error', '-interaction=nonstopmode', 'main.tex']
        for args in (latex, ['bibtex', 'main'], latex, latex):
            run = subprocess.run(args, cwd=work, env={**os.environ, 'SOURCE_DATE_EPOCH': '946684800',
                                 'FORCE_SOURCE_DATE': '1', 'TZ': 'UTC'}, stdout=subprocess.PIPE,
                                 stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
            if run.returncode:
                tail = run.stdout.decode('ascii', 'backslashreplace').splitlines()[-12:]
                raise ValueError(Path(args[0]).name + ' failed:\n' + '\n'.join(tail))
        log = (work / 'main.log').read_bytes()
        diagnostics = re.findall(rb'^.*(?:Warning|(?:pdfTeX|LuaTeX) warning|Missing character:|undefined references|Overfull \\[hv]box|Underfull \\[hv]box).*$',
                                 log + (work / 'main.blg').read_bytes(), re.M)
        require(not diagnostics, 'Typesetting diagnostics: ' + repr(diagnostics[:10]))
        pdf = work / 'main.pdf'
        require(b'Type 3' not in subprocess.check_output(['pdffonts', pdf]), 'Type 3 font in PDF')
        info = subprocess.check_output(['pdfinfo', pdf])
        pages = re.search(rb'^Pages:\s+(\d+)$', info, re.M)
        require(pages and 60 <= int(pages[1]) <= 85 and b'(A4)' in info, 'Invalid A4 extent: ' + repr(pages))
        pdf.replace(HERE / 'main.pdf')
    print('BUILT: thesis/main.pdf')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--verify', action='store_true', help='check manuscript and evidence')
    mode.add_argument('--build', action='store_true', help='verify and typeset the manuscript')
    mode.add_argument('--figures', action='store_true', help='regenerate CSV-driven figures and verify')
    options = parser.parse_args()
    try:
        if options.figures:
            for name, source in generated_figures().items():
                path = figure_path(name)
                require(path.resolve() == path, 'Unexpected figure symlink')
                path.write_text(source, encoding='utf-8')
        verify()
        if options.build:
            build()
    except (ValueError, OSError, TypeError, KeyError) as exc:
        sys.exit('ERROR: ' + str(exc).encode('ascii', 'backslashreplace').decode())

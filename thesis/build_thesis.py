"""Check and typeset the BSU manuscript, offline. No third-party Python packages."""
import argparse
from collections import Counter
import csv
from decimal import Decimal
from fractions import Fraction
import hashlib
from itertools import product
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
# Keep the PDF reproducible from an export without Git metadata.
PROOF_REVISION = '4297b5d9e38fb2b991fead62b79a457f52e23438'
PROOF_MANIFEST = 'c58a1864b5d5f16ec912fd4ae1fdb03c5ef2b632bf46f0397473d3cf4045d8ac'
ID = r'[A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z][A-Za-z0-9_]*)+'
FORBIDDEN = re.compile(
    r'\b(?:run[-_ ]?0[12]|graveyard|unattested[-_ ]draft|darkfactory)\b|[a-f0-9]{64}|'
    r'(?:\.\./|~/|/(?:home|root|tmp|mnt|media|Users|opt|workspace)/|\b[A-Z]:[\\/])|'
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


FORMAL_TARGETS = (
    'BridgeFormalV2.Proofs.expansion',
    'BridgeFormalV2.Proofs.epigraph_equality',
    'BridgeFormalV3.Proofs.exact_tightening',
    'AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_source',
    'AroProofs.P5ZonotopeExactness.adr_exact_of_generator_alignment',
    'ThesisProofs.Separation.exact_separation',
    'AroProofs.BridgeO4ClosureValue.strict_gain_iff_corner_separation',
    'AroProofs.P6CoupledAdaptivityGap.strict_dimension_gap',
    'ThesisProofs.Memory.exact_memory',
    'AroProofs.P7GeneratorHierarchy.worst_case_monotone',
    'ThesisProofs.Ring.exact_ring',
    'ThesisProofs.Generation.finite_convergence',
    'ThesisProofs.Supply.exact_affine_cost',
    'ThesisProofs.Budget.exact_lifted_cost',
)

# Additional live declarations used to match the scope of the Russian text.
# In particular, the original F2/F4 projection equalities alone are weaker.
COROLLARIES = {
    'cor:extreme': 'AroProofs.BridgeF4VertexLP.extreme_vertex_lp_eq_corner_lp',
    'cor:paired': 'ThesisAudit.paired_rows',
}
SUPPORT = {
    'BridgeFormalV2.Proofs.epigraph_equality': ('ThesisAudit.fixed_state_iff_aro',),
    'AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_source': ('ThesisAudit.fixed_state_iff_lp',),
    'AroProofs.BridgeF4VertexLP.extreme_vertex_lp_eq_corner_lp': (
        'AroProofs.BridgeF4VertexLP.zonotopeVertices_finite',
        'AroProofs.BridgeF4VertexLP.extreme_vertex_lp_to_aro',
        'BridgeFormalV3.Proofs.exact_tightening',
    ),
    'ThesisAudit.paired_rows': (
        'ThesisAudit.paired_slope',
        'AroProofs.P5ZonotopeExactness.adr_exact_of_generator_alignment',
    ),
    'AroProofs.P6CoupledAdaptivityGap.strict_dimension_gap': (
        'AroProofs.P6CoupledAdaptivityGap.adaptive_minimum',
        'AroProofs.P6CoupledAdaptivityGap.static_minimum',
        'AroProofs.P6CoupledAdaptivityGap.one_purchase_minimum',
    ),
    'ThesisProofs.Supply.exact_affine_cost': ('ThesisProofs.Supply.lag_intercept',),
}


def statement_label(body):
    # Displayed equations may have their own label inside a theorem (e.g. the lag formula).
    labels = [key for key in arguments(body, 'label') if not key.startswith('eq:')]
    require(len(labels) == 1, 'Missing or ambiguous statement label')
    return labels[0]


def statement_map():
    """Detect drift after a manual comparison of each statement and its Lean types.

    A digest detects edits, not mathematical equivalence. Print the candidate
    TSV with --statements and compare the affected statements before updating.
    """
    rows = ['label\tprimary\tadditional_results\tstatement_sha256']
    seen = []
    for chapter in INPUTS[:-1]:
        source = manuscript(HERE / (chapter + '.tex'))
        for kind, body in re.findall(r'\\begin\{(theorem|corollary)\}(.*?)\\end\{\1\}', source, re.S):
            label = statement_label(body)
            if kind == 'theorem':
                require(label.startswith('th:'), 'Wrong theorem label')
                name = label[3:]
            else:
                require(label in COROLLARIES, 'Unknown corollary')
                name = COROLLARIES[label]
            seen.append(name)
            digest = hashlib.sha256(' '.join(body.split()).encode()).hexdigest()
            rows.append('\t'.join((label, name, ','.join(SUPPORT.get(name, ())), digest)))
    require(Counter(seen) == Counter((*FORMAL_TARGETS, *COROLLARIES.values())),
            'Incomplete statement map')
    return '\n'.join(rows) + '\n'


def inventory_parity(text, appendix):
    """Tie the short printed map to the complete, ordered kernel register."""
    import audit_lean
    base, extra = audit_lean.read_registry()
    require(hashlib.sha256(audit_lean.MANIFEST.read_bytes()).hexdigest() == PROOF_MANIFEST,
            'Proof manifest does not belong to the revision cited in the appendix')
    require(len(base) == 174 and len(extra) == 11, 'Unexpected size of the proof register')
    packages = json.loads(read(audit_lean.LEAN / 'lake-manifest.json'))['packages']
    mathlib = next(p['rev'] for p in packages if p['name'] == 'mathlib')
    version = read(audit_lean.LEAN / 'lean-toolchain').strip().split(':v')[-1]
    revisions = re.findall(r'\\texttt\{([0-9a-f]{40})\}', appendix)
    require(revisions == [audit_lean.BASE, PROOF_REVISION, mathlib] and 'Lean~' + version in appendix,
            'Missing or incorrect proof revision or Lean version in the appendix')
    short_names = Counter(name.rsplit('.', 1)[1] for name in base + extra)
    used = arguments(text.split(r'\begin{document}', 1)[1], 'leanname')
    for short in used:
        require(short_names[short] == 1, 'Unknown or ambiguous short name: ' + short)
    labels = []
    for match in re.finditer(r'\\begin\{(theorem|lemma|corollary)\}(.*?)\\end\{\1\}',
                             text, re.S):
        kind, body = match.groups()
        require(re.match(r'\s*\\begin\{proof\}', text[match.end():]),
                'Missing or detached proof: ' + kind)
        if kind == 'theorem':
            labels.append(statement_label(body))
    require(labels == ['th:' + name for name in FORMAL_TARGETS], 'Thesis theorem inventory mismatch')
    sections = re.split(r'\\leangroup\{([\w.]+)\}', appendix)
    require(not arguments(sections[0], 'leanref') and
            sections[1::2] == arguments(text, 'leangroup'), 'Missing or invalid namespace')
    shown, links = [], []
    for namespace, block in zip(sections[1::2], sections[2::2], strict=True):
        for short in arguments(block, 'leanref'):
            name = namespace + '.' + short
            require(re.fullmatch(ID, name) and '.' not in short and name in base + extra,
                    'Unregistered Lean name: ' + name)
            shown.append(name)
        for name, short in re.findall(r'\\theoremnumber\{(' + ID + r')\}\s*\\leanref\{(\w+)\}', block):
            require(name == namespace + '.' + short, 'Theorem namespace or name mismatch')
            links.append(name)
    require(len(set(shown)) == len(shown) == len(arguments(text, 'leanref')) and
            set(extra) <= set(shown), 'Missing, duplicate or ungrouped Lean declaration')
    require(set(used) <= {name.rsplit('.', 1)[1] for name in shown},
            'A declaration cited in a chapter is missing from the printed map')
    require(Counter(FORMAL_TARGETS) == Counter(links) == Counter(arguments(text, 'theoremnumber')),
            'Invalid theorem mapping')
    require(set(COROLLARIES.values()) | {n for group in SUPPORT.values() for n in group} <= set(shown),
            'Missing supporting declaration in the printed map')
    require(read(HERE / 'statement_map.tsv') == statement_map(),
            'Statement or proof links changed. Review the diff against --statements.')
    return len(base), len(extra), len(links)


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


def prefix(value, digits=12):
    """Decimal prefix, truncated only after the last digit printed in a table."""
    require(value >= 0, 'Unexpected negative reward')
    unit = 10**digits
    a, b = divmod(floor(value*unit), unit)
    return f'{a},{b:0{digits}d}'


def timed_scale():
    archive = csv_rows(DATA / 'ASTRA_S1_SCALE.csv')
    timed = csv_rows(HERE / 'scale_times.csv')
    require(len(archive) == len(timed) == 72, 'Incomplete measured LP grid')
    for r, obs in zip(archive, timed, strict=True):
        require(all(r[k] == obs[k] for k in ('d', 'T', 'policy')) and
                r['L'] == obs['value'] == r['U'] and int(obs['nit']) >= 0 and
                0 < Decimal(obs['solve_ms']) <= Decimal(obs['build_solve_ms']),
                'Inconsistent timing, objective, or instance')
        yield {**r, **obs}


def publication_rows():
    """Compare all printed rows to exact replays, indexed by instance."""
    import check_experiments as checks
    controls = list(a4_rows())
    yield 'a4', [(key, r, lo.replace('.', ','), hi.replace('.', ','), width)
                 for key, r, lo, hi, width in controls]

    def dates(ds):
        return ','.join(map(str, ds))

    yield 'ring', [(d, b, dates(rp), dates(ra), m, a, p, optimum, greedy)
                   for (d, b), (rp, ra, _, (m, a, p), optimum, greedy)
                   in checks.ring_grid().items()]
    yield 'ccg', [('Адаптивные' if adaptive else 'Фиксированные', k,
                   r'$\{' + dates(active) + r'\}$' if active else r'$\varnothing$',
                   low, '$(' + dates(levels) + ')$', upper, '---' if add is None else add)
                  for adaptive, k, active, low, levels, upper, add in checks.ccg_trace()]
    values = checks.check_scale()
    rows = list(timed_scale())
    labels = {'static': 'M0', 'lag_adr': 'Лаг', 'adr': 'ADR', 'lifted_adr': 'Модуль'}
    yield 'scale', [(d, T, r['m'], r['gamma'], *(values[d, T, policy] for policy in labels))
                    for r in rows if r['policy'] == 'static' for d, T in [(int(r['d']), int(r['T']))]]
    yield 'timing', [(r['T'], labels[r['policy']], *(r[k] for k in
                      ('LP_vars', 'LP_rows', 'LP_nnz', 'nit')),
                      r['solve_ms'].replace('.', ','), r['build_solve_ms'].replace('.', ','))
                     for r in rows if r['d'] == '200']

    # Check the small grids before the 238 expensive rational A4 optimisations.
    phase = checks.phase_results()
    for key, r, lo, hi, _ in controls:
        name = 'a4_printed' if key == r'\printed' else 'a4_reconstructed_decimal'
        require(Fraction(lo) <= phase[name][1][r].reward <= Fraction(hi),
                'Projection outside independent A4 control')
    rows = []
    for label, fn, published in (
            ('Разомкнутый выигрыш', lambda static, pts: static, '1,501102'),
            ('Оценка при $r=67$', lambda static, pts: pts[67].reward, '2,913110'),
            ('Экстремальный путь', lambda static, pts: pts[67].reward, '2,912640')):
        rows.append((label, published, *(prefix(fn(*v)) for v in phase.values())))
    yield 'source', rows
    rows = []
    for key, (_, pts) in zip((r'\printed', r'\recovered'), phase.values(), strict=True):
        best, runner = pts[67].reward, pts[68].reward
        rows.append((key, *(prefix(v, 9) for v in
                           (best, runner, best-runner, pts[89].reward - pts[89].adr))))
    yield 'phase-summary', rows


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
                'memory_tradeoff', 'd200_scaling', 'scale')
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

        def curve(method, bound, style):
            data = [{'r': r['r'], 'gain': -Fraction(r[bound])}
                    for r in subset if r['method'] == method]
            return series(data, 'r', 'gain', range(1, 120), style)

        plots = [curve('Exact ARO', 'L', 'navy,name path=upper'),
                 curve('ADR', 'U', 'crimson,name path=lower'),
                 r'\addplot[fill=teal!17,draw=none] fill between[of=upper and lower];',
                 curve('Static', 'U', 'slate,densely dashed')]
        panels.append(panel(r'width=.94\linewidth,height=5.5cm,xmin=0,xmax=120,ymin=1.3,ymax=3,'
                            r'xtick={1,20,40,67,89,104,119},ytick={1.5,2,2.5,3},'
                            r'xlabel={Момент $r$},ylabel={Выигрыш},title={' + title + '}', plots))
    return figure('phase', '\\par\\medskip\n'.join(panels), 'Выигрыш в задаче Дмитрук по датам',
                  'Гарантированный выигрыш в A4. Синяя линия показывает оптимум ARO, '
                  'красная --- нижнюю оценку ADR, штриховая --- разомкнутый оптимум. '
                  'Закрашена область возможных значений оптимума ADR.')


def ring_plot():
    import check_experiments as checks
    data = checks.ring_grid()
    axes = []
    for b in (1, 2, 3):
        rows = []
        for d in checks.DIMS:
            _, _, _, (_, a, p), optimum, greedy = data[d, b]
            rows.append({'d': d, 'P': Fraction(p, 1000), 'A': Fraction(optimum, 1000),
                         'A_P': Fraction(a, 1000), 'G': Fraction(greedy, 1000)})
        plots = [series(rows, 'd', 'A_P', checks.DIMS, 'crimson,dashed,mark=o,mark size=2.4pt'),
                 series(rows, 'd', 'A', checks.DIMS, 'navy,mark=*'),
                 series(rows, 'd', 'G', checks.DIMS, 'slate,dashed,mark=square,mark size=2.4pt'),
                 series(rows, 'd', 'P', checks.DIMS, 'teal,mark=triangle*')]
        axes.append(panel(r'width=.323\linewidth,height=5.8cm,xmin=9,xmax=211,xtick={20,100,200},xlabel={$d$},'
                          r'ymin=0,ymax=9,ytick={0,2,4,6,8},'
                          + rf'title={{$b={b}$}}', plots))
    return figure('ring', '%\n'.join(axes), 'Даты измерений и затраты на кольце',
                  'Расход резервов в тысячах единиц. Сплошные линии соответствуют минимумам '
                  'ADR (точки) и P7 (треугольники), штриховые --- ADR на датах P7 (окружности) '
                  'и жадному выбору для P7 (квадраты). В совпадающих точках знаки совмещены.')


def scale_plot():
    rows = [r for r in timed_scale() if r['d'] == '200']
    panels = []
    for y, title in [('LP_vars', 'Переменные'), ('LP_nnz', 'Ненулевые элементы'),
                     ('U', 'Стоимость'), ('solve_ms', 'Время решения, мс')]:
        plots = []
        for i, p in enumerate(('static', 'lag_adr', 'adr', 'lifted_adr')):
            plots.append(series((r for r in rows if r['policy'] == p), 'T', y, (10, 20, 30),
                                f'{COLORS[i]},mark={MARKS[i]}'))
        panels.append(panel(r'width=.48\linewidth,height=5.3cm,ymode=log,xmin=9,xmax=31,xtick={10,20,30},'
                            r'xlabel={$T$},title={' + title + '}', plots))
    return figure('scale', '%\n'.join(panels[:2]) + '\\par\\medskip\n' + '%\n'.join(panels[2:]),
                  'Размер ЛП, стоимость и время решения',
                  'Сеть поставок при $d=200$. По вертикали используется логарифмическая шкала. '
                  'Круг обозначает статику, квадрат --- ADR с ограниченной памятью, '
                  'треугольник --- полный ADR, ромб --- правило с модулем. '
                  'Показаны медианы времени трёх вызовов решателя.')



def memory_plot():
    rows = csv_rows(DOSSIERS / 'tier2a-closure-scheduling/memory_tradeoff.csv')
    plots = []
    for i, t in enumerate((1, 3, 5, 10)):
        group = [r for r in rows if int(r['T']) == t and int(r['bits']) <= 7 and r['dyadic_boundary'] == '1']
        require(all(Fraction(r['loss_L']) == Fraction(r['loss_U']) == Fraction(t, 2**int(r['bits']))
                    for r in group), 'Invalid dyadic loss')
        plots.append(series(group, 'bits', 'loss_U', range(8), f'{COLORS[i]},mark={MARKS[i]}', f'$T={t}$'))
    body = panel(r'width=.88\linewidth,height=7cm,ymode=log,log basis y=2,xtick={0,...,7},'
                 r'xlabel={Разрядность $k$, бит},ylabel={Потеря},title={$\Delta(k)=T/2^k$}', plots)
    return figure('memory', body, 'Потеря точности при квантовании', 'Цена квантования относительно точного наблюдения. Верхняя и '
                  'нижняя оценки потери совпадают. Каждый дополнительный бит уменьшает её вдвое.')


def generated_figures():
    return {'phase_diagram': phase_plot(), 'd200_scaling': ring_plot(),
            'scale': scale_plot(), 'memory_tradeoff': memory_plot()}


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
    dois = set()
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
        if kind in ('article', 'inproceedings'):
            require(re.fullmatch(r'\d+--\d+', values.get('pages', '')),
                    'Missing page range: ' + key)
        if kind == 'article':
            require('volume' in values or 'number' in values, 'Missing volume and issue: ' + key)
        if 'doi' in values:
            doi = values['doi'].lower()
            require(re.fullmatch(r'10\.\d{4,9}/\S+', doi) and doi not in dois,
                    'Invalid or duplicate DOI: ' + key)
            dois.add(doi)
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
    info, geometry, phase, memory, scaling, supply = ('figures/fig_' + n for n in FIGURE_ORDER)
    expected = INPUTS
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
        embedded = {INPUTS[0]: (info,), INPUTS[1]: (geometry,), INPUTS[2]: (memory,),
                    INPUTS[3]: (phase, scaling, supply)}.get(name, ())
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
            and tuple(arguments(sections[1], 'input')) == (phase,)
            and tuple(arguments(sections[2], 'input')) == (scaling,)
            and tuple(arguments(sections[3], 'input')) == (supply,), 'Invalid experiment or conclusion structure')
    counts = [russian_words(s) for s in chapters]
    total = sum(counts) + russian_words(body)
    require(counts[0] >= 3200 and min(counts[1:4]) >= 3500 and russian_words(chapters[3].split(conclusion)[0]) >= 3500 and total >= 13500,
            f'Insufficient Russian prose: {counts}, total {total}')
    text = '\n'.join([main, *chapters, *figures])
    def blocks(src, kind):
        bodies = re.findall(r'\\begin\{' + kind + r'\}(.*?)\\end\{' + kind + r'\}', src, re.S)
        require(all(artifact_text(b).strip() for b in bodies), 'Empty ' + kind)
        return len(bodies)
    require(blocks(text, 'algorithm') >= 2 and blocks('\n'.join(chapters[1:3]), 'proof') >= 10,
            'Insufficient algorithms or proofs')
    base, extra, theorems = inventory_parity(text, chapters[-1])
    bib = manuscript(HERE / 'references.bib')
    keys = bib_keys(bib)
    require(len(keys) >= 42 and not re.search(r'[^\x20-\x7E\nА-Яа-яЁё]', bib), 'Invalid bibliography inventory')
    citations = {key.strip() for group in arguments(text, 'cite', True) for key in group.split(',')}
    require(len(citations) >= 40 and set(keys) == citations and len(set(keys)) == len(keys),
            'Undefined, unused or duplicate bibliography key')
    for command, value in [('figuretotal', len(figures)), ('sourcetotal', len(keys)),
                           ('tabletotal', len(re.findall(r'\\label\{tab:', text)))]:
        require('\\newcommand{\\' + command + '}{' + str(value) + '}' in main,
                'Abstract total mismatch: ' + command)
    labels = arguments(text, 'label')
    require(len(labels) == len(set(labels)), 'Duplicate cross-reference target')
    targets = arguments(text, 'hypertarget')
    require(len(targets) == len(set(targets)) and
            set(arguments(text, 'hyperlink')) <= set(targets), 'Invalid internal hyperlink')
    for cmd in ('ref', 'eqref'):
        require(set(arguments(body + '\n' + '\n'.join(chapters + figures), cmd)) <= set(labels),
                'Undefined cross-reference: ' + cmd)
    ring, scale = list(ring_rows()), list(scale_rows())
    ablations(chapters[3], ring, scale)
    for label, rows in publication_rows():
        table(chapters[2 if label == 'ccg' else 3], 'tabular', label, r'\midrule', rows)
    print(f'VERIFIED: {theorems}/{len(FORMAL_TARGETS)} Lean theorem links; '
          f'{base}+{extra} declarations; '
          f'{len(keys)} references; {len(figures)} figures; {total} Russian words; '
          f'4 A4 controls; 238 A4 optima; 8 C&CG iterations; {3*len(ring)} ring certificates; '
          f'460 schedules; {len(scale)} supply records.')


def prepare_gost(work):
    r"""Use the installed UTF-8 GOST 7.0.5-2008 style under a local name.

    TeX Live 2023 appends the TeX-only command \endinput after the last
    BibTeX EXECUTE. BibTeX rejects it. Keep the installed package intact.
    """
    bst = Path(subprocess.check_output(['kpsewhich', 'ugost2008.bst'], text=True).strip())
    require(bst.is_file(), 'Missing ugost2008.bst from TeX Live')
    source = bst.read_bytes()
    require(b'EXECUTE {end.bib}' in source, 'Unexpected GOST style')
    cleaned = re.sub(rb'(?m)^\\endinput[ \t]*\r?$', b'', source)
    (work / 'bsugost.bst').write_bytes(cleaned)


def printed_map(extracted, numbers):
    """Check the PDF text itself, including unbroken identifiers and printed numbers."""
    source = manuscript(HERE / 'chapters/appendix_lean.tex')
    body, sep, appendix = extracted.rpartition('Приложение A')
    require(sep and re.findall(r'Теорема\s+(\d+\.\d+)\s+\(', body) == numbers,
            'Missing or reordered theorem in the rendered chapters')
    items = re.findall(r'Теорема\s+(\d+\.\d+)\.\s+(\w+)', appendix)
    expected = [(n, name.rsplit('.', 1)[1]) for n, name in zip(numbers, FORMAL_TARGETS, strict=True)]
    require(Counter(items) == Counter(expected), 'Incorrect printed theorem-to-Lean links')
    identifiers = arguments(source, 'leangroup') + arguments(source, 'leanref')
    for name in identifiers:
        require(len(re.findall(r'\b' + re.escape(name) + r'\b', appendix)) == 1,
                'Missing, broken or duplicated identifier in PDF: ' + name)
    revisions = re.findall(r'\\texttt\{([0-9a-f]{40})\}', source)
    require(revisions == re.findall(r'\b[0-9a-f]{40}\b', appendix), 'Proof revisions missing in PDF')


def check_label_pages(aux, entries, labels):
    """A label written before a page break can disagree with its live hyperlink."""
    source = aux.decode('utf-8')
    rows = re.findall(r'^\\newlabel\{([^}]+)\}\{\{[^}]*\}\{(\d+)\}.*?\}\{([^{}]+)\}\{\}\}\s*$',
                      source, re.M)
    require(len(rows) == source.count(r'\newlabel{') and
            Counter(key for key, _, _ in rows) == Counter(labels), 'Missing or malformed AUX label')
    for key, page, dest in rows:
        require(entries.get(dest) == int(page), 'AUX page differs from PDF target: ' + key)
    return len(rows)


def pdf_links(pdf, pages, numbers, aux):
    """Confirm the chapter destinations and all external bibliography links offline."""
    dests = subprocess.check_output(['pdfinfo', '-dests', pdf], text=True)
    pairs = re.findall(r'^\s*(\d+)\s+\[.*?\]\s+"([^"]+)"\s*$', dests, re.M)
    entries = {key: int(page) for page, key in pairs}
    require(len(entries) == len(pairs) and all(1 <= p <= len(pages) for p in entries.values()),
            'Duplicate or out-of-range PDF destination')
    paths = [HERE / 'main.tex', *(HERE / (n + '.tex') for n in INPUTS),
             *(figure_path(n) for n in FIGURE_ORDER)]
    labels = [key for path in paths for key in arguments(manuscript(path), 'label')]
    checked = check_label_pages(aux, entries, labels + ['LastPage'])
    for kind, nums in [('theorem', numbers), ('corollary', ['2.1', '2.2'])]:
        title = 'Теорема' if kind == 'theorem' else 'Следствие'
        for num in nums:
            page = entries.get(kind + '.' + num)
            require(page and re.search(title + r'\s+' + re.escape(num) + r'\s+\(', pages[page-1]),
                    'Statement link points to the wrong page: ' + num)
    bib = manuscript(HERE / 'references.bib')
    keys = set(bib_keys(bib))
    citations = re.findall(r'^\\bibcite\{([^}]+)\}\{(\d+)\}', aux.decode('utf-8'), re.M)
    require({key[5:] for key in entries if key.startswith('cite.')} == keys and
            Counter(key for key, _ in citations) == Counter(keys) and
            [int(n) for _, n in citations] == list(range(1, len(keys)+1)),
            'Missing or unordered bibliography destination')
    for key, number in citations:
        page = pages[entries['cite.' + key]-1]
        require(re.search(r'^\s*\[' + number + r'\]', page, re.M),
                'Citation target points to wrong page: ' + key)
    expected = {'https://doi.org/' + d for d in re.findall(r'\bdoi\s*=\s*\{([^}]+)\}', bib)}
    expected.update(re.findall(r'\\href\{(https://[^}]+)\}', bib))
    urls = subprocess.check_output(['pdfinfo', '-url', pdf], text=True)
    require(set(re.findall(r'^\s*\d+\s+\S+\s+(\S+)\s*$', urls, re.M)) == expected,
            'Missing or unexpected external link in PDF')
    print(f'LINKS: {len(entries)} destinations, {checked} AUX labels, '
          f'{len(keys)} citation targets, {len(expected)} unique bibliography URLs.')


def check_pdf(pdf, aux):
    fonts = subprocess.check_output(['pdffonts', pdf])
    require(len(fonts.splitlines()) > 2 and not re.search(rb'Type\s*3\b', fonts) and
            all(re.search(rb'\byes\s+(?:yes|no)\s+(?:yes|no)\s+\d+\s+\d+\s*$', row)
                for row in fonts.splitlines()[2:]), 'Type 3, missing or unembedded font')
    info = subprocess.check_output(['pdfinfo', pdf])
    match = re.search(rb'^Pages:\s+(\d+)$', info, re.M)
    require(match and 60 <= int(match[1]) <= 85 and b'(A4)' in info, 'Invalid A4 extent')
    count = int(match[1])
    extracted = subprocess.check_output(['pdftotext', '-layout', pdf, '-']).decode('utf-8')
    pages = extracted.rstrip('\f').split('\f')
    require('??' not in extracted and len(pages) == count and all(p.strip() for p in pages),
            'Unresolved mark, empty page or PDF text extraction failure')
    require(f'{count} с.' in pages[1] and f'{count} pages' in pages[2],
            'Abstract page totals differ from physical extent')
    for i, page in enumerate(pages[1:], start=2):
        require(page.strip().splitlines()[-1].strip() == str(i), f'Wrong physical page {i}')
    labels = re.findall(rb'^\\newlabel\{((?:th|an):[^}]+)\}\{\{([^}]*)\}', aux, re.M)
    theorem_ids = [name.decode() for name, _ in labels]
    expected = ['th:' + t for t in FORMAL_TARGETS]
    numbers = [str(ch) + '.' + str(i) for ch, end in [(2, 5), (3, 7), (4, 2)] for i in range(1, end+1)]
    require(theorem_ids == expected and [num.decode() for _, num in labels] == numbers,
            'Typeset theorem numbering or link mismatch')
    printed_map(extracted, numbers)
    pdf_links(pdf, pages, numbers, aux)
    corollaries = re.findall(rb'^\\newlabel\{(cor:[^}]+)\}\{\{([^}]*)\}', aux, re.M)
    require(corollaries == [(key.encode(), f'2.{i}'.encode())
                            for i, key in enumerate(COROLLARIES, 1)], 'Typeset corollary mismatch')
    print(f'PDF: {count} A4 pages, {len(fonts.splitlines())-2} embedded fonts, '
          '0 Type 3, 0 unresolved marks, 0 box or reference warnings.')
    print('PDF SHA-256', hashlib.sha256(pdf.read_bytes()).hexdigest())


def build():
    for name in ('pdflatex', 'bibtex', 'kpsewhich', 'pdffonts', 'pdfinfo', 'pdftotext'):
        require(shutil.which(name), 'Missing required tool: ' + name)
    # No stale aux/bbl files can mask missing citations or old page totals.
    with TemporaryDirectory(dir=HERE, prefix='.typeset-') as tmp:
        work = Path(tmp)
        (work / 'chapters').mkdir()
        shutil.copytree(FIGURES, work / 'figures')
        for file in ['main.tex', 'references.bib', *(c + '.tex' for c in INPUTS)]:
            shutil.copyfile(HERE / file, work / file)
        prepare_gost(work)
        latex = ['pdflatex', '-no-shell-escape', '-halt-on-error', '-interaction=nonstopmode', 'main.tex']
        previous = None
        for args in (latex, ['bibtex', 'main'], latex, latex, latex, latex):
            run = subprocess.run(args, cwd=work, env={**os.environ, 'SOURCE_DATE_EPOCH': '946684800',
                                 'FORCE_SOURCE_DATE': '1', 'TZ': 'UTC'}, stdout=subprocess.PIPE,
                                 stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
            if run.returncode:
                tail = run.stdout.decode('ascii', 'backslashreplace').splitlines()[-12:]
                raise ValueError(args[0] + ' failed:\n' + '\n'.join(tail))
            if args == latex:
                state = tuple((work / ('main.' + ext)).read_bytes()
                              for ext in ('aux', 'toc', 'lot', 'lof', 'out'))
                if state == previous:
                    break
                previous = state
        else:
            raise ValueError('Unstable references, page totals or table of contents')
        log = (work / 'main.log').read_bytes()
        diagnostics = re.findall(rb'^.*(?:Warning|pdfTeX warning|Missing character:|undefined references|Overfull \\[hv]box|Underfull \\[hv]box).*$',
                                 log + (work / 'main.blg').read_bytes(), re.M)
        require(not diagnostics, 'Typesetting diagnostics: ' + repr(diagnostics[:10]))
        pdf = work / 'main.pdf'
        check_pdf(pdf, (work / 'main.aux').read_bytes())
        pdf.replace(HERE / 'main.pdf')
    print('BUILT: thesis/main.pdf')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--verify', action='store_true', help='check manuscript and evidence')
    mode.add_argument('--build', action='store_true', help='verify and typeset the manuscript')
    mode.add_argument('--figures', action='store_true', help='regenerate CSV-driven figures and verify')
    mode.add_argument('--statements', action='store_true', help='print the statement map for review')
    options = parser.parse_args()
    try:
        if options.statements:
            print(statement_map(), end='')
            sys.exit(0)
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

"""Check and typeset the BSU manuscript, offline. No third-party Python packages."""
import argparse
from collections import Counter
import csv
from fractions import Fraction
from itertools import product
from math import ceil, floor
import json
import os
from pathlib import Path
import re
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
    theorems = re.findall(r'\\begin\{theorem\}(.*?)\\end\{theorem\}', text, re.S)
    require(theorems, 'No numbered theorems')
    names = []
    for statement in theorems:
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
    for g in grid:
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


def table(text, env, marker, rows):
    blocks = re.findall(r'\\begin\{' + env + r'\}(.*?)\\end\{' + env + r'\}', text, re.S)
    require(len(blocks) == 1 and blocks[0].count(marker) == 1, 'Missing or duplicate table')
    body = blocks[0].split(marker)[1].strip()
    expected = [' & '.join(map(str, row)) + r' \\' for row in rows] + [r'\bottomrule']
    require(body.splitlines() == expected, 'Printed ' + env + ' rows differ from certificates')


def verify():
    main = manuscript(HERE / 'main.tex')
    require(tuple(arguments(main, 'input')) == INPUTS, 'Chapter input list mismatch')
    require(main.count(r'\begin{document}') == main.count(r'\end{document}') == 1 and
            main.rstrip().endswith(r'\end{document}'), 'Invalid document boundary')
    body = main.split(r'\begin{document}')[1]
    require(tuple(arguments(body, 'input')) == INPUTS and
            tuple(arguments(body, 'bibliography')) == ('references',), 'Disconnected document body')
    require(set((HERE / 'chapters').glob('*.tex')) == {HERE / (n + '.tex') for n in INPUTS},
            'Missing or disconnected chapter')
    chapters = []
    for name in INPUTS:
        chapter = manuscript(HERE / (name + '.tex'))
        require(not arguments(chapter, 'input') and len(arguments(chapter, 'chapter')) == 1,
                'Invalid chapter structure: ' + name)
        environments(chapter, name)
        chapters.append(chapter)
    environments(main, 'main.tex')
    text = '\n'.join([main, *chapters])
    count, theorems = inventory_parity(text, chapters[-1])
    bib = manuscript(HERE / 'references.bib')
    keys = re.findall(r'^\s*@\w+\s*\{\s*([\w:-]+)\s*,', bib, re.M)
    citations = {key.strip() for group in arguments(text, 'cite', True) for key in group.split(',')}
    require(citations and set(keys) == citations and len(set(keys)) == len(keys),
            'Undefined, unused or duplicate bibliography key')
    table(chapters[3], 'tabular', r'\midrule', a4_rows())
    table(chapters[3], 'longtable', r'\endhead', ring_rows())
    print(f'VERIFIED: {theorems} numbered theorems; {count} declarations; {len(keys)} references; '
          '4 A4 enclosures; 108 ring certificates.')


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
        require(not re.search(rb'undefined references|Citation .* undefined|Missing character:', log),
                'Unresolved references or missing glyphs in PDF')
        (work / 'main.pdf').replace(HERE / 'main.pdf')
    print('BUILT: thesis/main.pdf')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--verify', action='store_true', help='check manuscript and evidence')
    mode.add_argument('--build', action='store_true', help='verify and typeset the manuscript')
    options = parser.parse_args()
    try:
        verify()
        if options.build:
            build()
    except (ValueError, OSError, TypeError, KeyError) as exc:
        sys.exit('ERROR: ' + str(exc).encode('ascii', 'backslashreplace').decode())

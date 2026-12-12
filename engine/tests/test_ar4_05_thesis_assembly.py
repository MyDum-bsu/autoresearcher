"""Offline acceptance and negative controls for the BSU thesis."""
from collections import Counter
import csv
from fractions import Fraction
from itertools import combinations
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys

import pytest


ROOT = Path(__file__).resolve().parents[2]
THESIS = ROOT / 'thesis'
CHAPTERS = ('ch1_survey', 'ch2_bridge_formal', 'ch3_adaptivity_lifting',
            'ch4_experiments', 'appendix_lean')
INV = Path('verification/lean/AroProofs/Inventory.lean')


def verify(thesis):
    script = thesis / 'build_thesis.py'
    assert script.is_file(), 'Missing thesis parity gate'
    return subprocess.run([sys.executable, '-B', str(script), '--verify'],
                          capture_output=True, text=True)


def test_thesis_contract():
    for name in ['main.tex', 'references.bib', *(f'chapters/{c}.tex' for c in CHAPTERS)]:
        p = THESIS / name
        assert p.is_file() and p.stat().st_size > 600, f'Missing manuscript content: {name}'
    result = verify(THESIS)
    assert result.returncode == 0, result.stdout + result.stderr
    assert result.stdout.isascii()
    parts = [(THESIS / 'main.tex').read_text()] + [
        (THESIS / 'chapters' / (c + '.tex')).read_text() for c in CHAPTERS]
    text = '\n'.join(parts)
    declarations = re.findall(r'^#print axioms (\S+)$', (ROOT / INV).read_text(), re.M)
    anchors = re.findall(r'\\leanref\{([^{}]+)\}', text)
    assert declarations and len(set(declarations)) == len(declarations)
    assert Counter(anchors) == Counter(declarations)
    bib = (THESIS / 'references.bib').read_text()
    cited = {k.strip() for group in re.findall(r'\\cite(?:\[[^]]*\])?\{([^}]+)\}', text)
             for k in group.split(',')}
    assert len(cited) >= 40 and cited == set(re.findall(r'@\w+\{([^,]+),', bib))
    assert not re.search(r'/home/|verification/|research/|Run-02|Graveyard|[0-9a-f]{64}',
                         text + bib, re.I)


def test_survey_depth_and_structure():
    source = (THESIS / 'chapters/ch1_survey.tex').read_text(encoding='utf-8')
    chapter = re.sub(r'(?<!\\)%[^\n]*', '', source)
    prose = re.sub(r'\\begin\{(longtable|tabular)\}.*?\\end\{\1\}|\$[^$]*\$|\\\[.*?\\\]',
                   ' ', chapter, flags=re.S)
    words = re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose)
    assert len(words) >= 3200, f'Chapter 1 has only {len(words)} Russian prose words'
    cited = {key.strip() for group in re.findall(r'\\cite(?:\[[^]]*\])?\{([^}]+)\}', chapter)
             for key in group.split(',')}
    bib = (THESIS / 'references.bib').read_text(encoding='ascii')
    assert len(cited) >= 25 and cited <= set(re.findall(r'^@\w+\{([^,]+),', bib, re.M))
    sections = re.split(r'\\section\{', chapter)[1:]
    assert len(sections) == 5 and 'fig_information_structures' in sections[3]
    matrix = re.search(r'\\begin\{(tabular|longtable)\}(.*?)\\end\{\1\}', sections[3], re.S)
    assert matrix and sum(row.count('&') >= 4 for row in matrix[2].split(r'\\')) >= 9
    # The assembly gate also checks balanced environments and both raw and printed artifact text.
    result = verify(THESIS)
    assert result.returncode == 0, result.stderr


FIGURES = ('information_structures', 'phase_diagram', 'zonotope_geometry',
           'd200_scaling', 'ccg_and_scale', 'memory_tradeoff')


def test_bridge_depth_and_structure():
    source = (THESIS / 'chapters/ch2_bridge_formal.tex').read_text(encoding='utf-8')
    chapter = re.sub(r'(?<!\\)%[^\n]*', '', source)
    prose = re.sub(r'\\begin\{(longtable|tabular)\}.*?\\end\{\1\}|\$[^$]*\$|\\\[.*?\\\]',
                   ' ', chapter, flags=re.S)
    words = re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose)
    assert len(words) >= 3500, f'Chapter 2 has only {len(words)} Russian prose words'
    sections = re.split(r'\\section\{', chapter)[1:]
    assert len(sections) == 5
    targets = ('BridgeFormalV2.Proofs.expansion', 'BridgeFormalV2.Proofs.epigraph_equality',
               'BridgeFormalV3.Proofs.exact_tightening',
               'AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_source',
               'AroProofs.P5ZonotopeExactness.adr_exact_of_generator_alignment')
    assert re.findall(r'\\label\{th:([^}]+)\}', chapter) == list(targets)
    for kind in ('theorem', 'lemma', 'corollary'):
        endings = re.findall(r'\\end\{' + kind + r'\}', chapter)
        proved = re.findall(r'\\end\{' + kind + r'\}\s*\\begin\{proof\}.+?\\end\{proof\}', chapter, re.S)
        assert endings and len(proved) == len(endings)
    assert set(re.findall(r'\\input\{figures/fig_([^}]+)\}', sections[3])) == {
        'phase_diagram', 'zonotope_geometry'}
    matrix = re.search(r'\\begin\{longtable\}(.+?)\\end\{longtable\}', sections[3], re.S)
    dossier = ROOT / 'papers/dossiers/tier1-ogu-aro-bridge/02_assumption_necessity.json'
    records = json.loads(dossier.read_text())
    assert matrix and r'\label{tab:bridge-necessity}' in matrix[1]
    rows = re.findall(r'^.* & .* & (.*) \\\\$', matrix[1], re.M)
    assert len(rows) >= len(records)
    for witness, count in Counter(r['witness_id'] for r in records if 'witness_id' in r).items():
        assert sum(witness in evidence for evidence in rows) >= count
    result = verify(THESIS)
    assert result.returncode == 0, result.stderr


def test_adaptivity_depth_and_structure():
    source = (THESIS / 'chapters/ch3_adaptivity_lifting.tex').read_text(encoding='utf-8')
    chapter = re.sub(r'(?<!\\)%[^\n]*', '', source)
    prose = re.sub(r'\$[^$]*\$|\\\[.*?\\\]', ' ', chapter, flags=re.S)
    words = re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose)
    assert len(words) >= 3500, f'Chapter 3 has only {len(words)} Russian prose words'
    sections = re.split(r'\\section\{', chapter)[1:]
    assert len(sections) == 5
    assert re.findall(r'\\input\{([^{}]+)\}', sections[1]) == ['figures/fig_memory_tradeoff']
    for section, minimum in zip(sections[:4], (1, 3, 1, 1)):
        assert len(re.findall(r'\\begin\{proof\}.+?\\end\{proof\}', section, re.S)) >= minimum
    algorithms = re.findall(r'\\begin\{algorithm\}(.+?)\\end\{algorithm\}', sections[3], re.S)
    assert len(algorithms) == 2
    assert all(re.search(r'\\begin\{algpseudocode\}.+?\\end\{algpseudocode\}', block, re.S)
               for block in algorithms)
    # Also check printed artifact text and the exact appendix/inventory bijection.
    result = verify(THESIS)
    assert result.returncode == 0, result.stderr


def test_experimental_depth_and_sections():
    parts = [(THESIS / 'main.tex').read_text(), *[(THESIS / 'chapters' / (c + '.tex')).read_text()
             for c in CHAPTERS]]
    counts = []
    for part in parts:
        src = re.sub(r'(?<!\\)%[^\n]*', '', part)
        prose = re.sub(r'\\begin\{(longtable|tabular)\}.*?\\end\{\1\}|\$[^$]*\$|\\\[.*?\\\]',
                       ' ', src, flags=re.S)
        counts.append(len(re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose)))
    assert counts[4] >= 3500 and min(counts[1:5]) >= 2800 and sum(counts) >= 13500, counts
    sections = re.split(r'\\section\{', parts[4])[1:]
    assert len(sections) == 6 and r'\frontchapter{Заключение}' in sections[-1]
    assert parts[4].count(r'\frontchapter{Заключение}') == 1
    assert 'figures/fig_d200_scaling' in sections[2] and 'figures/fig_ccg_and_scale' in sections[3]
    assert parts[-1].count(r'\begin{longtable}') >= 2
    assert sum(s.count(r'\begin{proof}') for s in parts[2:4]) >= 10


def test_scale_table_matches_all_measurements():
    from decimal import Decimal
    rows = (THESIS / 'chapters/ch4_experiments.tex').read_text().splitlines()
    with (ROOT / 'research/ASTRA_S1_SCALE.csv').open() as f:
        for r in csv.DictReader(f):
            cols = [r['d'], r['T'], r['policy'].replace('_', r'\_')]
            cols.extend(r[k] for k in ('LP_vars', 'LP_rows', 'LP_nnz', 'nit'))
            cols.extend(f'{Decimal(r[k])*1000:.3f}' for k in ('linprog_s', 'build_solve_s'))
            assert r['L'] == r['U']
            assert rows.count(' & '.join(cols + [r['L']]) + r' \\') == 1


def test_foundation_inventory():
    bib = (THESIS / 'references.bib').read_text(encoding='ascii')
    assert len(set(re.findall(r'^@\w+\{([^,]+),', bib, re.M))) >= 42
    figures = {p.stem for p in (THESIS / 'figures').glob('fig_*.tex')}
    assert figures == {'fig_' + name for name in FIGURES}
    for stem in figures:
        source = (THESIS / 'figures' / (stem + '.tex')).read_text()
        assert r'\begin{tikzpicture}' in source and r'\end{tikzpicture}' in source
        assert not re.search(r'includegraphics|matplotlib|\.png|\.pdf', source)


def test_certified_plot_points():
    """Independent oracle: compare the plotted series, not just generator bytes."""
    dossiers = ROOT / 'papers/dossiers'

    def points(name):
        text = (THESIS / 'figures' / ('fig_' + name + '.tex')).read_text()
        return [[(int(x), Fraction(y)) for x, y in re.findall(r'\((\d+),([-\d.]+)\)', series)]
                for series in re.findall(r'coordinates \{([^}]+)\};', text)]

    def expected(path, x, y, *columns, include=lambda r: True):
        groups = {}
        with path.open(newline='') as file:
            for row in csv.DictReader(file):
                if include(row):
                    groups.setdefault(tuple(row[c] for c in columns), []).append(
                        (int(row[x]), Fraction(row[y])))
        return [sorted(values) for values in groups.values()]

    def matches(actual, reference):
        assert sorted(actual) == sorted(reference)

    matches(points('d200_scaling'), expected(ROOT / 'research/FRONTIER_D200_BENCHMARK.csv',
            'd', 'L', 'method', 'schedule', 'budget'))
    matches(points('phase_diagram'), expected(dossiers / 'tier1-ogu-aro-bridge/phase_map.csv',
            'r', 'U', 'instance', 'method'))
    matches(points('memory_tradeoff'), expected(dossiers / 'tier2a-closure-scheduling/memory_tradeoff.csv',
            'bits', 'loss_L', 'T', include=lambda r: r['dyadic_boundary'] == '1' and int(r['bits']) <= 7))
    matches(points('ccg_and_scale'), [group for field in ('LP_vars', 'LP_nnz', 'U', 'linprog_s')
            for group in expected(ROOT / 'research/ASTRA_S1_SCALE.csv', 'T', field, 'policy',
                                  include=lambda r: r['d'] == '200')])


def test_plot_regeneration(manuscript_copy):
    path = manuscript_copy / 'figures/fig_memory_tradeoff.tex'
    assert path.is_file(), 'Missing rate-distortion figure'
    expected = path.read_bytes()
    path.write_bytes(expected.replace(b'(0,1)', b'(0,2)', 1))
    assert path.read_bytes() != expected
    assert verify(manuscript_copy).returncode != 0
    for _ in range(2):
        subprocess.run([sys.executable, str(manuscript_copy / 'build_thesis.py'), '--figures'],
                       check=True)
        assert path.read_bytes() == expected
    assert verify(manuscript_copy).returncode == 0


def test_clean_pdf_build(manuscript_copy):
    if shutil.which('pdflatex'):
        subprocess.run([sys.executable, str(manuscript_copy / 'build_thesis.py'), '--build'],
                       check=True)
        pdf = manuscript_copy / 'main.pdf'
        assert pdf.read_bytes().startswith(b'%PDF-')
        info = subprocess.check_output(['pdfinfo', str(pdf)], text=True)
        assert 60 <= int(re.search(r'^Pages:\s+(\d+)', info, re.M)[1]) <= 85
        assert '(A4)' in info
        if shutil.which('pdffonts'):
            fonts = subprocess.check_output(['pdffonts', str(pdf)])
            assert b'Type 3' not in fonts


def test_all_published_ring_costs():
    p = THESIS / 'chapters/ch4_experiments.tex'
    assert p.is_file(), 'Missing certified experiment tables'
    costs = {}
    for d, b, schedule, dates, static, affine, lifted in re.findall(
            r'^(\d+) & (\d+) & \\(optimal|uniform|greedy) & ([\d,]+) & (\d+) & (\d+) & (\d+) ',
            p.read_text(), re.M):
        for m, v in zip(('M0', 'ADR', 'P7_lifted'), (static, affine, lifted)):
            key = int(d), int(b), schedule, tuple(map(int, dates.split(','))), m
            assert key not in costs
            costs[key] = (int(v), int(v))
    records = json.loads((ROOT / 'research/FRONTIER_D200_CERTIFICATES.json').read_text())['records']
    assert len(records) == 4 * 3 * 3 * 3 and len(costs) == 5 * 3 * 3 * 3
    # Independent of the segment DP: enumerate every admissible subset and sum
    # the forced reserves on the aligned pulse (two sites) or the zero path.
    def totals(d, dates):
        m0 = adr = lifted = 0
        for t in range(1, 9):
            s = max((u for u in dates if u <= t), default=0)
            h = t - s
            m0 += 2 * d * t
            adr += d * (t + max(0, h - s))
            lifted += 2 * (t + max(0, h - s)) + (d-2) * 2 * h
        return m0, adr, lifted

    for d in (20, 50, 100, 150, 200):
        def rank(ds):
            return totals(d, ds)[2], ds

        greedy = ()
        for b in (1, 2, 3):
            choices = list(combinations(range(1, 9), b))
            greedy = min((ds for ds in choices if set(greedy) <= set(ds)), key=rank)
            for schedule, dates in [('optimal', min(choices, key=rank)), ('greedy', greedy),
                                    ('uniform', tuple(i*9//(b+1) for i in range(1, b+1)))]:
                for method, v in zip(('M0', 'ADR', 'P7_lifted'), totals(d, dates)):
                    assert costs[d, b, schedule, dates, method] == (v, v)
    for r in records:
        assert costs[r['d'], r['budget'], r['schedule'], tuple(r['dates']), r['method']] == (r['L'], r['U'])


@pytest.fixture
def manuscript_copy(tmp_path):
    target = tmp_path / 'thesis'
    shutil.copytree(THESIS, target, ignore=shutil.ignore_patterns('*.pdf', '__pycache__'))
    for name in ('verification', 'research', 'papers', 'domains'):
        (tmp_path / name).symlink_to(ROOT / name, target_is_directory=True)
    return target


@pytest.mark.parametrize('stem', CHAPTERS[:4])
def test_depth_gate_counts_prose_not_comments(manuscript_copy, stem):
    chapter = manuscript_copy / 'chapters' / (stem + '.tex')
    # Preserve every TeX structure, title and link while removing prose tokens.
    src = re.sub(r'(?m)^[А-ЯЁ][^\n]*', lambda m: re.sub(r'[А-Яа-яЁё]+', 'x', m[0]),
                 chapter.read_text())
    chapter.write_text(src + '\n% ' + 'слово ' * 4000)
    result = verify(manuscript_copy)
    assert result.returncode == 1 and 'Insufficient Russian prose' in result.stderr


@pytest.mark.parametrize(('file', 'fragment'), [
    ('chapters/ch1_survey.tex', 'Run-0{}2'),
    ('chapters/ch2_bridge_formal.tex', 'Grave{{}{}}yard'),
    ('chapters/ch3_adaptivity_lifting.tex', r'unattested\_dr{a}ft'),
    ('chapters/ch4_experiments.tex', 'a' * 32 + '{}{}' + 'b' * 32),
    ('chapters/appendix_lean.tex', '/ho{}me/private'),
    ('main.tex', 'verifi{% omitted newline\n}cation/private'),
    ('references.bib', 'Dark{}factory'),
    ('figures/fig_information_structures.tex', 'Dark{}factory'),
])
def test_gate_rejects_grouped_artifact(manuscript_copy, file, fragment):
    p = manuscript_copy / file
    source = p.read_text()
    if file == 'main.tex':
        source = source.replace(r'\tableofcontents', fragment + '\n' + r'\tableofcontents')
    elif file.endswith('.bib'):
        source = source.replace('The construction', fragment + ' The construction', 1)
    else:
        source += '\n' + fragment + '\n'
    assert fragment in source
    p.write_text(source)
    result = verify(manuscript_copy)
    assert result.returncode == 1 and 'Internal artifact' in result.stderr, result


def test_literal_printed_braces_are_not_empty_groups(manuscript_copy):
    p = manuscript_copy / 'chapters/ch1_survey.tex'
    p.write_text(p.read_text() + r' Run-0\{\}2')
    result = verify(manuscript_copy)
    assert result.returncode == 0, result.stderr


@pytest.mark.parametrize(('file', 'pattern', 'substitute'), [
    ('main.tex', r'\\input\{[^}]+\}', ''),
    ('chapters/ch2_bridge_formal.tex', r'\\input\{figures/fig_phase_diagram\}', ''),
    ('chapters/ch2_bridge_formal.tex', r'\\input\{figures/fig_zonotope_geometry\}', r'\g<0>\g<0>'),
    ('chapters/ch2_bridge_formal.tex', r'\\end\{theorem\}', r'\\end{proof}'),
    ('chapters/ch2_bridge_formal.tex', r'\\label\{th:[^}]+\}', ''),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\input\{figures/fig_memory_tradeoff\}', ''),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\label\{an:o2\}', r'\\label{an:ring}'),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\end\{analytic\}\s*\\begin\{proof\}',
     r'\\end{analytic}\\section{Detached}\\begin{proof}'),
    ('chapters/appendix_lean.tex', r'\\leanref\{[^}]+\}', ''),
    ('chapters/appendix_lean.tex', r'\\leanref\{[^}]+\}', r'\g<0>\g<0>'),
    ('chapters/ch1_survey.tex', r'\\cite(?:\[[^]]*\])?\{[^}]+\}', r'\\cite{undefined}'),
    ('chapters/ch4_experiments.tex', r' & 1440 & 840 & 660 ', ' & 1440 & 840 & 661 '),
    ('chapters/ch4_experiments.tex', '2.905827967435', '2.905827967439'),
    ('chapters/ch4_experiments.tex', r'\\frontchapter\{Заключение\}', 'Заключение'),
    ('chapters/ch4_experiments.tex', '1.115087641305', '1.115087641306'),
    ('chapters/ch4_experiments.tex', r'585894900', '585894901'),
    ('chapters/ch4_experiments.tex', r'693/13', '694/13'),
    ('chapters/ch4_experiments.tex', r' & 281.139 &', ' & 281.140 &'),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\begin\{algorithm\}[\s\S]+?\\end\{algorithm\}', ''),
    ('references.bib', r'\Z', '\n% Run-02'),
    ('references.bib', r'year = \{2002\}', r'year = 2002}'),
])
def test_gate_rejects_drift(manuscript_copy, file, pattern, substitute):
    p = manuscript_copy / file
    changed, n = re.subn(pattern, substitute, p.read_text(), count=1)
    assert n == 1
    p.write_text(changed)
    result = verify(manuscript_copy)
    assert result.returncode == 1 and result.stderr.isascii(), result

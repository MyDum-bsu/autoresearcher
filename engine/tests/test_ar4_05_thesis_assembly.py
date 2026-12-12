"""Offline acceptance and negative controls for the BSU thesis."""
from collections import Counter
import csv
from fractions import Fraction
import hashlib
from itertools import combinations, product
import json
from pathlib import Path
import re
import runpy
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


@pytest.fixture(scope='module')
def verified_thesis():
    # The root manuscript is immutable. Every drift check runs on a fresh copy.
    return verify(THESIS)


def test_thesis_contract(verified_thesis):
    for name in ['main.tex', 'references.bib', *(f'chapters/{c}.tex' for c in CHAPTERS)]:
        p = THESIS / name
        assert p.is_file() and p.stat().st_size > 600, f'Missing manuscript content: {name}'
    result = verified_thesis
    assert result.returncode == 0, result.stdout + result.stderr
    assert result.stdout.isascii()
    parts = [(THESIS / 'main.tex').read_text()] + [
        (THESIS / 'chapters' / (c + '.tex')).read_text() for c in CHAPTERS]
    text = '\n'.join(parts)
    inventories = [re.findall(r'^#print axioms (\S+)$', path.read_text(), re.M)
                   for path in (ROOT / INV, THESIS / 'ThesisAudit.lean')]
    assert list(map(len, inventories)) == [174, 11]
    declarations = inventories[0] + inventories[1]
    with (THESIS / 'lean_registry.tsv').open() as f:
        rows = list(csv.DictReader(f, delimiter='\t'))
    assert len(set(declarations)) == len(declarations)
    assert [r['declaration'] for r in rows] == declarations
    assert all(':' in r['type'] and set(filter(None, r['axioms'].split(','))) <=
               {'propext', 'Classical.choice', 'Quot.sound'} for r in rows)
    # The appendix is a thematic extract. Resolve short names in their actual groups.
    groups = re.split(r'\\leangroup\{([^{}]+)\}', parts[-1])
    anchors, mapping = [], []
    for namespace, block in zip(groups[1::2], groups[2::2], strict=True):
        anchors.extend(namespace + '.' + short for short in re.findall(r'\\leanref\{(\w+)\}', block))
        for full, short in re.findall(r'\\theoremnumber\{([\w.]+)\}\\leanref\{(\w+)\}', block):
            assert full == namespace + '.' + short
            mapping.append(full)
    assert len(anchors) == len(set(anchors))
    assert set(inventories[1]) <= set(anchors) <= set(declarations)
    theorems = re.findall(r'\\begin\{theorem\}\[[^]]+\]\\label\{th:([\w.]+)\}', text)
    assert len(theorems) == text.count(r'\begin{theorem}') == 14
    assert Counter(mapping) == Counter(theorems) and '14/14' in result.stdout
    bib = (THESIS / 'references.bib').read_text()
    cited = {k.strip() for group in re.findall(r'\\cite(?:\[[^]]*\])?\{([^}]+)\}', text)
             for k in group.split(',')}
    assert len(cited) >= 40 and cited == set(re.findall(r'@\w+\{([^,]+),', bib))
    assert not re.search(r'/home/|verification/|research/|Run-02|Graveyard|[0-9a-f]{64}',
                         text + bib, re.I)


def test_types_and_sources_have_one_digest_each():
    manifest = (THESIS / 'lean_manifest.sha256').read_text().splitlines()
    files = {}
    for line in manifest:
        digest, rel = line.split('  ')
        assert rel not in files and not Path(rel).is_absolute() and '..' not in Path(rel).parts
        assert hashlib.sha256((ROOT / rel).read_bytes()).hexdigest() == digest
        files[rel] = digest
    bindings = {'thesis/lean_registry.tsv', 'thesis/ThesisAudit.lean',
                *(str(path.relative_to(ROOT)) for path in (THESIS / 'ThesisProofs').glob('*.lean'))}
    assert {name for name in files if name.startswith('thesis/')} == bindings
    assert len([name for name in files if name.startswith('verification/') and
                name.endswith('.lean')]) == 47
    assert {str(INV), 'verification/lean/lean-toolchain', 'verification/lean/lake-manifest.json',
            'verification/lean/manifests/frozen-core-sha256.json'} <= files.keys()


def test_statement_digests_and_supporting_results():
    with (THESIS / 'statement_map.tsv').open() as stream:
        rows = list(csv.DictReader(stream, delimiter='\t'))
    with (THESIS / 'lean_registry.tsv').open() as stream:
        registry = {r['declaration'] for r in csv.DictReader(stream, delimiter='\t')}
    statements = {}
    for chapter in CHAPTERS[:4]:
        source = (THESIS / 'chapters' / (chapter + '.tex')).read_text()
        source = re.sub(r'(?<!\\)%[^\n]*', '', source)
        for _, body in re.findall(r'\\begin\{(theorem|corollary)\}(.*?)\\end\{\1\}', source, re.S):
            key = re.search(r'\\label\{((?:th|cor):[^}]+)\}', body)[1]
            assert key not in statements
            statements[key] = hashlib.sha256(' '.join(body.split()).encode()).hexdigest()
    assert len(rows) == len(statements) == 16
    assert [(r['label'], r['statement_sha256']) for r in rows] == list(statements.items())
    assert len({r['primary'] for r in rows}) == len(rows)
    for row in rows:
        if row['label'].startswith('th:'):
            assert row['label'] == 'th:' + row['primary']
        assert row['primary'] in registry
        assert set(filter(None, row['additional_results'].split(','))) <= registry
    command = [sys.executable, '-B', THESIS / 'build_thesis.py', '--statements']
    assert subprocess.check_output(command) == (THESIS / 'statement_map.tsv').read_bytes()


def test_survey_depth_and_structure(verified_thesis):
    source = (THESIS / 'chapters/ch1_survey.tex').read_text(encoding='utf-8')
    chapter = re.sub(r'(?<!\\)%[^\n]*', '', source)
    prose = re.sub(r'\\begin\{(longtable|tabular)\}.*?\\end\{\1\}|\$[^$]*\$|\\\[.*?\\\]',
                   ' ', chapter, flags=re.S)
    words = re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose)
    assert len(words) >= 3200, f'Chapter 1 has only {len(words)} Russian prose words'
    cited = {key.strip() for group in re.findall(r'\\cite(?:\[[^]]*\])?\{([^}]+)\}', chapter)
             for key in group.split(',')}
    bib = (THESIS / 'references.bib').read_text(encoding='utf-8')
    assert len(cited) >= 25 and cited <= set(re.findall(r'^@\w+\{([^,]+),', bib, re.M))
    sections = re.split(r'\\section\{', chapter)[1:]
    assert len(sections) == 5 and 'fig_information_structures' in sections[3]
    matrix = re.search(r'\\begin\{(tabular|longtable)\}(.*?)\\end\{\1\}', sections[3], re.S)
    assert matrix and sum(row.count('&') >= 4 for row in matrix[2].split(r'\\')) >= 9
    # The assembly gate also checks balanced environments and both raw and printed artifact text.
    result = verified_thesis
    assert result.returncode == 0, result.stderr


FIGURES = ('information_structures', 'zonotope_geometry', 'memory_tradeoff',
           'phase_diagram', 'd200_scaling', 'scale')


def test_bridge_depth_and_structure(verified_thesis):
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
    assert re.findall(r'\\input\{figures/fig_([^}]+)\}', sections[3]) == ['zonotope_geometry']
    matrix = re.search(r'\\begin\{longtable\}(.+?)\\end\{longtable\}', sections[3], re.S)
    dossier = ROOT / 'papers/dossiers/tier1-ogu-aro-bridge/02_assumption_necessity.json'
    records = json.loads(dossier.read_text())
    assert matrix and r'\label{tab:bridge-necessity}' in matrix[1]
    rows = re.findall(r'^.* & .* & (.*) \\\\$', matrix[1], re.M)
    assert len(rows) >= len(records)
    for witness, count in Counter(r['witness_id'] for r in records if 'witness_id' in r).items():
        assert sum(witness in evidence for evidence in rows) >= count
    result = verified_thesis
    assert result.returncode == 0, result.stderr


def test_adaptivity_depth_and_structure(verified_thesis):
    source = (THESIS / 'chapters/ch3_adaptivity_lifting.tex').read_text(encoding='utf-8')
    chapter = re.sub(r'(?<!\\)%[^\n]*', '', source)
    prose = re.sub(r'\$[^$]*\$|\\\[.*?\\\]', ' ', chapter, flags=re.S)
    words = re.findall(r'[А-Яа-яЁё]+(?:-[А-Яа-яЁё]+)*', prose)
    assert len(words) >= 3500, f'Chapter 3 has only {len(words)} Russian prose words'
    sections = re.split(r'\\section\{', chapter)[1:]
    assert len(sections) == 5
    assert re.findall(r'\\input\{([^{}]+)\}', sections[1]) == ['figures/fig_memory_tradeoff']
    for section, minimum in zip(sections[:4], (2, 3, 2, 2)):
        assert len(re.findall(r'\\begin\{proof\}.+?\\end\{proof\}', section, re.S)) >= minimum
    algorithms = re.findall(r'\\begin\{algorithm\}(.+?)\\end\{algorithm\}', sections[3], re.S)
    assert len(algorithms) == 2
    assert all(re.search(r'\\begin\{algpseudocode\}.+?\\end\{algpseudocode\}', block, re.S)
               for block in algorithms)
    # Also check printed artifact text and the exact theorem/appendix bijection.
    result = verified_thesis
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
    assert 'figures/fig_phase_diagram' in sections[1]
    assert 'figures/fig_d200_scaling' in sections[2] and 'figures/fig_scale' in sections[3]
    assert parts[-1].count(r'\leangroup{') >= 14 and parts[-1].count(r'\theoremnumber{') == 14
    assert r'lean\_registry.tsv' in parts[-1] and r'\#print axioms' in parts[-1]
    assert sum(s.count(r'\begin{proof}') for s in parts[2:4]) >= 10


def test_scale_table_matches_all_measurements():
    rows = (THESIS / 'chapters/ch4_experiments.tex').read_text().splitlines()
    with (ROOT / 'research/ASTRA_S1_SCALE.csv').open() as f:
        archive = list(csv.DictReader(f))
    with (THESIS / 'scale_times.csv').open() as f:
        timed = list(csv.DictReader(f))
    assert len(archive) == len(timed) == 72
    groups = {}
    names = {'static': 'M0', 'lag_adr': 'Лаг', 'adr': 'ADR', 'lifted_adr': 'Модуль'}
    for r, recent in zip(archive, timed, strict=True):
        assert all(r[k] == recent[k] for k in ('d', 'T', 'policy'))
        assert r['L'] == r['U'] == recent['value']
        assert Fraction(r['build_solve_s']) >= Fraction(r['linprog_s']) > 0
        assert Fraction(recent['build_solve_ms']) >= Fraction(recent['solve_ms']) > 0
        key = tuple(r[k] for k in ('d', 'T', 'm', 'gamma'))
        group = groups.setdefault(key, {})
        assert r['policy'] not in group
        group[r['policy']] = r['L']
        if r['d'] == '200':
            cols = [r['T'], names[r['policy']], r['LP_vars'], r['LP_rows'], r['LP_nnz'], recent['nit']]
            cols += [recent[k].replace('.', ',') for k in ('solve_ms', 'build_solve_ms')]
            assert rows.count(' & '.join(cols) + r' \\') == 1
    assert len(groups) == 18
    for key, values in groups.items():
        assert set(values) == set(names)
        assert rows.count(' & '.join([*key, *(values[method] for method in names)]) + r' \\') == 1


def test_dense_supply_rows_before_symmetrisation(monkeypatch):
    """Exact primal and dual witnesses for d=3, T=4, m=2, budget 3 and lag 2."""
    monkeypatch.syspath_prepend(str(THESIS))
    from check_experiments import intercept, scale_value

    # In each orthant the budget set is an integral box with one cardinality
    # constraint. The ternary grid contains every vertex of every orthant.
    paths = [z for z in product((-1, 0, 1), repeat=9) if sum(map(abs, z)) <= 3]
    assert len(paths) == 835
    lifted = [0] * len(paths)
    total = 0
    # Each tuple gives the stage, a tight intercept and an attaining slope.
    for t, b, a in [(1, 1, Fraction(1, 2)), (2, Fraction(3, 2), Fraction(1, 2)),
                    (3, Fraction(9, 4), Fraction(3, 4))]:
        assert intercept(2, 3, t, min(2, t)) == b
        observed = set(range(3*max(0, t-2), 3*t))
        for i in range(3):
            route = {j for j in range(3*t) if j % 3 in (i, (i+1) % 3)}
            seen, hidden = route & observed, route - observed
            # Mix two paths. At t=3 place +1/4 or -3/4 on each visible
            # route entry and spend the two hidden units on the positive path.
            pos_load = (2, 3, 1)[t-1]
            neg_load = (2, 3, 3)[t-1]
            plus = [Fraction(pos_load, len(seen)) if j in seen else int(j in hidden)
                    for j in range(9)]
            minus = [Fraction(-neg_load, len(seen)) if j in seen else 0 for j in range(9)]
            for z in (plus, minus):
                assert max(map(abs, z)) <= 1 and sum(map(abs, z)) <= 3
            # Every observable slope cancels, including the off-route terms.
            # Service on plus and nonnegativity on minus force the intercept.
            # Reflect both paths to get the same lower bound for the other sign.
            weight = Fraction(neg_load, pos_load + neg_load)
            assert all(weight*plus[j] + (1-weight)*minus[j] == 0 for j in observed)
            assert weight*sum(plus[j] for j in route) == b
            total += 2*(i+1)*b  # all intercepts are paid on the common zero path
            for k, z in enumerate(paths):
                v = sum(z[j] for j in route)
                correction = a*sum(z[j] for j in seen)
                assert b + correction >= max(0, v)
                assert b - correction >= max(0, -v)
                lifted[k] += (i+1)*abs(v)
    assert total == 57
    assert max(lifted) == 37 == scale_value(3, 4, 2, 3, 'lifted_adr')[0]



def test_foundation_inventory():
    bib = (THESIS / 'references.bib').read_text(encoding='utf-8')
    assert len(set(re.findall(r'^@\w+\{([^,]+),', bib, re.M))) >= 42
    figures = {p.stem for p in (THESIS / 'figures').glob('fig_*.tex')}
    assert figures == {'fig_' + name for name in FIGURES}
    for stem in figures:
        source = (THESIS / 'figures' / (stem + '.tex')).read_text()
        assert r'\begin{tikzpicture}' in source and r'\end{tikzpicture}' in source
        assert not re.search(r'includegraphics|matplotlib|\.png|\.pdf', source)


DIMS = (20, 50, 100, 150, 200)


def ring_enumeration():
    """Sum forced reserves on the zero path or the aligned two-site pulse."""
    def totals(d, dates):
        m0 = adr = lifted = 0
        for t in range(1, 9):
            s = max((u for u in dates if u <= t), default=0)
            h = t - s
            m0 += 2 * d * t
            adr += d * (t + max(0, h - s))
            lifted += 2 * (t + max(0, h - s)) + (d-2) * 2 * h
        return m0, adr, lifted

    grid, costs = {}, {}
    checked = 0
    for d in DIMS:
        greedy = ()
        for b in (1, 2, 3):
            all_costs = {ds: totals(d, ds) for ds in combinations(range(1, 9), b)}
            checked += len(all_costs)
            p = min(all_costs, key=lambda ds: (all_costs[ds][2], ds))
            a = min(all_costs, key=lambda ds: (all_costs[ds][1], ds))
            greedy = min((ds for ds in all_costs if set(greedy) <= set(ds)),
                         key=lambda ds: (all_costs[ds][2], ds))
            if (d, b) == (200, 3):
                assert [ds for ds, c in all_costs.items() if c[2] == all_costs[p][2]] == [
                    (2, 4, 6), (2, 4, 7), (2, 5, 7)]
            grid[d, b] = p, a, *all_costs[p], all_costs[a][1], all_costs[greedy][2]
            for schedule, dates in [('optimal', p), ('greedy', greedy),
                                    ('uniform', tuple(i*9//(b+1) for i in range(1, b+1)))]:
                for method, v in zip(('M0', 'ADR', 'P7_lifted'), all_costs[dates], strict=True):
                    costs[d, b, schedule, dates, method] = (v, v)
    assert checked == 460 and len(costs) == 135
    return grid, costs


def test_ring_recurrence_boundaries(monkeypatch):
    """Cover d=2, empty and full schedules and multiple optima."""
    monkeypatch.syspath_prepend(str(THESIS))
    from check_experiments import ring_minima

    def score(d, T, dates):
        adr = p7 = 0
        for t in range(1, T+1):
            s = max((x for x in dates if x <= t), default=0)
            h = t-s
            # On the aligned path exactly two sites have the reading +s.
            endpoint = max(0, h+s) + max(0, h-s)
            adr += d*endpoint
            p7 += 2*endpoint + (d-2)*2*h
        return adr, p7

    for d in (2, 3, 5):
        for T in range(1, 7):
            for b in range(T+1):
                costs = {ds: score(d, T, ds) for ds in combinations(range(1, T+1), b)}
                oracle = tuple(min((v[j], ds) for ds, v in costs.items()) for j in (0, 1))
                assert ring_minima(d, T, b) == oracle, (d, T, b)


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

    grid, _ = ring_enumeration()
    assert points('d200_scaling') == [[(d, Fraction(grid[d, b][i], 1000)) for d in DIMS]
                                      for b in (1, 2, 3) for i in (3, 5, 6, 4)]
    with (dossiers / 'tier1-ogu-aro-bridge/phase_map.csv').open(newline='') as f:
        values = list(csv.DictReader(f))
    assert len(values) == 714
    phase = [[(int(row['r']), -Fraction(row[field])) for row in values if
              (row['instance'], row['method']) == (instance, method)]
             for instance in ('a4_printed', 'a4_reconstructed_decimal')
             for method, field in [('Exact ARO', 'L'), ('ADR', 'U'), ('Static', 'U')]]
    assert points('phase_diagram') == phase
    assert (THESIS / 'figures/fig_phase_diagram.tex').read_text().count('fill between') == 2
    matches(points('memory_tradeoff'), expected(dossiers / 'tier2a-closure-scheduling/memory_tradeoff.csv',
            'bits', 'loss_L', 'T', include=lambda r: r['dyadic_boundary'] == '1' and int(r['bits']) <= 7))
    rows = [group for field in ('LP_vars', 'LP_nnz', 'U')
            for group in expected(ROOT / 'research/ASTRA_S1_SCALE.csv', 'T', field, 'policy',
                                  include=lambda r: r['d'] == '200')]
    rows += expected(THESIS / 'scale_times.csv', 'T', 'solve_ms', 'policy',
                     include=lambda r: r['d'] == '200')
    assert points('scale') == rows


def test_plot_regeneration(manuscript_copy):
    generated = ('memory_tradeoff', 'phase_diagram', 'd200_scaling', 'scale')
    paths = [manuscript_copy / 'figures' / ('fig_' + name + '.tex') for name in generated]
    expected = {path: path.read_bytes() for path in paths}
    for path in paths:
        # Corrupt one coordinate, keeping the surrounding TeX syntactically valid.
        changed, n = re.subn(rb'coordinates \{\(\d+,[-\d.]+\)', b'coordinates {(0,999999)',
                             expected[path], count=1)
        assert n == 1 and changed != expected[path]
        path.write_bytes(changed)
        result = verify(manuscript_copy)
        assert result.returncode == 1 and 'Stale generated figure' in result.stderr
        path.write_bytes(expected[path])
    for path in paths:
        path.unlink()
    for _ in range(2):
        subprocess.run([sys.executable, '-B', manuscript_copy / 'build_thesis.py', '--figures'],
                       check=True)
        assert {path: path.read_bytes() for path in paths} == expected
    assert verify(manuscript_copy).returncode == 0


def test_aux_label_pages(monkeypatch):
    """Catch a deferred theorem heading whose label stayed on the preceding page."""
    monkeypatch.syspath_prepend(str(THESIS))
    check = runpy.run_path(str(THESIS / 'build_thesis.py'))['check_label_pages']
    aux = rb'\newlabel{th:proof}{{2.2}{26}{A {nested} title}{theorem.2.2}{}}'
    pages, keys = {'theorem.2.2': 26}, ['th:proof']
    assert check(aux, pages, keys) == 1
    for bad in (aux.replace(b'{26}', b'{25}'), aux.replace(b'theorem.2.2', b'theorem.2.1')):
        with pytest.raises(ValueError, match='AUX page differs'):
            check(bad, pages, keys)
    for bad in (b'', aux + b'\n' + aux, aux[:-2]):
        with pytest.raises(ValueError, match='Missing or malformed'):
            check(bad, pages, keys)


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
        # Changing a rendered number, a short name or a revision must fail
        # even when the TeX source and the aux labels are still intact.
        extracted = subprocess.check_output(['pdftotext', '-layout', pdf, '-'], text=True)
        check = runpy.run_path(str(manuscript_copy / 'build_thesis.py'))['printed_map']
        numbers = [f'{ch}.{i}' for ch, n in [(2, 5), (3, 7), (4, 2)] for i in range(1, n+1)]
        check(extracted, numbers)
        for old, new, message in [
            ('Теорема 2.1. expansion', 'Теорема 2.2. expansion', 'printed theorem'),
            ('fixed_state_iff_lp', 'fixed_state_\niff_lp', 'identifier in PDF'),
            ('c58b47adb340faa641e363aef2a460dc534bf172', '0' * 40, 'revisions missing'),
        ]:
            assert old in extracted
            with pytest.raises(ValueError, match=message):
                check(extracted.replace(old, new), numbers)


def test_all_published_ring_costs():
    p = THESIS / 'chapters/ch4_experiments.tex'
    assert p.is_file(), 'Missing certified experiment tables'
    grid, costs = ring_enumeration()
    published = {}
    for row in re.findall(r'^(\d+(?: & [\d,]+){8}) \\\\$', p.read_text(), re.M):
        d, b, p_dates, a_dates, *values = row.split(' & ')
        key = int(d), int(b)
        assert key not in published
        published[key] = (tuple(map(int, p_dates.split(','))), tuple(map(int, a_dates.split(','))),
                          *map(int, values))
    assert published == grid
    records = json.loads((ROOT / 'research/FRONTIER_D200_CERTIFICATES.json').read_text())['records']
    assert len(records) == 4 * 3 * 3 * 3
    for r in records:
        assert costs[r['d'], r['budget'], r['schedule'], tuple(r['dates']), r['method']] == (r['L'], r['U'])
    with (ROOT / 'research/FRONTIER_D200_BENCHMARK.csv').open() as f:
        archive = {(int(r['d']), int(r['budget']), r['schedule'],
                    tuple(map(int, r['dates'].split(';'))), r['method']): (int(r['L']), int(r['U']))
                   for r in csv.DictReader(f)}
    assert archive == {k: v for k, v in costs.items() if k[0] != 150}


@pytest.fixture
def manuscript_copy(tmp_path):
    target = tmp_path / 'thesis'
    scratch = shutil.ignore_patterns('*.pdf', '__pycache__', '.kernel-*', '.typeset-*')
    shutil.copytree(THESIS, target, ignore=scratch)
    for name in ('verification', 'research', 'papers', 'domains', 'corpus', 'engine'):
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
        source = source.replace('Optimal strategy with one', fragment + ' Optimal strategy with one', 1)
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
    ('chapters/ch4_experiments.tex', r'\\input\{figures/fig_phase_diagram\}', ''),
    ('chapters/ch2_bridge_formal.tex', r'\\input\{figures/fig_zonotope_geometry\}', r'\g<0>\g<0>'),
    ('chapters/ch2_bridge_formal.tex', r'\\end\{theorem\}', r'\\end{proof}'),
    ('chapters/ch2_bridge_formal.tex', r'\\label\{th:[^}]+\}', ''),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\input\{figures/fig_memory_tradeoff\}', ''),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\label\{th:ThesisProofs\.Separation\.exact_separation\}', r'\\label{th:ThesisProofs.Ring.exact_ring}'),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\end\{theorem\}\s*\\begin\{proof\}',
     r'\\end{theorem}\\section{Detached}\\begin{proof}'),
    ('chapters/appendix_lean.tex', r'\\leanref\{[^}]+\}', ''),
    ('chapters/appendix_lean.tex', r'\\leanref\{[^}]+\}', r'\g<0>\g<0>'),
    ('chapters/ch1_survey.tex', r'\\cite(?:\[[^]]*\])?\{[^}]+\}', r'\\cite{undefined}'),
    ('chapters/ch4_experiments.tex', r' & 1440 & 840 & 660 ', ' & 1440 & 840 & 661 '),
    ('chapters/ch4_experiments.tex', '2,905827967435', '2,905827967439'),
    ('chapters/ch4_experiments.tex', r'\\frontchapter\{Заключение\}', 'Заключение'),
    ('chapters/ch4_experiments.tex', '1,139792264', '1,139792265'),
    ('chapters/ch4_experiments.tex', r'585894900', '585894901'),
    ('chapters/ch4_experiments.tex', r'693/13', '694/13'),
    ('chapters/ch4_experiments.tex', r' & 332,656 &', ' & 332,657 &'),
    ('chapters/ch3_adaptivity_lifting.tex', r'\\begin\{algorithm\}[\s\S]+?\\end\{algorithm\}', ''),
    ('chapters/ch2_bridge_formal.tex', r'\\leanname\{prefix_split\}', r'\\leanname{bad_name}'),
    ('chapters/ch2_bridge_formal.tex', r'\\hyperlink\{case-17-T2-xu-burer-soc\}', r'\\hyperlink{missing}'),
    ('chapters/ch3_adaptivity_lifting.tex', r'200,200,200', '200,199,200'),
    ('chapters/ch4_experiments.tex', '3642 & 7400', '3642 & 7800'),
    ('chapters/ch4_experiments.tex', '2,913110', '2,912640'),
    ('chapters/ch4_experiments.tex', '1227486900 & 641592000', '1227486900 & 641592001'),
    ('chapters/appendix_lean.tex', 'ThesisProofs.Ring', 'ThesisProofs.Memory'),
    ('chapters/appendix_lean.tex', 'Lean~4.35.0-rc2', 'Lean~4.34.0'),
    ('chapters/appendix_lean.tex', '4297b5d9e38fb2b991fead62b79a457f52e23438', '0' * 40),
    ('build_thesis.py', 'c58a1864b5d5f16ec912fd4ae1fdb03c5ef2b632bf46f0397473d3cf4045d8ac', '0' * 64),
    ('chapters/appendix_lean.tex', 'c58b47adb340faa641e363aef2a460dc534bf172', 'unknown'),
    ('chapters/ch2_bridge_formal.tex', r'\\forall a\\in U\^r\\quad', r'\\exists a\\in U^r\\quad'),
    ('chapters/ch2_bridge_formal.tex', r'Y_b g_j=0', 'Y_b g_j=1'),
    ('chapters/ch4_experiments.tex', r'gM/D', 'gM/(D+1)'),
    ('statement_map.tsv', r'ThesisAudit\.fixed_state_iff_lp', 'ThesisAudit.fixed_state_iff_aro'),
    ('lean_registry.tsv', r'propext', 'sorryAx'),
    ('lean_registry.tsv', r'hd : 2 ≤ d', 'hd : 3 ≤ d'),
    ('lean_manifest.sha256', r'  thesis/lean_registry\.tsv', '  thesis/other.tsv'),
    ('lean_registry.tsv', r'ThesisProofs\.Generation\.finite_convergence', 'ThesisProofs.Ring.exact_ring'),
    ('ThesisAudit.lean', r'#print axioms ThesisAudit\.paired_rows', ''),
    ('ThesisProofs/Ring.lean', r'theorem exact_ring', 'theorem forged'),
    ('ThesisProofs/Generation.lean', r'by_contra h', 'sorry'),
    ('ThesisProofs/Supply.lean', r'G : ℕ', 'budget : ℕ'),
    ('ThesisProofs/Budget.lean', r'ω j ≤ τ', 'ω j < τ'),
    ('references.bib', r'\Z', '\n% Run-02'),
    ('references.bib', r'year = \{2002\}', r'year = 2002}'),
    ('references.bib', r'pages = \{33--59\}, ', ''),
    ('references.bib', r'10\.1287/opre\.1080\.0605', '10.1287/mnsc.2023.00053'),
])
def test_gate_rejects_drift(manuscript_copy, file, pattern, substitute):
    p = manuscript_copy / file
    changed, n = re.subn(pattern, substitute, p.read_text(), count=1)
    assert n == 1
    p.write_text(changed)
    result = verify(manuscript_copy)
    assert result.returncode == 1 and result.stderr.startswith('ERROR: ') and result.stderr.isascii(), result

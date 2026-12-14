"""Offline contract for the public paper and the single-card operator entry point."""
import hashlib
import json
import os
import re
import shutil
import site
import subprocess
import sys
import time
from functools import partial
from pathlib import Path
from types import SimpleNamespace

import pytest

from engine.anti_toy_gate import evaluate_anti_toy
from verification.gates.verify_public_hygiene import scan_tree

ROOT = Path(__file__).resolve().parents[2]
PAPER = ROOT / 'papers/paper_s1_envelope_and_support'
LEAN = ROOT / 'verification/lean/AroProofs'
RUNNER = ROOT / 'scripts/run_autonomous_discovery.py'


def test_parity_and_generality():
    tex = (PAPER / 'main.tex').read_text()
    blocks = re.findall(r'\\begin\{theorem\}(.*?)\\end\{theorem\}', tex, re.S)
    labels = [re.search(r'\\label\{([^}]+)\}', b)[1] for b in blocks]
    pairs = re.findall(r'^\\parity\{([^}]+)\}\{(AroProofs\.[\w.]+)\}', tex, re.M)
    assert sorted(labels) == sorted(k for k, _ in pairs) and pairs
    names = [v for _, v in pairs]
    assert len(names) == len(set(names)) == len(set(labels))
    assert {n.split('.')[-1] for n in names} >= {
        'adr_exact_of_generator_alignment', 'corner_markov_selection', 'strict_dimension_gap',
        'feature_dimension_bound', 'lifted_policy_causal', 'worst_case_monotone'}
    inventory = (LEAN / 'Inventory.lean').read_text().splitlines()
    for b, label in zip(blocks, labels, strict=True):
        name = dict(pairs)[label]
        _, mod, decl = name.split('.')
        assert inventory.count('#print axioms ' + name) == 1
        assert re.search(r'^theorem ' + decl + r'\b', (LEAN / (mod+'.lean')).read_text(), re.M)
        quantifier = re.search(r'\b(?:For (?:every|any)|Suppose|Let)\b[^\n]+', b)
        assert quantifier, label
        verdict = evaluate_anti_toy(dict(kind='positive_theorem', statement=b,
            taxonomy='policy_class_exactness', parameter_quantification=quantifier[0]))
        assert verdict.passed, verdict.reasons
    assert sorted(re.findall(r'AroProofs\.[\w.]+', tex)) == sorted(names)


def test_public_surface():
    tex = '\n'.join(p.read_text() for p in PAPER.rglob('*.tex'))
    assert not re.search(r'[0-9a-f]{64}|unattested[_\\ ]+draft|Run[- ]?02|Graveyard|'
                         r'(?:research|verification|engine|corpus|papers|domains|scripts)/|toy sanity', tex, re.I)
    assert not scan_tree(PAPER, use_git=False)[1]


def test_clean_build_without_tex(tmp_path):
    out = tmp_path / 'paper'
    cmd = [sys.executable, '-B', str(PAPER / 'build_figures_and_tables.py'), '--output-dir', str(out)]
    assert '--output-dir' in (PAPER / 'build_figures_and_tables.py').read_text(), 'no isolated build'
    for _ in range(2):
        subprocess.run(cmd, env={**os.environ, 'PATH': ''}, check=True, cwd=tmp_path)
        for subdir in ('tables', 'figures'):
            expected = sorted(p.relative_to(PAPER) for p in (PAPER / subdir).glob('*'))
            assert expected and sorted(p.relative_to(out) for p in (out / subdir).glob('*')) == expected
            for p in expected:
                assert (out / p).read_bytes() == (PAPER / p).read_bytes()
    table = '\n'.join(p.read_text() for p in (out/'tables').glob('*.tex'))
    assert all(str(x) in table for x in (290, 650, 1250, 2450))


def test_journal_depth():
    tex = (PAPER / 'main.tex').read_text().split(r'\begin{document}', 1)[1]
    tex = re.sub(r'(?<!\\)%[^\n]*', '', tex)
    prose = re.sub(r'\$[^$]*\$|\\\[.*?\\\]|\\(?:cite|label|ref|input|parity)(?:\[[^]]*\])?\{[^}]*\}|\\[A-Za-z]+', ' ', tex, flags=re.S)
    assert len(re.findall(r"\b[A-Za-z]+(?:[-'][A-Za-z]+)*\b", prose)) >= 7000
    cited = {k.strip() for group in re.findall(r'\\cite(?:\[[^]]*\])?\{([^}]+)\}', tex) for k in group.split(',')}
    entries = (PAPER / 'references.bib').read_text()
    # Match identities, not just plausible-looking keys. Fields can contain nested braces.
    def identities(bib):
        out = {}
        for part in re.split(r'(?m)^@', bib)[1:]:
            key = part.split('{', 1)[1].split(',', 1)[0]
            fields = {}
            for field in ('author', 'title', 'year', 'volume', 'doi', 'language'):
                match = re.search(r'\b' + field + r'\s*=\s*\{(.*?)\}(?=\s*[,\n])', part, re.S)
                if match:
                    fields[field] = match[1]
            out[key] = fields
        return out
    local, canonical = identities(entries), identities((ROOT / 'thesis/references.bib').read_text())
    assert len(cited) >= 35 and cited <= local.keys() & canonical.keys()
    # Russian-language works use Cyrillic GOST metadata in thesis/references.bib and
    # ASCII English transliteration/translation for T1 pdfLaTeX in this paper.
    # Pin exact bilingual (author, title, year, volume, doi) identities so mutations fail closed.
    pinned_bilingual = {
        'a1': {
            'local': (
                'Balashevich, N. V. and Gabasov, R. and Kirillova, F. M.',
                'The construction of optimal feedback from mathematical models with uncertainty',
                '2004',
                '44',
                None,
            ),
            'canonical': (
                'Балашевич, Н. В. and Габасов, Р. and Кириллова, Ф. М.',
                'Построение оптимальных обратных связей по математическим моделям с неопределенностью',
                '2004',
                '44',
                None,
            ),
        },
        'a4': {
            'local': (
                'Dmitruk, N. M.',
                'Multiply closed control strategy in a linear terminal problem of optimal guaranteed control',
                '2022',
                '28',
                '10.21538/0134-4889-2022-28-3-66-82',
            ),
            'canonical': (
                'Дмитрук, Н. М.',
                'Многократно замыкаемая стратегия управления в линейной терминальной задаче оптимального гарантированного управления',
                '2022',
                '28',
                '10.21538/0134-4889-2022-28-3-66-82',
            ),
        },
        'd23': {
            'local': (
                'Dmitruk, N. M.',
                'Closed-loop state feedback in linear problems of terminal control',
                '2023',
                '224',
                '10.36535/0233-6723-2023-224-43-53',
            ),
            'canonical': (
                'Дмитрук, Н. М.',
                'Оптимальные замыкаемые обратные связи в линейных задачах терминального управления',
                '2023',
                '224',
                None,
            ),
        },
    }
    russian_localized = {k for k in cited if canonical[k].get('language') == 'russian'}
    assert russian_localized == set(pinned_bilingual)
    for k in cited:
        if k in russian_localized:
            exp = pinned_bilingual[k]
            assert (local[k]['author'], local[k]['title'], local[k]['year'], local[k]['volume'], local[k].get('doi')) == exp['local']
            assert (canonical[k]['author'], canonical[k]['title'], canonical[k]['year'], canonical[k]['volume'], canonical[k].get('doi')) == exp['canonical']
        else:
            assert (local[k]['author'], local[k]['title'], local[k]['year']) == (
                canonical[k]['author'], canonical[k]['title'], canonical[k]['year'])
    proofs = re.findall(r'\\begin\{proof\}(.*?)\\end\{proof\}', tex, re.S)
    assert sum(len(p.split()) >= 40 for p in proofs) >= 8
    assert tex.count(r'\begin{algorithm}') == tex.count(r'\begin{algorithmic}') >= 2
    figures = re.findall(r'\\begin\{figure\}.*?\\end\{figure\}', tex, re.S)
    plots = {p for fig in figures for p in re.findall(r'\\input\{(figures/[\w-]+\.tex)\}', fig)}
    assert sum(bool(re.search(r'\\input\{figures/', fig)) for fig in figures) >= 5
    assert len(plots) >= 5
    for p in plots:
        src = (PAPER / p).read_text()
        assert r'\begin{tikzpicture}' in src and r'\addplot' in src and r'\includegraphics' not in src
    assert r'\includegraphics' not in tex


def compile_journal_pdf(tmp_path):
    # Compile the public sources from scratch; neither a stale PDF nor an aux file counts.
    for rel in ('main.tex', 'references.bib'):
        shutil.copy(PAPER / rel, tmp_path)
    for sub in ('figures', 'tables'):
        shutil.copytree(PAPER / sub, tmp_path / sub)
    latex = ['pdflatex', '-no-shell-escape', '-halt-on-error', '-interaction=nonstopmode', 'main.tex']
    for cmd in (latex, ['bibtex', 'main'], latex, latex):
        result = subprocess.run(cmd, cwd=tmp_path, capture_output=True, text=True)
        assert result.returncode == 0, result.stdout[-3000:]
    log = (tmp_path / 'main.log').read_text()
    assert not re.search(r'undefined|multiply defined|Rerun to get|Overfull', log, re.I)
    assert 'Warning--' not in (tmp_path / 'main.blg').read_text()
    return tmp_path / 'main.pdf'


def test_journal_pdf(tmp_path):
    # The distributed artifact and its source inputs are required even on a TeX-free host.
    distributed = PAPER / 'main.pdf'
    data = distributed.read_bytes()
    assert data.startswith(b'%PDF-') and data.rstrip().endswith(b'%%EOF')
    inputs = re.findall(r'\\input\{([^}]+)\}', (PAPER / 'main.tex').read_text())
    assert inputs and all((PAPER / rel).is_file() for rel in inputs)
    has_tex = shutil.which('pdflatex') is not None
    pdf = compile_journal_pdf(tmp_path) if has_tex else distributed
    if has_tex or shutil.which('pdffonts'):
        assert 'Type 3' not in subprocess.check_output(['pdffonts', pdf], text=True)
    if has_tex or shutil.which('pdfinfo'):
        info = subprocess.check_output(['pdfinfo', pdf], text=True)
        assert 18 <= int(re.search(r'^Pages:\s+(\d+)', info, re.M)[1]) <= 22


def test_operator_resume(tmp_path):
    assert RUNNER.is_file(), 'no single-card discovery CLI'
    env = {**os.environ, 'HOME': str(tmp_path), 'PYTHONUSERBASE': site.getuserbase()}
    def run(*args, ok=True):
        result = subprocess.run([sys.executable, '-B', str(RUNNER), *args], env=env,
                                capture_output=True, text=True, cwd=tmp_path)
        assert (result.returncode == 0) == ok, result.stderr
        return result
    run('--dry-run')
    assert not list(tmp_path.rglob('checkpoint.json'))
    args = ('--offline-smoke', '--run-id', 'resume-test')
    run(*args)
    files = list(tmp_path.rglob('checkpoint.json'))
    assert len(files) == 1
    state = files[0].read_bytes()
    checkpoint = json.loads(state)['state']
    assert checkpoint['stage'] == 'refuted'
    assert checkpoint['ledger']['tokens'] == checkpoint['ledger']['compactions'] == 0
    assert json.loads((files[0].parent/'ring-replay.json').read_text()) == {'verified_cases': 108}
    run(*args, ok=False)
    run(*args, '--resume')
    assert files[0].read_bytes() == state
    run(*args, '--resume', '--max-compactions', '7', ok=False)
    run(*args, '--resume', '--max-compactions', '4', ok=False)
    run('--live', ok=False)
    run('--dry-run', '--max-tokens', '1', ok=False)
    assert files[0].read_bytes() == state
    # The resident worker takes dispatches only from its controller pipe. A
    # duplicate resume must not mint a new lease, contact a seat or debit again.
    cmd = [sys.executable, '-B', str(RUNNER), '--offline-smoke', '--serve']
    frame = dict(run_id='resume-test', sha=checkpoint['sha'], resume=True)
    result = subprocess.run(cmd, input=(json.dumps(frame)+'\n') * 2, env=env,
                            capture_output=True, text=True, cwd=tmp_path)
    assert result.returncode == 0, result.stderr
    assert [json.loads(line)['exit_code'] for line in result.stdout.splitlines()] == [0, 0]
    assert files[0].read_bytes() == state
    result = subprocess.run(cmd, input=json.dumps({**frame, 'cwd': '/unrelated'})+'\n',
                            env=env, capture_output=True, text=True)
    assert result.returncode != 0 and files[0].read_bytes() == state
    files[0].write_text('{}')
    run(*args, '--resume', ok=False)


@pytest.fixture
def live_lease(tmp_path, monkeypatch):
    from engine import workflow_graph as graph
    from scripts import run_autonomous_discovery as runner

    # Exercise the actual live literature handler, Attempt, graph and store. Only
    # the provider/seat check and the five-second wait are replaced offline.
    repo = tmp_path / 'repo'
    for rel in ('domains/ogu_aro/graveyard_witnesses/registry.json', 'research/atlas/atlas.json',
                'engine/memory/v4_frontier.json'):
        path = repo / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes((ROOT / rel).read_bytes())
    for cmd in (['init', '-q'], ['add', '.'], ['-c', 'user.name=Test', '-c', 'user.email=test@invalid',
                                               'commit', '-qm', 'test lease']):
        subprocess.run(['git', *cmd], cwd=repo, check=True)
    sha = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=repo, text=True).strip()
    monkeypatch.setattr(graph, 'STATE', tmp_path / 'state')
    monkeypatch.setattr(runner, 'ROOT', repo)
    monkeypatch.setattr(runner, 'build_autonomous_discovery', partial(graph.build_autonomous_discovery, repo_root=repo))
    monkeypatch.setattr(runner, 'verify_seats', lambda *_: None)
    args = SimpleNamespace(live=True, offline_smoke=False, dry_run=False, sync=False, resume=False,
                           run_id='transport', claim_key='regional response', model_canon='offline', sha=sha,
                           max_calls=32, max_compactions=6, max_tokens=32000)
    store = graph.DurableRunStore(args.run_id)
    return args, store


@pytest.mark.parametrize('binary', ['pi', 'agy'])
def test_hanging_provider_process_is_resumable(live_lease, tmp_path, monkeypatch, binary):
    from engine import workflow_graph as graph
    from scripts import run_autonomous_discovery as runner

    args, store = live_lease
    stage = graph.Stage.FALSIFY if binary == 'pi' else graph.Stage.LITERATURE
    build = runner.build_autonomous_discovery
    def short_attempt(*args, **kwargs):
        kwargs['stage_overrides'] = {stage: graph.StageSpec(stage, 2, calls=1, tokens=2500,
                                      compactions=int(binary == 'pi'), replay_safe=True)}
        return build(*args, **kwargs)
    monkeypatch.setattr(runner, 'build_autonomous_discovery', short_attempt)
    marker = tmp_path / 'resumed'
    # L1 scratch can be mounted noexec. Substitute only the seat command;
    # the adapter, process deadline, timeout receipt and retry remain real.
    def seat_command(name):
        body = ('test ! -f "$1" || exit 13\necho waiting\nexec sleep 30' if name == binary
                else 'echo NOVELTY_VERDICT: NOVEL')
        return ['/bin/sh', '-c', body, name, str(marker)]

    monkeypatch.setattr(runner.PiAstraAdapter, 'build_argv', lambda *_: seat_command('pi'))
    monkeypatch.setattr(runner.SubscriptionNeon, 'build_agy_argv', lambda *_: seat_command('agy'))
    held = []
    def backoff(seconds):
        state = store.load()
        assert seconds == 5 and not held
        assert state['stage'] == stage and not state['inflight']
        assert state['history'][-1]['reason'] == 'hold: provider transport timeout'
        receipt = state['commands'][-1]
        assert receipt['status'] == 'timeout' and receipt['round'] == 1
        assert receipt['stdout_sha256'] == hashlib.sha256(b'waiting\n').hexdigest()
        held.append(state)
        marker.touch()
    monkeypatch.setattr(runner, 'time', SimpleNamespace(time=time.time, sleep=backoff))
    assert runner.worker(args) == 2
    final = store.load()
    assert len(held) == 1, final['history'][-1]['reason']
    assert final['started'] == held[0]['started'] and final['sha'] == held[0]['sha'] == args.sha
    assert final['stage'] == stage and not final['inflight']
    assert final['ledger']['calls'] == held[0]['ledger']['calls'] + 1
    assert final['ledger']['tokens'] == held[0]['ledger']['tokens'] + 2500
    assert final['commands'][-1]['round'] == 2 and 'exit=13' in final['history'][-1]['reason']


@pytest.mark.parametrize('fault,attempts,backoffs,final_stage,reason', [
    ('output_cap', 2, 1, 'budget_stopped', 'output byte ceiling'),
    ('repeated', 4, 4, 'budget_stopped', 'rounds per stage'),
    ('local_timeout', 0, 0, 'budget_stopped', 'command timeout'),
    ('no_backoff_time', 1, 0, 'literature_pin', 'hold: provider transport timeout'),
])
def test_live_provider_timeout_retries_same_prepaid_stage(
        live_lease, monkeypatch, fault, attempts, backoffs, final_stage, reason):
    from engine import workflow_graph as graph
    from engine.live_adapters import AdapterTimeoutError, AdapterOutputLimitError
    from scripts import run_autonomous_discovery as runner

    args, store = live_lease
    sha = args.sha
    calls, waits = [], []

    def transport(self, request, **kwargs):
        calls.append(request.role)
        if fault == 'repeated' or len(calls) == 1:
            raise AdapterTimeoutError('transport deadline', timeout_sec=request.timeout_sec)
        raise AdapterOutputLimitError('output cap')

    def backoff(seconds):
        held = store.load()
        assert held['stage'] == graph.Stage.LITERATURE and not held['inflight']
        assert held['sha'] == sha and held['commands'][-1]['status'] == 'timeout'
        waits.append((seconds, held['started']))

    if fault == 'local_timeout':
        def local_timeout(argv, **kwargs):
            raise subprocess.TimeoutExpired(argv, kwargs['timeout_sec'])
        monkeypatch.setattr(graph, 'run_bounded_command', local_timeout)
    def now():
        return (store.load()['started'] + graph.BudgetSpec().max_total_wall_sec - 4
                if fault == 'no_backoff_time' else time.time())
    monkeypatch.setattr(runner.SubscriptionNeon, 'invoke', transport)
    monkeypatch.setattr(runner, 'time', SimpleNamespace(time=now, sleep=backoff))
    assert runner.worker(args) == 2
    state = store.load()
    expected_rounds = {'intake': 1}
    if attempts:
        expected_rounds['literature_pin'] = attempts
    assert calls == ['literature_novelty_check'] * attempts
    assert waits == [(5, state['started'])] * backoffs
    assert state['ledger']['rounds'] == expected_rounds
    assert state['ledger']['calls'] == 1 + attempts
    assert state['ledger']['tokens'] == 2500 * attempts
    assert state['ledger']['compactions'] == 0
    assert state['ledger']['cloud_cu'] == 0
    assert state['sha'] == sha
    assert not state['inflight']
    assert state['stage'] == final_stage
    assert state['history'][-1]['reason'] == reason

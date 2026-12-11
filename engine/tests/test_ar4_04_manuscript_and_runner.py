"""Offline contract for the public paper and the single-card operator entry point."""
import json
import os
import re
import site
import subprocess
import sys
from pathlib import Path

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

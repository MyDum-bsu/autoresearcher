"""The control plane: fail before spending, charge before launch, fail closed on restart."""
from __future__ import annotations

import dataclasses
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import pytest

from engine.graveyard_memory import GraveyardMemory
from engine.workflow_graph import (
    NEXT, REPO, STATE, AuditReceipt, BudgetExceeded, BudgetSpec, Decision, DurableRunStore,
    Outcome, ResearchGraph, Stage, StageSpec, run_bounded_command,
)

SHA = 'ab' * 20


@pytest.fixture
def store():
    root = STATE / 'tmp'
    root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=root) as work:
        yield DurableRunStore('test-run', Path(work))


def plan(**first):
    return [StageSpec(s, **({'timeout_sec': 2} | (first if s == Stage.INTAKE else {}))) for s in NEXT]


def graph(steps=None, overrides=None, budget=None, **kwargs):
    handlers = dict.fromkeys(NEXT, lambda _: Outcome(Decision.ADVANCE, 'unit fixture, no scientific status'))
    handlers[Stage.AUDIT] = lambda _: Outcome(Decision.ADVANCE, 'test references only',
        AuditReceipt(SHA, SHA, 'a' * 64, 'b' * 64, 'author-fixture', 'reviewer-fixture'))
    kwargs.setdefault('claim_key', 'test-hypothesis')
    kwargs.setdefault('lookup', lambda _: None)
    return ResearchGraph(steps or plan(), handlers | (overrides or {}), budget or BudgetSpec(),
                         recipe='test-only', priors=lambda: '<refuted_priors>D1</refuted_priors>', **kwargs)


@pytest.mark.parametrize('options', [dict(max_compactions=7), dict(max_rounds_per_stage=5),
                         dict(max_step_timeout_sec=0), dict(max_tokens=True),
                         dict(max_cloud_cu=float('nan')), dict(max_total_wall_sec=46800)])
def test_invalid_budget(options):
    with pytest.raises(ValueError):
        BudgetSpec(**options)


@pytest.mark.parametrize(('budget', 'stage'), [({'max_tokens': 5}, {'tokens': 3, 'estimated_rounds': 2}),
                         ({}, {'calls': 33}), ({}, {'cloud_cu': 0.1}), ({}, {'compactions': 7}),
                         ({}, {'timeout_sec': 121}), ({'max_total_wall_sec': 13}, {}),
                         ({}, {'estimated_rounds': 5})])
def test_preflight_rejects_whole_plan_before_checkout_or_execution(store, budget, stage):
    with pytest.raises(BudgetExceeded):
        graph(plan(**stage), budget=BudgetSpec(**budget))
    assert not store.directory.exists()


@pytest.mark.parametrize('receipt', [None, AuditReceipt(SHA, 'ba'*20, 'a'*64, 'b'*64, 'A', 'B'),
                                   AuditReceipt(SHA, SHA, 'a'*64, 'b'*64, 'A', 'a')])
def test_unsigned_advance_wrong_sha_or_self_review_holds(store, receipt):
    overrides = {Stage.AUDIT: lambda _: Outcome(Decision.ADVANCE, 'not sufficient', receipt)}
    result = graph(overrides=overrides).execute(store, SHA)
    assert result['stage'] == Stage.AUDIT and 'independent audit' in result['history'][-1]['reason']
    assert Stage.GUIDE not in result['ledger']['rounds']


def test_cannot_skip_audit_or_reorder_stages():
    with pytest.raises(ValueError, match='ordered'):
        graph(plan()[1:])


@pytest.mark.parametrize(('resources', 'budget', 'allowed', 'reason'), [
    ({'compactions': 2}, {}, 3, 'compactions'), ({}, {}, 4, 'rounds per stage'),
    ({'tokens': 2}, {'max_tokens': 3}, 1, 'tokens'),
    ({'cloud_cu': 0.25}, {'max_cloud_cu': 0.5}, 2, 'cloud_cu')])
def test_retry_uses_runtime_hard_limits(store, resources, budget, allowed, reason):
    attempts = []

    def retry(ctx):
        attempts.append(ctx)
        return Outcome(Decision.RETRY, 'no result yet')

    state = graph(plan(**resources), {Stage.INTAKE: retry}, BudgetSpec(**budget)).execute(store, SHA)
    assert len(attempts) == allowed
    assert state['stage'] == Stage.STOP and state['history'][-1]['reason'] == reason
    assert state['ledger']['rounds'] == {Stage.INTAKE: allowed}
    assert state['ledger']['compactions'] <= 6


def test_timed_out_group_no_child_side_effect(store):
    marker = store.directory / 'escaped'
    code = ('import os, sys, time; print("started", flush=True); pid = os.fork(); '
            'time.sleep(.4 if not pid else 30); open(sys.argv[1], "w").close()')
    start = time.monotonic()
    with pytest.raises(subprocess.TimeoutExpired) as err:
        run_bounded_command([sys.executable, '-c', code, str(marker)], cwd=REPO,
                            timeout_sec=0.2, scratch=store.directory)
    assert time.monotonic() - start < 1 and err.value.stdout == b'started\n'
    time.sleep(.35)
    assert not marker.exists()


def test_guard_checks_unsafe_paths_before_writing():
    with pytest.raises(ValueError):
        DurableRunStore('../outside')
    with pytest.raises(ValueError):
        DurableRunStore('no-write', Path('/tmp/forbidden'))
    with pytest.raises(ValueError):
        run_bounded_command(['true'], cwd=REPO, timeout_sec=float('inf'))


def test_stage_timer_applies_even_without_an_external_command(store):
    def slow(_):
        time.sleep(3)
        pytest.fail('stage ran past wall timer')

    start = time.monotonic()
    state = graph(plan(timeout_sec=0.1), {Stage.INTAKE: slow}).execute(store, SHA)
    assert time.monotonic() - start < 1
    assert state['stage'] == Stage.STOP


def test_unreserved_compaction_blocked_before_external_operation(store):
    def exceed(ctx):
        ctx.run(['true'], cwd=REPO, compactions=1)
        ctx.run(['false'], cwd=REPO, compactions=1)

    s = graph(plan(calls=2, compactions=1), {Stage.INTAKE: exceed}).execute(store, SHA)
    assert s['stage'] == Stage.STOP and 'unreserved compactions' in s['history'][-1]['reason']
    assert s['ledger']['compactions'] == 1 and len(s['commands']) == 1


def test_external_command_receipts_and_cap(store):
    def spend(ctx):
        result = ctx.run([sys.executable, '-c', 'import tempfile; print(tempfile.gettempdir())'], cwd=REPO)
        assert result.stdout.strip() == str(store.directory / 'scratch')
        ctx.run(['true'], cwd=REPO)
        pytest.fail('extra call executed')

    state = graph(plan(calls=1), {Stage.INTAKE: spend}).execute(store, SHA)
    assert state['stage'] == Stage.STOP and state['ledger']['calls'] == 1
    event, = state['commands']
    output = str(store.directory / 'scratch') + '\n'
    assert event['stdout_sha256'] == hashlib.sha256(output.encode()).hexdigest()
    assert event['status'] == 'finished' and event['exit_code'] == 0


def test_command_timeout_persists_receipt(store):
    def stall(ctx):
        ctx.run([sys.executable, '-c', 'import time; print(42, flush=True); time.sleep(30)'], cwd=REPO)

    result = graph(plan(calls=1, timeout_sec=.25), {Stage.INTAKE: stall}).execute(store, SHA)
    assert result['stage'] == Stage.STOP
    assert store.load()['commands'][0]['stdout_sha256'] == hashlib.sha256(b'42\n').hexdigest()


def test_nonzero_exit_never_refutes_a_theorem(store):
    result = graph(plan(calls=1), {Stage.INTAKE: lambda ctx: ctx.run(['false'], cwd=REPO)}).execute(store, SHA)
    assert result['stage'] == Stage.INTAKE and result['history'][-1]['reason'].startswith('hold:')
    assert result['commands'][0]['exit_code'] == 1


@pytest.mark.parametrize('safe', [True, False])
def test_crash_resume_without_refund_or_repeat_of_completed_stages(store, safe):
    def crash(_):
        raise KeyboardInterrupt('simulate process loss before committing a stage result')

    steps = plan()
    steps[1] = dataclasses.replace(steps[1], tokens=10, replay_safe=safe)
    with pytest.raises(KeyboardInterrupt):
        graph(steps, {Stage.LITERATURE: crash}).execute(store, SHA)
    pending = store.load()
    assert pending['inflight'] and pending['ledger']['tokens'] == 10
    assert pending['stage'] == Stage.LITERATURE
    with pytest.raises(ValueError, match='mismatch'):
        graph(steps).execute(store, 'ba' * 20, resume=True)
    with pytest.raises(ValueError, match='mismatch'):
        graph(steps, budget=BudgetSpec(max_calls=8)).execute(store, SHA, resume=True)
    result = graph(steps).execute(store, SHA, resume=True)
    assert result['ledger']['rounds'][Stage.INTAKE] == 1
    assert result['ledger']['tokens'] == (20 if safe else 10)
    assert result['stage'] == (Stage.READY if safe else Stage.DESCOPED)
    assert store.load() == result
    assert graph(steps).execute(store, SHA, resume=True) == result


def test_atomic_failure_keeps_old_snapshot_and_detects_corruption(store, monkeypatch):
    with store.lock():
        store.save({'v': 1})
        with pytest.raises(BlockingIOError), store.lock():
            pass
        with monkeypatch.context() as patch:
            def crash(*_):
                raise OSError('interrupted replace')
            patch.setattr(os, 'replace', crash)
            with pytest.raises(OSError):
                store.save({'v': 2})
        assert store.load() == {'v': 1}
        bad = json.loads(store.path.read_bytes())
        bad['state']['v'] = 3
        store.path.write_text(json.dumps(bad))
        with pytest.raises(ValueError, match='checksum'):
            store.load()


def test_restart_does_not_reset_total_wall_time(store):
    g = graph(overrides={Stage.INTAKE: lambda _: Outcome(Decision.HOLD, 'waiting')})
    g.execute(store, SHA)
    with store.lock():
        state = store.load()
        state['started'] -= 1300
        store.save(state)
    assert g.execute(store, SHA, resume=True)['stage'] == Stage.STOP


def test_real_priors_injected_and_known_false_parent_never_sent_to_proof(store):
    memory = GraveyardMemory(REPO)
    handlers = dict.fromkeys(NEXT, lambda _: Outcome(Decision.ADVANCE, 'fixture'))
    seen = []

    def refine(ctx):
        seen.append(ctx.priors)
        return Outcome(Decision.HOLD, 'inspect priors')

    handlers[Stage.REFINE] = refine
    assert all(memory.lookup(key)['status'] == 'refuted' for key in ('c83f2a6/156', 'O1', 'O8'))
    assert memory.match_prior('  ' + memory.lookup('O8')['claim'].upper()) == memory.lookup('O8')
    opts = dict(recipe='memory-test', priors=memory.refuted_priors, lookup=memory.match_prior)
    state = ResearchGraph(plan(), handlers, BudgetSpec(), claim_key='c83f2a6', **opts).execute(store, SHA)
    assert state['stage'] == Stage.REFUTED and not seen and Stage.PROOF not in state['ledger']['rounds']
    other = DurableRunStore('new-child', store.directory.parent)
    state = ResearchGraph(plan(), handlers, BudgetSpec(), claim_key='new-child', **opts).execute(other, SHA)
    assert seen == [memory.refuted_priors()] and state['stage'] == Stage.REFINE

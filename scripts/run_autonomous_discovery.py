#!/usr/bin/env python3
"""Single-card discovery worker for a continuously available Board dispatcher."""
import argparse
import dataclasses
import hashlib
import json
import re
import signal
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from engine.graveyard_memory import GraveyardMemory
from engine.live_adapters import (AdapterTimeoutError, LiveAdapterBundle, NeonAdapter, PiAstraAdapter,
                                  redact_secrets, run_isolated_subprocess)
from engine.workflow_graph import (NEXT, BudgetExceeded, BudgetSpec, ConjectureCandidate, Decision,
                                   DurableRunStore, Outcome, Stage, StageSpec, build_autonomous_discovery,
                                   run_bounded_command)
from research.atlas.sync_frontier import sync_frontier


class SubscriptionNeon(NeonAdapter):
    """agy lists the effort-qualified subscription seat, not the API model ID."""

    @property
    def seat(self):
        return self.model + '-' + self.reasoning_level

    def build_agy_argv(self, request):
        argv = super().build_agy_argv(request)
        argv[argv.index('--model') + 1] = self.seat
        return [argv[0], '--sandbox', '--mode', 'plan', *argv[1:]]


def run_provider_command(argv, *, timeout_sec, **kwargs):
    """Leave time inside the graph's POSIX wall guard to reap and checkpoint."""
    wall_left, _ = signal.getitimer(signal.ITIMER_REAL)
    if wall_left <= 0:
        raise BudgetExceeded('provider command requires an active stage wall guard')
    # Sample at launch, after reservation, prompt preparation and any earlier
    # calls. The alarm already reflects the shorter of stage and lease time.
    remaining = min(timeout_sec, wall_left)
    reserve = min(5.0, remaining / 2)
    return run_isolated_subprocess(argv, timeout_sec=remaining - reserve, **kwargs)


def verify_seats(bundle, canon):
    text = canon.read_text()
    if any(model not in text for model in (bundle.astra.model, bundle.neon.model)):
        raise ValueError('Requested seats missing from the operator model canon')
    for argv, pattern in [(['pi', '--list-models', bundle.astra.model],
                           r'^openai\s+' + re.escape(bundle.astra.model) + r'\s'),
                          (['agy', 'models'], '^' + re.escape(bundle.neon.seat) + r'\s')]:
        result = run_bounded_command(argv, cwd=ROOT, timeout_sec=20)
        if result.returncode or not re.search(pattern, result.stdout, re.M):
            raise ValueError('Subscription seat unavailable; no fallback permitted')


def budget_for(args):
    limits = BudgetSpec()
    for key in ('max_tokens', 'max_calls', 'max_compactions'):
        if not 0 <= getattr(args, key) <= getattr(limits, key):
            raise ValueError('Outside hard ceiling: ' + key)
    return dataclasses.replace(limits, max_tokens=0 if args.offline_smoke else args.max_tokens,
                               max_calls=args.max_calls, max_compactions=args.max_compactions)


TRANSPORT_TIMEOUT = 'provider transport timeout'
SMOKE_PRIOR = 'c83f2a6/156'


def hold_on_transport_timeout(handler):
    def run_stage(ctx):
        try:
            return handler(ctx)
        except BudgetExceeded as exc:
            # Attempt already charged the call and saved its timeout receipt.
            # Local command timeouts have the same message, not the same cause.
            if isinstance(exc.__cause__, AdapterTimeoutError):
                return Outcome(Decision.HOLD, TRANSPORT_TIMEOUT)
            raise
    return run_stage


def smoke_proposal(ctx, *_):
    from papers.paper_s1_envelope_and_support.build_figures_and_tables import frontier
    prior = GraveyardMemory(ROOT).lookup(SMOKE_PRIOR)
    if not prior or prior['status'] != 'refuted':
        raise ValueError('Missing registered negative control')
    ctx.store.write_file('ring-replay.json', json.dumps({'verified_cases': len(frontier())}).encode())
    return ConjectureCandidate(SMOKE_PRIOR, prior['claim'], 'policy_class_exactness', (),
                               dimension_regime='scalar', tested_dimension=1, is_parametric=False,
                               claims_scalability=False, author_family='offline', author_model='replay')


def worker(args):
    budget = budget_for(args)
    if args.live and not (args.run_id and args.sha and args.claim_key and args.model_canon):
        raise ValueError('Live requires --run-id, --sha, --claim-key and --model-canon')
    if args.offline_smoke and args.claim_key:
        raise ValueError('Smoke uses a registered negative control, not an arbitrary conjecture')
    if args.sync and not args.offline_smoke:
        raise ValueError('--sync is for offline replay; live synchronization is automatic')
    store = DurableRunStore(args.run_id or 'frontier-smoke')
    bundle = None if args.offline_smoke else LiveAdapterBundle(
        astra=PiAstraAdapter(reasoning_level='high', command_runner=run_provider_command),
        neon=SubscriptionNeon(reasoning_level='high', command_runner=run_provider_command))
    claim = SMOKE_PRIOR if args.offline_smoke else args.claim_key or 'plan preview'
    # The smoke traverses the real intake, literature screen and prior lookup. No
    # synthesis, cloud calls or proof budget are available to an offline worker.
    graph = build_autonomous_discovery(budget, mode='offline' if args.offline_smoke else 'live',
        claim_key=claim, adapters=bundle, runtime_graveyard_path=store.directory/'graveyard_runtime.json',
        check_git_clean=not args.offline_smoke, conjecture_proposer=smoke_proposal if args.offline_smoke else None,
        stage_overrides={s: StageSpec(s, 10, replay_safe=True) for s in NEXT} if args.offline_smoke else None)
    graph.recipe += ':frontier-worker-v1'
    if args.dry_run:
        print(json.dumps(dict(seats=[bundle.astra.model + ':high', bundle.neon.model + ':high'],
                              budget=dataclasses.asdict(budget), estimate=graph.estimate), sort_keys=True))
        return 0
    if args.offline_smoke and not (ROOT / '.git').exists() and not args.sync:
        # Source archives have no commit metadata. Bind this *offline control*
        # to its input bytes instead; never treat the digest as a live candidate.
        h = hashlib.sha256(b'offline-frontier-smoke-v1\0')
        for rel in ('research/FRONTIER_D200_BENCHMARK.csv', 'research/FRONTIER_D200_CERTIFICATES.json',
                    'engine/memory/v4_frontier.json', 'research/atlas/atlas.json',
                    'domains/ogu_aro/program_b/frontier_benchmark_d200.py', 'engine/workflow_graph.py',
                    'papers/paper_s1_envelope_and_support/build_figures_and_tables.py',
                    'scripts/run_autonomous_discovery.py'):
            h.update(hashlib.sha256((ROOT / rel).read_bytes()).digest())
        sha = h.hexdigest()
    else:
        top = subprocess.check_output(['git', 'rev-parse', '--show-toplevel'], cwd=ROOT, text=True).strip()
        if Path(top).resolve() != ROOT:
            raise ValueError('Runner is not in the assigned repository root')
        sha = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=ROOT, text=True).strip()
    if args.sha is not None and args.sha != sha:
        raise ValueError('Assigned SHA does not match the worktree')
    if args.live:
        if subprocess.check_output(['git', 'status', '--porcelain'], cwd=ROOT):
            raise ValueError('Live worktree must be clean, including on resume')
        verify_seats(bundle, args.model_canon)
        graph.handlers = {stage: hold_on_transport_timeout(handler) for stage, handler in graph.handlers.items()}
    resume = args.resume
    while True:
        state = graph.execute(store, sha, resume=resume)
        reason = state['history'][-1]['reason']
        print(json.dumps({k: state[k] for k in ('sha', 'stage', 'ledger')}, sort_keys=True), flush=True)
        # Only transport timeouts are automatically retried. The same SHA, wall
        # deadline and prepaid ledger survive every retry and process restart.
        if not (args.live and reason == f'hold: {TRANSPORT_TIMEOUT}' and
                time.time() + 5 < state['started'] + budget.max_total_wall_sec):
            break
        time.sleep(5)
        resume = True
    settled = state['stage'] in (Stage.REFUTED, Stage.DESCOPED, Stage.READY)
    if (args.live or args.sync) and (settled or state['stage'] == Stage.AUDIT):
        # Only the committed Inventory feeds these mirrors. A scratch theorem or
        # reviewer response, even at an audit hold, is never an index input.
        with store.lock():
            current = store.load()
            if current['sha'] != sha or current['stage'] != state['stage']:
                raise ValueError('Lease changed before sync')
            if current.get('frontier_sync') != sha or args.sync:
                head = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=ROOT, text=True).strip()
                changed = subprocess.check_output(['git', 'status', '--porcelain', '--', 'verification/lean',
                                                   'research/FRONTIER_D200_BENCHMARK.csv'], cwd=ROOT)
                if head != sha or changed:
                    raise ValueError('Refusing to sync uncommitted theorem inputs')
                print(f'Synchronized {sync_frontier(ROOT)} kernel-checked statements.')
                current['frontier_sync'] = sha
                store.save(current)
    print(f'{reason}\nCheckpoint: {store.path}')
    if args.offline_smoke:
        return 0 if state['stage'] == Stage.REFUTED else 2
    return 0 if settled else 2


def serve(args):
    """Read bounded Board dispatches for this worktree; no listener or local queue."""
    if sys.stdin.isatty() or args.dry_run or args.run_id or args.sha or args.claim_key or args.resume or args.sync:
        raise ValueError('Serve requires a controller pipe; lease options belong in each dispatch')
    budget = budget_for(args)
    base = [sys.executable, '-B', str(Path(__file__).resolve()), '--max-tokens', str(budget.max_tokens),
            '--max-calls', str(budget.max_calls), '--max-compactions', str(budget.max_compactions)]
    fields = {'run_id', 'sha', 'resume'}
    if args.live:
        if not args.model_canon:
            raise ValueError('Live service requires a trusted --model-canon')
        base += ['--live', '--model-canon', str(args.model_canon.resolve(strict=True))]
        fields.add('claim_key')
    else:
        base.append('--offline-smoke')
    while raw := sys.stdin.buffer.readline(4097):
        if len(raw) > 4096 or not raw.endswith(b'\n'):
            raise ValueError('Incomplete or oversized dispatch')
        msg = json.loads(raw)
        if (not isinstance(msg, dict) or set(msg) != fields or type(msg['resume']) is not bool
                or not isinstance(msg['run_id'], str) or not re.fullmatch(r'[a-zA-Z0-9][\w.-]{0,95}', msg['run_id'], re.ASCII)
                or not isinstance(msg['sha'], str) or not re.fullmatch(r'[0-9a-f]{40}|[0-9a-f]{64}', msg['sha'])):
            raise ValueError('Invalid dispatch identity or fields')
        cmd = [*base, '--run-id', msg['run_id'], '--sha', msg['sha']]
        if args.live:
            claim = msg['claim_key']
            if not isinstance(claim, str) or not claim.strip() or not claim.isprintable():
                raise ValueError('Expected one printable claim key')
            cmd.append('--claim-key=' + claim)
        if msg['resume']:
            cmd.append('--resume')
        # Only the controller can supply leases. Fresh process per dispatch;
        # child output goes to the operator log, not into the dispatch stream.
        result = subprocess.run(cmd, cwd=ROOT, stdin=subprocess.DEVNULL, stdout=sys.stderr)
        print(json.dumps(dict(run_id=msg['run_id'], sha=msg['sha'], exit_code=result.returncode)), flush=True)
    return 0


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    modes = ap.add_mutually_exclusive_group(required=True)
    for name in ('dry-run', 'offline-smoke', 'live'):
        modes.add_argument('--' + name, action='store_true')
    ap.add_argument('--run-id', help='durable ID of the assigned card; reuse on resume')
    ap.add_argument('--sha', help='exact assigned Git commit')
    ap.add_argument('--claim-key', help='the scoped research question on the card')
    ap.add_argument('--model-canon', type=Path, help='trusted local model canon (required live)')
    ap.add_argument('--resume', action='store_true')
    ap.add_argument('--serve', action='store_true', help='consume authorized NDJSON dispatches from a pipe until EOF')
    ap.add_argument('--sync', action='store_true', help='also kernel-check and refresh local study indexes')
    for key in ('max_tokens', 'max_calls', 'max_compactions'):
        ap.add_argument('--' + key.replace('_', '-'), type=int, default=getattr(BudgetSpec(), key))
    try:
        args = ap.parse_args()
        return serve(args) if args.serve else worker(args)
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as exc:
        ap.exit(2, 'discovery stopped: ' + redact_secrets(str(exc)) + '\n')


if __name__ == '__main__':
    sys.exit(main())

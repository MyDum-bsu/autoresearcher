#!/usr/bin/env python3
"""Single-card discovery worker for a continuously available Board dispatcher."""
import argparse
import dataclasses
import hashlib
import json
import re
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from engine.graveyard_memory import GraveyardMemory
from engine.live_adapters import LiveAdapterBundle, NeonAdapter, PiAstraAdapter, redact_secrets
from engine.workflow_graph import (NEXT, BudgetSpec, ConjectureCandidate, DurableRunStore, Stage, StageSpec,
                                   build_autonomous_discovery, run_bounded_command)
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


SMOKE_PRIOR = 'c83f2a6/156'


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
        astra=PiAstraAdapter(reasoning_level='high'), neon=SubscriptionNeon(reasoning_level='high'))
    claim = SMOKE_PRIOR if args.offline_smoke else args.claim_key or 'plan preview'
    # The smoke traverses the real intake, literature screen and prior lookup. No
    # synthesis, cloud calls or proof budget are available to an offline worker.
    graph = build_autonomous_discovery(budget, mode='offline' if args.offline_smoke else 'live',
        claim_key=claim, adapters=bundle, runtime_graveyard_path=store.directory/'graveyard_runtime.json',
        check_git_clean=not args.offline_smoke, conjecture_proposer=smoke_proposal if args.offline_smoke else None,
        stage_overrides={s: StageSpec(s, 10, replay_safe=True) for s in NEXT} if args.offline_smoke else None)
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
        sha = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=ROOT, text=True).strip()
    if args.sha is not None and args.sha != sha:
        raise ValueError('Assigned SHA does not match the worktree')
    if args.live:
        if subprocess.check_output(['git', 'status', '--porcelain'], cwd=ROOT):
            raise ValueError('Live worktree must be clean, including on resume')
        verify_seats(bundle, args.model_canon)
    resume = args.resume
    while True:
        state = graph.execute(store, sha, resume=resume)
        reason = state['history'][-1]['reason']
        print(json.dumps({k: state[k] for k in ('sha', 'stage', 'ledger')}, sort_keys=True), flush=True)
        # Only transport timeouts are automatically retried. The same SHA, wall
        # deadline and prepaid ledger survive every retry and process restart.
        if not (args.live and reason.startswith('hold: AdapterTimeoutError:') and
                time.time() + 5 < state['started'] + budget.max_total_wall_sec):
            break
        time.sleep(5)
        resume = True
    settled = state['stage'] in (Stage.REFUTED, Stage.DESCOPED, Stage.READY)
    if (args.live or args.sync) and (settled or state['stage'] == Stage.AUDIT):
        # Only the committed Inventory feeds these mirrors. A scratch theorem or
        # reviewer response, even at an audit hold, is never an index input.
        print(f'Synchronized {sync_frontier(ROOT)} kernel-checked statements.')
    print(f'{reason}\nCheckpoint: {store.path}')
    if args.offline_smoke:
        return 0 if state['stage'] == Stage.REFUTED else 2
    return 0 if settled else 2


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
    ap.add_argument('--sync', action='store_true', help='also kernel-check and refresh local study indexes')
    for key in ('max_tokens', 'max_calls', 'max_compactions'):
        ap.add_argument('--' + key.replace('_', '-'), type=int, default=getattr(BudgetSpec(), key))
    try:
        return worker(ap.parse_args())
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as exc:
        ap.exit(2, 'discovery stopped: ' + redact_secrets(str(exc)) + '\n')


if __name__ == '__main__':
    sys.exit(main())

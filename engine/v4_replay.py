"""Offline OPR-02 recipe. Never contact the Board or manufacture audit receipts."""
from __future__ import annotations

import argparse
import hashlib
import json
import sys
from collections.abc import Callable

from engine.domain_spec import get_plugin
from engine.graveyard_memory import GraveyardMemory
from engine.workflow_graph import (
    NEXT, REPO, Attempt, BudgetSpec, Decision, DurableRunStore, Outcome,
    ResearchGraph, Stage, StageSpec,
)


def _candidate(ctx: Attempt):
    status = ctx.run(['git', 'status', '--porcelain=v2', '--branch', '--untracked-files=normal'], cwd=REPO)
    lines = status.stdout.splitlines()
    if f"# branch.oid {ctx.state['sha']}" not in lines or any(not line.startswith('# ') for line in lines):
        raise ValueError('candidate SHA mismatch or dirty checkout')


def build_replay(budget: BudgetSpec, claim_key: str = 'terminal_buffer_exact', *,
                 audit_handler: Callable[[Attempt], Outcome] | None = None) -> ResearchGraph:
    """Controller integration point: never source the audit handler from the candidate."""
    plugin = get_plugin('ogu_aro', REPO)
    memory = GraveyardMemory(REPO)
    prior = memory.match_prior(claim_key)
    if not prior or (prior['id'] != 'terminal_buffer_exact' and prior['status'] != 'refuted'):
        raise ValueError('this recipe only replays OPR-02 or a registered refuted parent')

    def advance(evidence):
        return Outcome(Decision.ADVANCE, evidence)

    def intake(ctx):
        return advance('OPR-02 local replay: frozen envelope and scalar durable support; '
                       f'candidate {ctx.state["sha"]}; claim {claim_key}')

    def literature(ctx):
        return advance(ctx.run([sys.executable, '-B', 'research/literature/verify_literature.py'],
                               cwd=REPO).stdout.strip())

    def falsify(ctx):
        return advance(json.dumps(plugin.run_falsifiers(ctx.run), sort_keys=True))

    def refine(ctx):
        ctx.store.write_file('refuted-priors.xml', ctx.priors.encode())
        return advance('Replay existing buffered child, not the old dense lower bound; '
                       'refuted-priors.xml sha256=' + hashlib.sha256(ctx.priors.encode()).hexdigest())

    def prove(ctx):
        return advance(json.dumps(plugin.run_formal_verifier(ctx.run), sort_keys=True))

    def audit(ctx):
        # This offline adapter has no credentials and no trusted review controller.
        # The Board deployment must supply its authenticated same-SHA audit handler.
        return Outcome(Decision.HOLD, f"requires independent offline L1 and cross-family review at {ctx.state['sha']}")

    def guide(ctx):
        text = plugin.export_study_brief().encode()
        ctx.store.write_file('study.md', text)
        return advance('study.md sha256=' + hashlib.sha256(text).hexdigest())

    # (maximum seconds, maximum external calls including candidate identity check)
    limits = [(5, 1), (30, 2), (120, 5), (5, 1), (120, 2), (30, 2), (10, 1)]
    plan = [StageSpec(stage, sec, calls=calls, replay_safe=True)
            for stage, (sec, calls) in zip(NEXT, limits, strict=True)]

    def pinned(handler):
        def action(ctx):
            _candidate(ctx)
            return handler(ctx)
        return action

    handlers = dict(zip(NEXT, map(pinned, (intake, literature, falsify, refine, prove, audit_handler or audit, guide)), strict=True))
    return ResearchGraph(plan, handlers, budget, recipe='ogu_aro:opr-02-replay:v1', priors=memory.refuted_priors,
                         claim_key=claim_key, lookup=memory.match_prior)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--run-id', required=True, help='unique local receipt ID for an existing card')
    ap.add_argument('--sha', required=True, help='full clean candidate commit (also required on resume)')
    ap.add_argument('--claim-key', default='terminal_buffer_exact')
    ap.add_argument('--resume', action='store_true')
    ap.add_argument('--preflight', action='store_true', help='print the estimate without running any stages')
    args = ap.parse_args(argv)
    try:
        graph = build_replay(BudgetSpec(), args.claim_key)
        if args.preflight:
            print(json.dumps(graph.estimate, sort_keys=True))
            return 0
        store = DurableRunStore(args.run_id)
        state = graph.execute(store, args.sha, resume=args.resume)
        print(json.dumps({k: state[k] for k in ('stage', 'sha', 'ledger')}, sort_keys=True))
        print(f"{state['history'][-1]['reason']}\nCheckpoint: {store.path}")
        return 0 if state['stage'] in (Stage.READY, Stage.REFUTED) else 2
    except (ValueError, OSError, KeyError) as exc:
        ap.exit(2, f'v4: {exc}\n')


if __name__ == '__main__':
    raise SystemExit(main())

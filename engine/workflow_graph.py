"""Local v4 execution kernel & autonomous discovery engine (D-76).

Supports both:
  - Offline deterministic OPR-02 replay (``--mode replay``, zero LLM tokens).
  - Live autonomous discovery (``--mode live``) driven by OpenAI ``gpt-6.3-astra`` (high)
    and Google ``gemini-4-neon`` (high/xhigh) with Anthropic ``claude-opus-5.5`` (high)
    strictly as the 3rd independent family referee in ``live_3family`` audits.

An attempt is charged *before* it starts. A crash never refunds a call, token,
compaction, or round. Only explicitly replay-safe handlers can be retried after
interruption. Run ``python3 -B -m engine.workflow_graph --help`` for CLI usage.
"""
from __future__ import annotations

import argparse
import contextlib
import dataclasses
import enum
import fcntl
import hashlib
import inspect
import json
import math
import os
import re
import selectors
import shutil
import signal
import subprocess
import sys
import tempfile
import time
from collections.abc import Callable, Mapping, Sequence
from decimal import Decimal
from fractions import Fraction
from pathlib import Path
from typing import Any

from engine.anti_toy_gate import CANONICAL_TAXONOMY, evaluate_anti_toy
from engine.domain_spec import get_plugin
from engine.graveyard_memory import GraveyardMemory
from engine.lean_verifier import (
    SYNTHESIZED_AUDIT_END,
    SYNTHESIZED_AUDIT_START,
    SYNTHESIZED_COMPILE_MARKER,
    SYNTHESIZED_THEOREMS_MARKER,
)
from engine.live_adapters import (
    AdapterOutputLimitError,
    AdapterPolicyError,
    AdapterTimeoutError,
    BannedModelError,
    LiveAdapterBundle,
    LiveAdapterError,
    LiveProviderAdapter,
    NeonAdapter,
    OpusArbiterAdapter,
    PiAstraAdapter,
    ProviderRequest,
    ProviderResponse,
    redact_secrets,
    sanitize_argv_for_log,
    sanitize_checkpoint_data,
)
from engine.memory.graveyard import GraveyardBank
from engine.referee_panel import MODE_LIVE_3FAMILY, REQUIRED_3FAMILY_MODELS, RefereeError, RefereePanel
from verification.oracles.exact_lp import ExactLPError, solve_exact_lp

REPO = Path(__file__).resolve().parents[1]
STATE = Path.home() / '.local/state/autoresearcher'
ALLOWED_LEAN_AXIOMS = frozenset({'propext', 'Classical.choice', 'Quot.sound'})


class Stage(str, enum.Enum):
    INTAKE = 'intake'
    LITERATURE = 'literature_pin'
    FALSIFY = 'falsify_first'
    REFINE = 'conjecture_refine'
    PROOF = 'lean_proof'
    AUDIT = 'cross_family_audit'
    GUIDE = 'study_guide'
    READY = 'ready_for_attestation'
    REFUTED = 'refuted'
    DESCOPED = 'descoped'
    STOP = 'budget_stopped'


PATH = (Stage.INTAKE, Stage.LITERATURE, Stage.FALSIFY, Stage.REFINE, Stage.PROOF,
        Stage.AUDIT, Stage.GUIDE, Stage.READY)
NEXT = dict(zip(PATH, PATH[1:]))


# Mandatory classic and modern literature anchors checked during `literature_pin`.
MANDATORY_LITERATURE_ANCHORS: tuple[dict[str, Any], ...] = (
    {
        'id': 'bental_2006',
        'citation': 'Ben-Tal (2006)',
        'authors': ('Aharon Ben-Tal', 'Stephen Boyd', 'Arkadi Nemirovski'),
        'year': '2006',
        'title': 'Extending scope of robust optimization: comprehensive robust counterparts of uncertain problems',
        'known_rules': (
            (('ben-tal', 'comprehensive robust counterpart'), ('2006', 'tractable', 'conic')),
            (('comprehensive robust counterpart',), ('uncertain linear', 'piecewise linear', 'conic')),
        ),
    },
    {
        'id': 'gkm_2006',
        'citation': 'Goulart-Kerrigan-Maciejowski (2006)',
        'authors': ('Paul J. Goulart', 'Eric C. Kerrigan', 'Jan M. Maciejowski'),
        'year': '2006',
        'title': 'Optimization over state feedback policies for robust control with constraints',
        'known_rules': (
            (('disturbance feedback', 'affine disturbance'), ('state feedback', 'q-parameterization', 'youla'), ('equivalen', 'convex', 'same')),
            (('goulart', 'kerrigan', 'maciejowski'), ('state feedback', 'disturbance feedback')),
        ),
    },
    {
        'id': 'bg_2012',
        'citation': 'Bertsimas-Goyal (2012)',
        'authors': ('Dimitris Bertsimas', 'Vineet Goyal'),
        'year': '2012',
        'title': 'On the power and limitations of affine policies in two-stage adaptive optimization',
        'known_rules': (
            (('affine decision rule', 'affine polic', 'adr'), ('simplex',), ('exact', 'optimal')),
            (('bertsimas', 'goyal'), ('2012', 'simplex', 'affine polic')),
        ),
    },
    {
        'id': 'iss_2013',
        'citation': 'Iancu-Sharma-Sviridenko (2013)',
        'authors': ('Dan A. Iancu', 'Mayank Sharma', 'Maxim Sviridenko'),
        'year': '2013',
        'title': 'Supermodularity and affine policies in dynamic robust optimization',
        'known_rules': (
            (('supermodular', 'lattice'), ('affine polic', 'affine decision rule'), ('optimal', 'exact', 'dynamic robust')),
            (('iancu', 'sharma', 'sviridenko'), ('supermodular', 'affine')),
        ),
    },
    {
        'id': 'gwk_2015',
        'citation': 'Georghiou-Wiesemann-Kuhn (2015)',
        'authors': ('Angelos Georghiou', 'Wolfram Wiesemann', 'Daniel Kuhn'),
        'year': '2015',
        'title': 'Generalized decision rule approximations for stochastic programming via liftings',
        'known_rules': (
            (('generalized decision rule', 'piecewise linear decision rule'), ('lifting', 'lifted'), ('stochastic programming', 'approximation', 'tractable')),
            (('georghiou', 'wiesemann', 'kuhn'), ('2015', 'lifting', 'generalized decision')),
        ),
    },
    {
        'id': 'gtw_2020_2026',
        'citation': 'Georghiou-Tsoukalas-Wiesemann (2020/2026)',
        'authors': ('Angelos Georghiou', 'Angelos Tsoukalas', 'Wolfram Wiesemann'),
        'year': '2020/2026',
        'title': 'Primal-Dual Lifting Scheme (2020) and Optimality of Affine Decision Rules in DRO (2025/2026)',
        'known_rules': (
            (('primal-dual lifting', 'primal dual lifting'), ('two-stage robust', 'adjustable robust')),
            (('inverse-positive', 'm-matrix', 'dominating constraint'), ('affine decision rule', 'adr'), ('optimal', 'exact')),
            (('georghiou', 'tsoukalas', 'wiesemann'), ('2020', '2025', '2026', 'lifting', 'optimality')),
        ),
    },
    {
        'id': 'tws_2024',
        'citation': 'Thoma-Walther-Schiffer (2024)',
        'authors': ('Fabian Thoma', 'Grit Walther', 'Maximilian Schiffer'),
        'year': '2024',
        'title': 'Multistage adaptive robust optimization and decision rule approximations',
        'known_rules': (
            (('thoma', 'walther', 'schiffer'), ('2024', 'robust', 'decision rule', 'multistage')),
        ),
    },
)


class BudgetExceeded(ValueError):
    pass


def _number(value, *, integral=False, minimum=0, maximum=math.inf):
    if (type(value) not in ((int,) if integral else (int, float)) or
            not minimum <= value <= maximum or not math.isfinite(value)):
        raise ValueError(f'invalid resource quantity: {value!r}')


@dataclasses.dataclass(frozen=True)
class BudgetSpec:
    max_compactions: int = 6
    max_rounds_per_stage: int = 4
    max_step_timeout_sec: float = 120
    max_total_wall_sec: float = 1200
    max_tokens: int = 32_000
    max_calls: int = 32
    max_cloud_cu: float = 0.0

    def __post_init__(self):
        _number(self.max_compactions, integral=True, maximum=6)
        _number(self.max_rounds_per_stage, integral=True, minimum=1, maximum=4)
        _number(self.max_step_timeout_sec, minimum=0.001, maximum=1800)
        _number(self.max_total_wall_sec, minimum=0.001, maximum=14400)
        _number(self.max_tokens, integral=True)
        _number(self.max_calls, integral=True)
        _number(self.max_cloud_cu)

    def preflight(self, plan: Sequence[StageSpec]):
        if tuple(s.stage for s in plan) != tuple(NEXT):
            raise ValueError('plan must cover the ordered nonterminal stages exactly once')
        totals = dict(calls=0, tokens=0, compactions=0, cloud_cu=0.0)
        wall = 0.0
        for spec in plan:
            if (spec.estimated_rounds > self.max_rounds_per_stage or
                    spec.timeout_sec > self.max_step_timeout_sec):
                raise BudgetExceeded(f'{spec.stage.value}: rounds or attempt timeout')
            wall += spec.timeout_sec * spec.estimated_rounds
            for k in totals:
                totals[k] += getattr(spec, k) * spec.estimated_rounds
        self.check(totals)
        if wall > self.max_total_wall_sec:
            raise BudgetExceeded('estimated total wall time')
        return {**totals, 'wall_sec': wall}

    def check(self, totals):
        for k, value in totals.items():
            if value > getattr(self, 'max_' + k):
                raise BudgetExceeded(k)


@dataclasses.dataclass(frozen=True)
class StageSpec:
    stage: Stage
    timeout_sec: float
    calls: int = 0  # maximum guarded external calls per attempt
    tokens: int = 0  # conservative token/CU/compaction reservations per attempt
    compactions: int = 0
    cloud_cu: float = 0.0
    estimated_rounds: int = 1
    replay_safe: bool = False

    def __post_init__(self):
        if not isinstance(self.stage, Stage) or type(self.replay_safe) is not bool:
            raise ValueError('invalid stage specification')
        for n in (self.tokens, self.calls, self.compactions):
            _number(n, integral=True)
        _number(self.timeout_sec, minimum=0.001)
        _number(self.estimated_rounds, integral=True, minimum=1)
        _number(self.cloud_cu)


def persistent_path(path: Path) -> Path:
    resolved = path.expanduser().resolve()
    tmp_root = Path('/tmp').resolve()
    allowed_roots = tuple(
        root
        for root in {
            STATE.resolve(),
            (Path.home() / '.local/state/autoresearcher').resolve(),
            REPO.resolve(),
        }
        if root != tmp_root
    )
    if not any(resolved.is_relative_to(root) for root in allowed_roots):
        raise ValueError('state must be under the repository or ~/.local/state/autoresearcher, never /tmp')
    return resolved


def _sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def _encode(data) -> bytes:
    return json.dumps(data, sort_keys=True, allow_nan=False, separators=(',', ':')).encode()


class CommandResult(subprocess.CompletedProcess):
    """Text for handlers, unmodified byte digests for evidence."""

    def __init__(self, argv, code, stdout, stderr):
        super().__init__(argv, code, stdout.decode(errors='replace'), stderr.decode(errors='replace'))
        self.stdout_sha256 = _sha(stdout)
        self.stderr_sha256 = _sha(stderr)


def run_bounded_command(argv: Sequence[str], *, cwd: Path, timeout_sec: float,
                        scratch: Path | None = None, stdin: str = '') -> CommandResult:
    """POSIX, shell-free. Bound combined output, process *and* pipe-drain time.

    Commands are local trusted tools that do not escape their process group.
    No unbounded communicate() after a timeout (a grandchild may own a pipe).
    Nonzero exit is returned; expiry raises TimeoutExpired with partial bytes.
    """
    _number(timeout_sec, minimum=0.000001, maximum=1800)
    if not argv or isinstance(argv, (str, bytes)) or not all(isinstance(a, str) for a in argv):
        raise ValueError('expected a nonempty argv vector')
    scratch = persistent_path(scratch or STATE / 'tmp')
    scratch.mkdir(parents=True, exist_ok=True, mode=0o700)
    env = {**os.environ, **dict.fromkeys(('TMPDIR', 'TEMP', 'TMP'), str(scratch))}
    end = time.monotonic() + timeout_sec
    out, err = bytearray(), bytearray()
    with tempfile.TemporaryFile(dir=scratch) as input_file:
        input_file.write(stdin.encode())
        input_file.seek(0)
        # GNU timeout is also a watchdog if the Python supervisor itself crashes.
        # Normally the monotonic deadline below fires first and preserves partial IO.
        guarded = ['timeout', '--signal=KILL', '--', f'{timeout_sec + 0.1:.6f}s', *argv]
        p = subprocess.Popen(guarded, cwd=cwd, env=env, stdin=input_file, stdout=subprocess.PIPE,
                             stderr=subprocess.PIPE, start_new_session=True)
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(p.stdout, selectors.EVENT_READ, out)
                sel.register(p.stderr, selectors.EVENT_READ, err)
                while sel.get_map():
                    remaining = end - time.monotonic()
                    if remaining <= 0:
                        raise subprocess.TimeoutExpired(argv, timeout_sec, bytes(out), bytes(err))
                    for key, _ in sel.select(remaining):
                        block = os.read(key.fd, 65536)
                        if block:
                            key.data.extend(block)
                            if len(out) + len(err) > 8 * 1024**2:
                                raise BudgetExceeded('command output exceeds 8 MiB')
                        else:
                            sel.unregister(key.fd)
                try:
                    code = p.wait(timeout=max(0, end - time.monotonic()))
                except subprocess.TimeoutExpired as exc:
                    raise subprocess.TimeoutExpired(argv, timeout_sec, bytes(out), bytes(err)) from exc
            return CommandResult(argv, code, bytes(out), bytes(err))
        except _WallExpired as exc:
            raise subprocess.TimeoutExpired(argv, timeout_sec, bytes(out), bytes(err)) from exc
        finally:
            with contextlib.suppress(ProcessLookupError):
                os.killpg(p.pid, signal.SIGKILL)
            p.stdout.close()
            p.stderr.close()
            p.wait(timeout=0.5)


def _sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


class DurableRunStore:
    """Single writer (non-blocking flock), checksummed whole-snapshot journal."""

    def __init__(self, run_id: str, root: Path | None = None):
        if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,95}', run_id):
            raise ValueError('unsafe run ID')
        parent = persistent_path(root or STATE / 'runs')
        self.directory = persistent_path(parent / run_id)
        if self.directory.parent != parent:
            raise ValueError('run directory escapes root')
        self.path = self.directory / 'checkpoint.json'

    @contextlib.contextmanager
    def lock(self):
        self.directory.mkdir(parents=True, exist_ok=True, mode=0o700)
        _sync_dir(self.directory.parent)
        with (self.directory / 'writer.lock').open('a') as stream:
            fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
            yield

    def save(self, state):
        self.write_file(self.path.name, _encode({'version': 1, 'sha256': _sha(_encode(state)), 'state': state}))

    def write_file(self, name: str, payload: bytes):
        if not re.fullmatch(r'[a-zA-Z0-9][a-zA-Z0-9_.-]*', name):
            raise ValueError('unsafe artifact name')
        with tempfile.NamedTemporaryFile(dir=self.directory, delete=False) as stream:
            tmp = Path(stream.name)
            try:
                stream.write(payload)
                stream.flush()
                os.fsync(stream.fileno())
                os.replace(tmp, self.directory / name)
                _sync_dir(self.directory)
            finally:
                tmp.unlink(missing_ok=True)

    def load(self):
        data = json.loads(self.path.read_bytes())
        if data['version'] != 1 or _sha(_encode(data['state'])) != data['sha256']:
            raise ValueError('invalid checkpoint version or checksum')
        return data['state']


class Decision(str, enum.Enum):
    ADVANCE = 'advance'
    RETRY = 'retry'
    HOLD = 'hold'
    REFUTED = 'refuted'
    DESCOPED = 'descoped'


@dataclasses.dataclass(frozen=True)
class AuditReceipt:
    """Receipt *references*, supplied only by a trusted Board or live_3family audit handler.

    The controller authenticates the L1 pass and independent L2 ACCEPT first.
    Hash and SHA checks here bind that handoff; they are not standalone authentication.
    """
    l1_candidate_sha: str
    l2_candidate_sha: str
    l1_receipt_sha256: str
    l2_receipt_sha256: str
    author_family: str
    reviewer_family: str

    def matches(self, sha):
        if not (self.l1_candidate_sha == self.l2_candidate_sha == sha and
                all(re.fullmatch('[0-9a-f]{64}', d) for d in
                    (self.l1_receipt_sha256, self.l2_receipt_sha256)) and
                self.l1_receipt_sha256 != self.l2_receipt_sha256 and
                all(s.strip() for s in (self.author_family, self.reviewer_family))):
            return False
        author_tokens = {t.strip().casefold() for t in re.split(r'[+,]', self.author_family) if t.strip()}
        reviewer_tokens = {t.strip().casefold() for t in re.split(r'[+,]', self.reviewer_family) if t.strip()}
        return bool(author_tokens and reviewer_tokens) and author_tokens.isdisjoint(reviewer_tokens)


@dataclasses.dataclass(frozen=True)
class Outcome:
    decision: Decision
    evidence: str  # digestible reason, pointer or receipt; never model self-attestation
    audit: AuditReceipt | None = None


class Attempt:
    def __init__(self, spec, store, state, deadline, priors):
        self.spec = spec
        self.store = store
        self.state = state
        self.end = min(time.monotonic() + spec.timeout_sec, deadline)
        self.calls = 0
        self.priors = priors
        self.used = {'tokens': 0, 'compactions': 0, 'cloud_cu': 0.0}

    def _debit(self, *, tokens: int = 0, compactions: int = 0, cloud_cu: float = 0.0) -> dict[str, Any]:
        cost = dict(tokens=tokens, compactions=compactions, cloud_cu=cloud_cu)
        for k, n in cost.items():
            _number(n, integral=k != 'cloud_cu')
            if self.used[k] + n > getattr(self.spec, k):
                raise BudgetExceeded('unreserved ' + k)
        self.used = {k: n + self.used[k] for k, n in cost.items()}
        ledger = self.state['ledger']
        if self.calls >= self.spec.calls or ledger['calls'] >= self.state['budget']['max_calls']:
            raise BudgetExceeded('calls')
        self.calls += 1
        ledger['calls'] += 1
        return cost

    def run(self, argv, *, cwd: Path, tokens: int = 0, compactions: int = 0, cloud_cu: float = 0):
        """Debit an operation against this attempt's prepaid allowance before launch."""
        cost = self._debit(tokens=tokens, compactions=compactions, cloud_cu=cloud_cu)
        ledger = self.state['ledger']
        event = {'stage': self.spec.stage, 'round': ledger['rounds'][self.spec.stage],
                 'argv': list(sanitize_argv_for_log(argv)), 'status': 'reserved', 'cost': cost}
        self.state['commands'].append(event)
        self.store.save(self.state)
        try:
            remaining = self.end - time.monotonic()
            if remaining < 0.000001:
                raise BudgetExceeded('wall time')
            result = run_bounded_command(argv, cwd=cwd, timeout_sec=remaining,
                                         scratch=self.store.directory / 'scratch', stdin=self.priors)
        except subprocess.TimeoutExpired as exc:
            event.update(status='timeout', stdout_sha256=_sha(exc.stdout or b''),
                         stderr_sha256=_sha(exc.stderr or b''))
            raise BudgetExceeded('command timeout') from exc
        event.update(status='finished', exit_code=result.returncode,
                     stdout_sha256=result.stdout_sha256, stderr_sha256=result.stderr_sha256)
        self.store.save(self.state)
        result.check_returncode()
        return result

    def invoke_adapter(
        self,
        adapter: LiveProviderAdapter,
        request: ProviderRequest,
        *,
        cwd: Path = REPO,
        tokens: int = 0,
        compactions: int = 0,
        cloud_cu: float = 0.0,
    ) -> ProviderResponse:
        """Debit prepaid allowance, persist a secret-free reservation, and invoke a live adapter."""
        cost = self._debit(tokens=tokens, compactions=compactions, cloud_cu=cloud_cu)
        ledger = self.state['ledger']
        event: dict[str, Any] = {
            'stage': self.spec.stage,
            'round': ledger['rounds'][self.spec.stage],
            'kind': 'provider_adapter',
            'provider': adapter.provider,
            'family': adapter.family,
            'model': adapter.model,
            'role': request.role,
            'status': 'reserved',
            'cost': cost,
        }
        self.state['commands'].append(event)
        self.store.save(self.state)
        remaining = self.end - time.monotonic()
        if remaining < 0.001:
            event['status'] = 'timeout'
            self.store.save(self.state)
            raise BudgetExceeded('wall time')
        clamped = dataclasses.replace(request, timeout_sec=min(request.timeout_sec, remaining))
        try:
            response = adapter.invoke(
                clamped,
                cwd=cwd,
                scratch=self.store.directory / 'scratch',
            )
        except AdapterTimeoutError as exc:
            event.update(
                status='timeout',
                stdout_sha256=exc.stdout_sha256,
                stderr_sha256=exc.stderr_sha256,
            )
            self.store.save(self.state)
            raise BudgetExceeded('command timeout') from exc
        except AdapterOutputLimitError as exc:
            event['status'] = 'output_limit'
            self.store.save(self.state)
            raise BudgetExceeded('output byte ceiling') from exc
        except (BannedModelError, AdapterPolicyError) as exc:
            event['status'] = 'policy_rejected'
            event['error'] = redact_secrets(str(exc))
            self.store.save(self.state)
            raise
        except Exception as exc:
            event['status'] = 'error'
            event['error'] = redact_secrets(f'{type(exc).__name__}: {exc}')
            self.store.save(self.state)
            raise
        event.update(status='finished', **response.to_checkpoint_record())
        self.store.save(self.state)
        return response

    def reserve_event(
        self,
        label: str,
        *,
        tokens: int = 0,
        compactions: int = 0,
        cloud_cu: float = 0.0,
    ) -> dict[str, Any]:
        """Durably reserve a non-subprocess trusted operation (e.g. 3-family referee panel)."""
        cost = self._debit(tokens=tokens, compactions=compactions, cloud_cu=cloud_cu)
        ledger = self.state['ledger']
        event: dict[str, Any] = {
            'stage': self.spec.stage,
            'round': ledger['rounds'][self.spec.stage],
            'kind': redact_secrets(label),
            'status': 'reserved',
            'cost': cost,
        }
        self.state['commands'].append(event)
        self.store.save(self.state)
        return event


class _WallExpired(BudgetExceeded):
    pass


@contextlib.contextmanager
def _wall_guard(seconds):
    """Bound trusted in-process stage code, including blocking IO, on POSIX main thread."""
    if seconds <= 0:
        raise _WallExpired('stage wall time')
    if signal.getitimer(signal.ITIMER_REAL)[0]:
        raise RuntimeError('stage requires an unoccupied POSIX interval timer')

    def expire(signum, frame):
        raise _WallExpired('stage wall time')

    previous = signal.signal(signal.SIGALRM, expire)
    try:
        signal.setitimer(signal.ITIMER_REAL, seconds)
        yield
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, previous)


class ResearchGraph:
    """A lease accounts for modeled work, not for arbitrary untrusted programs.

    Handlers must use Attempt.run / Attempt.invoke_adapter for external work;
    use bounded local data for in-process bookkeeping. A nonzero checker is a
    hold, never a mathematical refutation.
    """

    def __init__(self, plan: Sequence[StageSpec], handlers: Mapping[Stage, Callable],
                 budget: BudgetSpec, *, recipe: str, priors: Callable[[], str],
                 claim_key: str, lookup: Callable[[str], dict | None]):
        self.plan = tuple(plan)
        self.budget = budget
        self.estimate = budget.preflight(self.plan)
        if set(handlers) != set(NEXT) or not recipe.strip():
            raise ValueError('missing stage handlers or recipe ID')
        self.handlers = dict(handlers)
        self.recipe = recipe
        self.priors = priors
        self.claim_key = claim_key
        self.lookup = lookup
        if not claim_key.strip() or not callable(lookup):
            raise ValueError('named conjectures require a prior lookup')

    def execute(self, store: DurableRunStore, candidate_sha: str, *, resume=False):
        if not re.fullmatch('[0-9a-f]{40}|[0-9a-f]{64}', candidate_sha):
            raise ValueError('full Git object ID required')
        config = {'recipe': self.recipe, 'claim_key': self.claim_key, 'plan': [dataclasses.asdict(s) for s in self.plan],
                  'budget': dataclasses.asdict(self.budget), 'sha': candidate_sha}
        with store.lock():
            if resume:
                state = store.load()
                if any(state[k] != v for k, v in config.items()):
                    raise ValueError('resume SHA, plan, recipe or budget mismatch')
            else:
                if store.path.exists():
                    raise FileExistsError('run already exists; use --resume')
                state = {**config, 'stage': Stage.INTAKE, 'started': time.time(), 'inflight': False,
                         'history': [], 'commands': [], 'ledger': {'rounds': {}, 'tokens': 0,
                         'cloud_cu': 0.0, 'compactions': 0, 'calls': 0}}
                store.save(state)
            ledger = state['ledger']

            def transition(dest, reason, evidence=''):
                clean_reason = redact_secrets(str(reason))
                clean_evidence = redact_secrets(str(evidence))
                state['history'].append({'from': state['stage'], 'to': dest, 'reason': clean_reason,
                                         'sha': candidate_sha, 'time': time.time(),
                                         'evidence_sha256': _sha(clean_evidence.encode()),
                                         'ledger': json.loads(_encode(ledger))})
                state.update(stage=dest, inflight=False)
                store.save(state)

            age = time.time() - state['started']
            deadline = time.monotonic() + self.budget.max_total_wall_sec - age
            while (stage := Stage(state['stage'])) in NEXT:
                spec = self.plan[PATH.index(stage)]
                if state['inflight'] and not spec.replay_safe:
                    transition(Stage.DESCOPED, 'interrupted non-replay-safe action; reconcile manually')
                    break
                try:
                    if age < 0 or time.monotonic() >= deadline:
                        raise BudgetExceeded('total wall time')
                    n = ledger['rounds'].get(stage, 0) + 1
                    if n > self.budget.max_rounds_per_stage:
                        raise BudgetExceeded('rounds per stage')
                    reserved = {k: ledger[k] + getattr(spec, k) for k in ('tokens', 'compactions', 'cloud_cu')}
                    self.budget.check({**reserved, 'calls': ledger['calls'] + spec.calls})
                    ledger.update(reserved)
                    ledger['rounds'][stage] = n
                    state['inflight'] = True
                    store.save(state)
                    attempt_end = min(deadline, time.monotonic() + spec.timeout_sec)
                    with _wall_guard(attempt_end - time.monotonic()):
                        priors = self.priors() if stage == Stage.REFINE else ''
                        if stage == Stage.REFINE and not priors.strip():
                            raise ValueError('missing refuted priors')
                        ctx = Attempt(spec, store, state, attempt_end, priors)
                        prior = self.lookup(self.claim_key) if stage == Stage.REFINE else None
                        if prior and prior['status'] == 'refuted':
                            result = Outcome(Decision.REFUTED, prior['id'] + ': ' + prior['witness'])
                        else:
                            result = self.handlers[stage](ctx)
                    if time.monotonic() >= ctx.end:
                        raise BudgetExceeded('attempt wall time')
                    if not isinstance(result, Outcome) or not isinstance(result.decision, Decision) or not result.evidence.strip():
                        raise ValueError('stage returned no decision or evidence')
                    if stage == Stage.AUDIT and result.decision == Decision.ADVANCE:
                        if not result.audit or not result.audit.matches(candidate_sha):
                            raise ValueError('missing or mismatched same-SHA independent audit')
                        state['audit_receipt'] = dataclasses.asdict(result.audit)
                except BudgetExceeded as exc:
                    transition(Stage.STOP, str(exc))
                    break
                except Exception as exc:
                    transition(stage, f'hold: {type(exc).__name__}: {redact_secrets(str(exc))}')
                    break
                dest = {Decision.ADVANCE: NEXT[stage], Decision.HOLD: stage, Decision.RETRY: stage,
                        Decision.REFUTED: Stage.REFUTED, Decision.DESCOPED: Stage.DESCOPED}[result.decision]
                transition(dest, f'{result.decision.value}: {result.evidence}', result.evidence)
                if result.decision == Decision.HOLD:
                    break
            return state


# ---------------------------------------------------------------------------
# Autonomous Discovery Data Models & Deterministic Checkers (AR4-02)
# ---------------------------------------------------------------------------


@dataclasses.dataclass(frozen=True)
class ConjectureCandidate:
    """Structured high-dimensional conjecture candidate proposed for falsification."""

    conjecture_id: str
    statement: str
    taxonomy: str
    assumptions: tuple[str, ...]
    dimension_regime: str = 'd >= 20, T >= 10'
    tested_dimension: int = 20
    is_parametric: bool = True
    parameter_quantification: str = ''
    structure_class: str = ''
    claims_scalability: bool = True
    author_family: str = 'openai'
    author_model: str = 'gpt-6.3-astra'
    lean_target_decl: str = ''
    lean_module: str = 'AroProofs.Inventory'
    falsification_spec: Mapping[str, Any] = dataclasses.field(default_factory=dict)

    def __post_init__(self) -> None:
        if not self.conjecture_id.strip() or not self.statement.strip():
            raise ValueError('ConjectureCandidate requires non-empty conjecture_id and statement')
        if self.taxonomy not in CANONICAL_TAXONOMY:
            raise ValueError(f'invalid taxonomy {self.taxonomy!r}; expected one of {sorted(CANONICAL_TAXONOMY)}')

    def to_anti_toy_claim(self) -> dict[str, Any]:
        return {
            'kind': 'positive_theorem',
            'id': self.conjecture_id,
            'statement': self.statement,
            'taxonomy': self.taxonomy,
            'is_parametric': self.is_parametric,
            'parameter_quantification': self.parameter_quantification,
            'structure_class': self.structure_class,
            'tested_dimension': self.tested_dimension,
            'claims_scalability': self.claims_scalability,
        }

    def to_dict(self) -> dict[str, Any]:
        return sanitize_checkpoint_data(
            {
                'conjecture_id': self.conjecture_id,
                'statement': self.statement,
                'taxonomy': self.taxonomy,
                'assumptions': list(self.assumptions),
                'dimension_regime': self.dimension_regime,
                'tested_dimension': self.tested_dimension,
                'is_parametric': self.is_parametric,
                'parameter_quantification': self.parameter_quantification,
                'structure_class': self.structure_class,
                'claims_scalability': self.claims_scalability,
                'author_family': self.author_family,
                'author_model': self.author_model,
                'lean_target_decl': self.lean_target_decl,
                'lean_module': self.lean_module,
                'falsification_spec': dict(self.falsification_spec),
            }
        )

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> ConjectureCandidate:
        if not isinstance(data, Mapping):
            raise ValueError('ConjectureCandidate payload must be a JSON object')
        assumptions_raw = data.get('assumptions', ())
        if isinstance(assumptions_raw, str):
            assumptions = (assumptions_raw.strip(),) if assumptions_raw.strip() else ()
        elif isinstance(assumptions_raw, Sequence):
            assumptions = tuple(str(x).strip() for x in assumptions_raw if str(x).strip())
        else:
            raise ValueError('ConjectureCandidate.assumptions must be a sequence')
        tested_dim = data.get('tested_dimension', 20)
        if isinstance(tested_dim, bool) or not isinstance(tested_dim, int):
            raise ValueError(f'ConjectureCandidate.tested_dimension must be an int, got {tested_dim!r}')
        return cls(
            conjecture_id=str(data.get('conjecture_id', '')).strip(),
            statement=str(data.get('statement', '')).strip(),
            taxonomy=str(data.get('taxonomy', 'exact_reformulation')).strip(),
            assumptions=assumptions,
            dimension_regime=str(data.get('dimension_regime', 'd >= 20, T >= 10')).strip(),
            tested_dimension=tested_dim,
            is_parametric=bool(data.get('is_parametric', True)),
            parameter_quantification=str(data.get('parameter_quantification', '')).strip(),
            structure_class=str(data.get('structure_class', '')).strip(),
            claims_scalability=bool(data.get('claims_scalability', True)),
            author_family=str(data.get('author_family', 'openai')).strip().lower() or 'openai',
            author_model=str(data.get('author_model', 'gpt-6.3-astra')).strip() or 'gpt-6.3-astra',
            lean_target_decl=str(data.get('lean_target_decl', '')).strip(),
            lean_module=str(data.get('lean_module', 'AroProofs.Inventory')).strip() or 'AroProofs.Inventory',
            falsification_spec=dict(data.get('falsification_spec', {}))
            if isinstance(data.get('falsification_spec'), Mapping)
            else {},
        )


@dataclasses.dataclass(frozen=True)
class FalsificationOutcome:
    """Exact-rational / LP adversarial falsification result."""

    survived: bool
    witness_id: str | None = None
    witness_summary: str = ''
    exact_rationals: Mapping[str, str] = dataclasses.field(default_factory=dict)
    minimal_dimensions: Mapping[str, int] | None = None
    oracle_name: str = 'exact_rational_lp'
    evidence_paths: tuple[str, ...] = ()

    def to_dict(self) -> dict[str, Any]:
        return sanitize_checkpoint_data(
            {
                'survived': bool(self.survived),
                'witness_id': self.witness_id,
                'witness_summary': self.witness_summary,
                'exact_rationals': dict(self.exact_rationals),
                'minimal_dimensions': dict(self.minimal_dimensions) if self.minimal_dimensions else None,
                'oracle_name': self.oracle_name,
                'evidence_paths': list(self.evidence_paths),
            }
        )


@dataclasses.dataclass(frozen=True)
class LeanAuditResult:
    """Fail-closed static + kernel Lean 4 audit verdict."""

    passed: bool
    violations: tuple[str, ...]
    axioms_observed: tuple[str, ...]
    source_sha256: str


def check_literature_novelty(
    claim_text: str,
    *,
    repo_root: Path = REPO,
) -> dict[str, Any]:
    """Screen a candidate claim against the 7 mandatory classic/modern anchors."""
    if not isinstance(claim_text, str) or not claim_text.strip():
        raise ValueError('claim_text must be a non-empty string')
    haystack = ' '.join(claim_text.lower().split())
    matched_ids: list[str] = []
    matched_anchors: list[dict[str, str]] = []
    for anchor in MANDATORY_LITERATURE_ANCHORS:
        hit = False
        for rule in anchor['known_rules']:
            if all(any(tok in haystack for tok in group) for group in rule):
                hit = True
                break
        if hit:
            matched_ids.append(anchor['id'])
            matched_anchors.append(
                {
                    'id': anchor['id'],
                    'citation': anchor['citation'],
                    'title': anchor['title'],
                }
            )
    # Also check exact normalized statement match against already-proved Atlas theorems
    atlas_path = repo_root / 'research' / 'atlas' / 'atlas.json'
    matched_atlas: list[str] = []
    if atlas_path.is_file():
        try:
            atlas = json.loads(atlas_path.read_text(encoding='utf-8'))
            for node in atlas.get('nodes', []):
                if node.get('status') == 'lean_proved':
                    stmt = ' '.join(str(node.get('statement_en', '')).lower().split())
                    if stmt and stmt == haystack:
                        matched_atlas.append(str(node['id']))
        except (OSError, json.JSONDecodeError, KeyError):
            pass

    novel = not matched_ids and not matched_atlas
    reasons: list[str] = []
    if matched_ids:
        reasons.append('matches mandatory anchor(s): ' + ', '.join(matched_ids))
    if matched_atlas:
        reasons.append('already lean_proved in Atlas: ' + ', '.join(matched_atlas))
    return {
        'novel': novel,
        'verdict': 'NOVEL' if novel else 'ALREADY_KNOWN',
        'anchors_checked': [a['id'] for a in MANDATORY_LITERATURE_ANCHORS],
        'matched_anchor_ids': matched_ids,
        'matched_anchors': matched_anchors,
        'matched_atlas_ids': matched_atlas,
        'reason': '; '.join(reasons) if reasons else 'no overlap with known mandatory anchor theorems',
    }


def _parse_exact_fraction(value: Any, *, field: str) -> Fraction:
    """Parse an exact finite rational value, rejecting bool/None/NaN/Inf."""
    if value is None or isinstance(value, bool):
        raise ValueError(f'{field} contains invalid non-rational value {value!r}')
    if isinstance(value, Fraction):
        return value
    if isinstance(value, int):
        return Fraction(value)
    if isinstance(value, Decimal):
        if not value.is_finite():
            raise ValueError(f'{field} contains non-finite Decimal {value!r}')
        return Fraction(value)
    if isinstance(value, float):
        if not math.isfinite(value):
            raise ValueError(f'{field} contains non-finite float {value!r}')
        return Fraction(str(value))
    if isinstance(value, str):
        s = value.strip()
        if not s or s.lower() in {
            'nan', '+nan', '-nan', 'inf', '+inf', '-inf',
            'infinity', '+infinity', '-infinity', 'null', 'none', 'true', 'false',
        }:
            raise ValueError(f'{field} contains invalid rational token {value!r}')
        try:
            return Fraction(s)
        except (ValueError, ZeroDivisionError) as exc:
            raise ValueError(f'{field} contains invalid rational {value!r}: {exc}') from exc
    raise ValueError(f'{field} contains unsupported type {type(value).__name__}: {value!r}')


def _is_lp_falsification_spec(spec: Any) -> bool:
    """Return True iff spec contains an explicit ARO/ADR LP formulation to solve via exact simplex."""
    return (
        isinstance(spec, Mapping)
        and 'vertices' in spec
        and 'c_y' in spec
        and ('A_y' in spec or 'constraints_per_vertex' in spec)
    )


def _solve_exact_lp_falsification_spec(spec: Mapping[str, Any]) -> FalsificationOutcome:
    """Recompute exact V_ARO and V_ADR from explicit LP matrices using Two-Phase Bland Simplex."""
    raw_vertices = spec.get('vertices')
    raw_cy = spec.get('c_y')
    if (
        not isinstance(raw_vertices, Sequence)
        or isinstance(raw_vertices, (str, bytes))
        or len(raw_vertices) == 0
        or not isinstance(raw_cy, Sequence)
        or isinstance(raw_cy, (str, bytes))
        or len(raw_cy) == 0
    ):
        raise ValueError('LP falsification spec requires non-empty vertices and c_y')

    vertices: list[tuple[Fraction, ...]] = []
    dim: int | None = None
    for idx, v in enumerate(raw_vertices):
        if not isinstance(v, Sequence) or isinstance(v, (str, bytes)) or len(v) == 0:
            raise ValueError(f'vertex #{idx} must be a non-empty coordinate sequence')
        vec = tuple(_parse_exact_fraction(coord, field=f'vertices[{idx}]') for coord in v)
        if dim is None:
            dim = len(vec)
        elif len(vec) != dim:
            raise ValueError(f'vertex #{idx} dimension {len(vec)} != {dim}')
        vertices.append(vec)
    if dim is None:
        raise ValueError('LP falsification spec requires at least one vertex')

    c_y = [_parse_exact_fraction(val, field='c_y') for val in raw_cy]
    n_y = len(c_y)
    nonnegative_y = bool(spec.get('nonnegative_y', False))
    instance_id = str(spec.get('instance_id') or 'exact-rational-lp-instance').strip()

    constraints_by_v: list[list[tuple[list[Fraction], Fraction]]] = []
    if 'constraints_per_vertex' in spec:
        raw_cpv = spec['constraints_per_vertex']
        if (
            not isinstance(raw_cpv, Sequence)
            or isinstance(raw_cpv, (str, bytes))
            or len(raw_cpv) != len(vertices)
        ):
            raise ValueError('constraints_per_vertex must match len(vertices)')
        for v_idx, v_rows in enumerate(raw_cpv):
            if not isinstance(v_rows, Sequence) or isinstance(v_rows, (str, bytes)):
                raise ValueError(f'constraints_per_vertex[{v_idx}] must be a sequence')
            parsed_rows: list[tuple[list[Fraction], Fraction]] = []
            for r_idx, pair in enumerate(v_rows):
                if not isinstance(pair, Sequence) or isinstance(pair, (str, bytes)) or len(pair) != 2:
                    raise ValueError(f'constraints_per_vertex[{v_idx}][{r_idx}] must be [a_y, rhs]')
                a_raw, rhs_raw = pair
                if not isinstance(a_raw, Sequence) or isinstance(a_raw, (str, bytes)) or len(a_raw) != n_y:
                    raise ValueError(f'constraints_per_vertex[{v_idx}][{r_idx}] a_y length != {n_y}')
                a_row = [_parse_exact_fraction(x, field=f'a_y[{v_idx}][{r_idx}]') for x in a_raw]
                rhs = _parse_exact_fraction(rhs_raw, field=f'rhs[{v_idx}][{r_idx}]')
                parsed_rows.append((a_row, rhs))
            constraints_by_v.append(parsed_rows)
    else:
        raw_ay = spec.get('A_y')
        raw_b = spec.get('b')
        raw_bv = spec.get('B_v')
        if (
            not isinstance(raw_ay, Sequence)
            or isinstance(raw_ay, (str, bytes))
            or not isinstance(raw_b, Sequence)
            or isinstance(raw_b, (str, bytes))
            or len(raw_ay) != len(raw_b)
        ):
            raise ValueError('LP falsification spec requires matching A_y and b')
        m_rows = len(raw_ay)
        A_y: list[list[Fraction]] = []
        for i, row in enumerate(raw_ay):
            if not isinstance(row, Sequence) or isinstance(row, (str, bytes)) or len(row) != n_y:
                raise ValueError(f'A_y[{i}] length must equal len(c_y)={n_y}')
            A_y.append([_parse_exact_fraction(x, field=f'A_y[{i}]') for x in row])
        b_vec = [_parse_exact_fraction(x, field=f'b[{i}]') for i, x in enumerate(raw_b)]
        if raw_bv is None:
            B_v = [[Fraction(0)] * dim for _ in range(m_rows)]
        else:
            if not isinstance(raw_bv, Sequence) or isinstance(raw_bv, (str, bytes)) or len(raw_bv) != m_rows:
                raise ValueError('B_v row count must match A_y')
            B_v = []
            for i, row in enumerate(raw_bv):
                if not isinstance(row, Sequence) or isinstance(row, (str, bytes)) or len(row) != dim:
                    raise ValueError(f'B_v[{i}] length must equal vertex dimension {dim}')
                B_v.append([_parse_exact_fraction(x, field=f'B_v[{i}]') for x in row])
        for v in vertices:
            v_rows_parsed: list[tuple[list[Fraction], Fraction]] = []
            for i in range(m_rows):
                rhs = b_vec[i] + sum((B_v[i][j] * v[j] for j in range(dim)), Fraction(0))
                v_rows_parsed.append((list(A_y[i]), rhs))
            constraints_by_v.append(v_rows_parsed)

    if nonnegative_y:
        for v_rows_parsed in constraints_by_v:
            for k in range(n_y):
                neg_unit = [Fraction(0)] * n_y
                neg_unit[k] = Fraction(-1)
                v_rows_parsed.append((neg_unit, Fraction(0)))

    # 1. Exact adaptive ARO value at every vertex
    adaptive: list[Fraction] = []
    for v_idx, (v, rows) in enumerate(zip(vertices, constraints_by_v, strict=True)):
        try:
            res = solve_exact_lp(
                c_y,
                A_ub=[a for a, _ in rows],
                b_ub=[rhs for _, rhs in rows],
                free_vars=list(range(n_y)),
            )
        except ExactLPError as exc:
            raise ValueError(f'ARO vertex LP error at vertex #{v_idx}: {exc}') from exc
        if res.status != 'optimal' or res.objective is None:
            raise ValueError(f'ARO vertex LP did not solve to optimality at vertex #{v_idx} ({v}): {res.status}')
        adaptive.append(res.objective)
    v_aro = max(adaptive)

    # 2. Exact full-matrix ADR LP across all vertices: y_k(v) = y0_k + sum_j Y_{k,j} * v_j
    stride = 1 + dim
    n_vars = 1 + n_y * stride  # index 0 is worst-case epigraph t
    c_adr = [Fraction(0)] * n_vars
    c_adr[0] = Fraction(1)
    A_ub_adr: list[list[Fraction]] = []
    b_ub_adr: list[Fraction] = []

    def _y_coeffs(v: tuple[Fraction, ...], weights: Sequence[Fraction]) -> list[Fraction]:
        row = [Fraction(0)] * n_vars
        for k, wk in enumerate(weights):
            if wk == 0:
                continue
            base = 1 + k * stride
            row[base] = wk
            for j in range(dim):
                row[base + 1 + j] = wk * v[j]
        return row

    for v, rows in zip(vertices, constraints_by_v, strict=True):
        ep_row = _y_coeffs(v, c_y)
        ep_row[0] = Fraction(-1)
        A_ub_adr.append(ep_row)
        b_ub_adr.append(Fraction(0))
        for a_y, rhs in rows:
            A_ub_adr.append(_y_coeffs(v, a_y))
            b_ub_adr.append(rhs)

    try:
        adr_res = solve_exact_lp(c_adr, A_ub=A_ub_adr, b_ub=b_ub_adr, free_vars=list(range(n_vars)))
    except ExactLPError as exc:
        raise ValueError(f'ADR LP error for {instance_id}: {exc}') from exc

    if adr_res.status == 'infeasible':
        witness_id = f'CE-{re.sub(r"[^A-Za-z0-9_.-]+", "-", instance_id)}'
        return FalsificationOutcome(
            survived=False,
            witness_id=witness_id,
            witness_summary=(
                f'Exact rational LP falsifier refuted {instance_id}: '
                f'ADR LP is infeasible while adaptive ARO is finite (V_ARO={v_aro}).'
            ),
            exact_rationals={
                'v_aro': str(v_aro),
                'v_adr': 'infeasible',
                'gap': 'inf',
                'lp_recomputed': 'true',
            },
            minimal_dimensions={'d': max(1, dim), 'vertices': len(vertices)},
            oracle_name='exact_rational_lp',
        )

    if adr_res.status != 'optimal' or adr_res.objective is None or adr_res.x is None:
        raise ValueError(f'ADR LP did not solve to optimality for {instance_id}: {adr_res.status}')

    v_adr = adr_res.objective
    sol = adr_res.x
    affine: list[Fraction] = []
    for v in vertices:
        cost_v = Fraction(0)
        for k, ck in enumerate(c_y):
            base = 1 + k * stride
            yk_v = sol[base] + sum((sol[base + 1 + j] * v[j] for j in range(dim)), Fraction(0))
            cost_v += ck * yk_v
        affine.append(cost_v)

    gap = v_adr - v_aro
    max_vertex_gap = max(a - b for a, b in zip(affine, adaptive, strict=True))
    if gap < 0:
        raise ValueError(
            f'inconsistent LP falsification data for {instance_id}: '
            f'V_ADR={v_adr} < V_ARO={v_aro} (gap={gap})'
        )
    if gap > 0:
        witness_id = f'CE-{re.sub(r"[^A-Za-z0-9_.-]+", "-", instance_id)}'
        return FalsificationOutcome(
            survived=False,
            witness_id=witness_id,
            witness_summary=(
                f'Exact rational LP falsifier refuted {instance_id}: '
                f'V_ADR={v_adr} > V_ARO={v_aro} (gap={gap}, max_vertex_gap={max_vertex_gap}).'
            ),
            exact_rationals={
                'v_aro': str(v_aro),
                'v_adr': str(v_adr),
                'gap': str(gap),
                'max_vertex_gap': str(max_vertex_gap),
                'lp_recomputed': 'true',
            },
            minimal_dimensions={'d': max(1, dim), 'vertices': len(vertices)},
            oracle_name='exact_rational_lp',
        )
    return FalsificationOutcome(
        survived=True,
        exact_rationals={
            'v_aro': str(v_aro),
            'v_adr': str(v_adr),
            'gap': str(gap),
            'max_vertex_gap': str(max_vertex_gap),
            'lp_recomputed': 'true',
        },
        minimal_dimensions={'d': max(1, dim), 'vertices': len(vertices)},
        oracle_name='exact_rational_lp',
    )


def run_exact_rational_falsifier(spec: Mapping[str, Any]) -> FalsificationOutcome:
    """Pure-Python exact Fraction falsifier for worst-case ARO vs ADR exactness.

    Supports both:
      1. Explicit LP formulations (``vertices``, ``c_y``, and ``A_y``/``b``/``B_v`` or
         ``constraints_per_vertex``), recomputing ``V_ARO`` and ``V_ADR`` independently
         via exact rational Two-Phase Bland Simplex (``verification.oracles.exact_lp``).
      2. Pre-evaluated vertex-wise cost vectors (``vertices``, ``adaptive_optima``,
         ``affine_costs``), evaluating worst-case equality ``V_ADR == V_ARO``.

    Zero floating-point tolerance drift: every bound is evaluated using ``fractions.Fraction``.
    Fails closed (raises ``ValueError``) if ``V_ADR < V_ARO`` (mathematically inconsistent).
    A positive per-vertex gap at a non-binding vertex does NOT refute worst-case equality.
    """
    if not isinstance(spec, Mapping):
        raise ValueError('falsification spec must be a mapping')
    if _is_lp_falsification_spec(spec):
        return _solve_exact_lp_falsification_spec(spec)

    vertices = spec.get('vertices')
    adaptive_raw = spec.get('adaptive_optima')
    affine_raw = spec.get('affine_costs')
    if (
        not isinstance(vertices, Sequence)
        or isinstance(vertices, (str, bytes))
        or not isinstance(adaptive_raw, Sequence)
        or isinstance(adaptive_raw, (str, bytes))
        or not isinstance(affine_raw, Sequence)
        or isinstance(affine_raw, (str, bytes))
        or len(vertices) == 0
        or not (len(vertices) == len(adaptive_raw) == len(affine_raw))
    ):
        raise ValueError('exact rational falsifier requires non-empty equal-length vertices, adaptive_optima, affine_costs')

    adaptive = [_parse_exact_fraction(x, field='adaptive_optima') for x in adaptive_raw]
    affine = [_parse_exact_fraction(x, field='affine_costs') for x in affine_raw]
    v_aro = max(adaptive)
    v_adr = max(affine)
    gap = v_adr - v_aro
    max_vertex_gap = max(a - b for a, b in zip(affine, adaptive, strict=True))
    instance_id = str(spec.get('instance_id') or 'exact-rational-instance').strip()
    dim = len(vertices[0]) if isinstance(vertices[0], Sequence) and not isinstance(vertices[0], (str, bytes)) else 1

    if gap < 0:
        raise ValueError(
            f'inconsistent falsification data for {instance_id}: '
            f'V_ADR={v_adr} < V_ARO={v_aro} (gap={gap})'
        )

    if gap > 0:
        witness_id = f'CE-{re.sub(r"[^A-Za-z0-9_.-]+", "-", instance_id)}'
        return FalsificationOutcome(
            survived=False,
            witness_id=witness_id,
            witness_summary=(
                f'Exact rational falsifier refuted {instance_id}: '
                f'V_ADR={v_adr} > V_ARO={v_aro} (gap={gap}, max_vertex_gap={max_vertex_gap}).'
            ),
            exact_rationals={
                'v_aro': str(v_aro),
                'v_adr': str(v_adr),
                'gap': str(gap),
                'max_vertex_gap': str(max_vertex_gap),
            },
            minimal_dimensions={'d': max(1, int(dim)), 'vertices': len(vertices)},
            oracle_name='exact_rational_lp',
        )
    return FalsificationOutcome(
        survived=True,
        exact_rationals={
            'v_aro': str(v_aro),
            'v_adr': str(v_adr),
            'gap': str(gap),
            'max_vertex_gap': str(max_vertex_gap),
        },
        minimal_dimensions={'d': max(1, int(dim)), 'vertices': len(vertices)},
        oracle_name='exact_rational_lp',
    )


_CHAR_LIT_RE = re.compile(r"'(?:\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|.)|[^'\\\n])'")
_CUSTOM_AXIOM_RE = re.compile(r'(?m)^\s*(?:(?:private|protected|local)\s+)*axiom\s+([A-Za-z_][A-Za-z0-9_.\']*)')
_AXIOMS_LIST_RE = re.compile(r'(?:depends on axioms:|nonstandard axiom dependency:[^\[]*)\s*\[([^\]]*)\]', re.IGNORECASE)
_CLASSICAL_CHOOSE_RE = re.compile(r'\bClassical\.(?:choose|epsilon|indefiniteDescription)\b')
_MEASURABLE_PROOF_RE = re.compile(
    r'\b(?:theorem|lemma)\b[\s\S]{0,240}\b(?:Measurable|BorelMeasurable|StronglyMeasurable|AEMeasurable)\b'
)


def _strip_lean_comments_and_strings(text: str) -> str:
    """Strip Lean 4 line comments, nested block comments, char/string/raw-string literals, and guillemets."""
    out: list[str] = []
    i = 0
    n = len(text)
    depth = 0
    in_string = False
    in_guillemet = False
    raw_hashes: int | None = None
    while i < n:
        ch = text[i]
        nxt = text[i + 1] if i + 1 < n else ''
        if depth > 0:
            if ch == '/' and nxt == '-':
                depth += 1
                i += 2
            elif ch == '-' and nxt == '/':
                depth -= 1
                i += 2
            elif ch == '\n':
                out.append('\n')
                i += 1
            else:
                i += 1
            continue
        if in_guillemet:
            if ch == '»':
                in_guillemet = False
                out.append('»')
                i += 1
            elif ch == '\n':
                out.append('\n')
                i += 1
            else:
                i += 1
            continue
        if raw_hashes is not None:
            closing = '"' + ('#' * raw_hashes)
            if text.startswith(closing, i):
                out.append('""')
                i += len(closing)
                raw_hashes = None
            elif ch == '\n':
                out.append('\n')
                i += 1
            else:
                i += 1
            continue
        if in_string:
            if ch == '\\' and i + 1 < n:
                if nxt == '\n':
                    out.append('\n')
                i += 2
            elif ch == '"':
                in_string = False
                out.append('"')
                i += 1
            elif ch == '\n':
                out.append('\n')
                i += 1
            else:
                i += 1
            continue
        if ch == "'" and (i == 0 or not (text[i - 1].isalnum() or text[i - 1] in "_'»")):
            m = _CHAR_LIT_RE.match(text, i)
            if m:
                out.append("''")
                i = m.end()
                continue
        if ch == '«':
            in_guillemet = True
            out.append('«')
            i += 1
            continue
        if ch == 'r' and (i == 0 or not (text[i - 1].isalnum() or text[i - 1] in "_'")):
            j = i + 1
            while j < n and text[j] == '#':
                j += 1
            if j < n and text[j] == '"':
                raw_hashes = j - (i + 1)
                i = j + 1
                continue
        if ch == '"':
            in_string = True
            out.append('"')
            i += 1
        elif ch == '/' and nxt == '-':
            depth = 1
            i += 2
        elif ch == '-' and nxt == '-':
            while i < n and text[i] != '\n':
                i += 1
        else:
            out.append(ch)
            i += 1
    return ''.join(out)


def _extract_lean_source(raw: str) -> str:
    """Strip optional markdown code fences around synthesized Lean 4 source."""
    text = raw or ''
    fence = re.search(r'```(?:lean4?|)\s*\n([\s\S]*?)```', text, re.IGNORECASE)
    if fence:
        return fence.group(1)
    return text


def audit_lean_proof_artifacts(
    lean_source: str,
    *,
    build_stdout: str = '',
    build_stderr: str = '',
    build_exit_code: int = 0,
    axiom_stdout: str = '',
    axiom_stderr: str = '',
    axiom_exit_code: int = 0,
    require_measurable_policy: bool = True,
    target_decl: str = '',
    require_kernel_receipt: bool = False,
) -> LeanAuditResult:
    """Fail-closed Lean 4 source + kernel build + axiom auditor.

    Rejects:
      - ``sorry``, ``admit``, ``sorryAx`` in stripped source or kernel diagnostics
      - custom ``axiom`` declarations or any axiom outside ``{propext, Classical.choice, Quot.sound}``
      - non-measurable ``Classical.choose`` / ``Classical.epsilon`` selector gap
      - missing ``target_decl`` declaration in source or in synthesized kernel axiom audit
      - nonzero ``lake build`` / kernel compile or ``scripts/verify_lean_axioms.sh`` exit codes
    """
    violations: list[str] = []
    axioms_observed: set[str] = set()
    clean = _strip_lean_comments_and_strings(lean_source or '')
    src_sha = _sha((lean_source or '').encode('utf-8'))
    clean_target = target_decl.strip()

    if not clean.strip():
        violations.append('empty_lean_source')
    if re.search(r'\b(?:sorry|sorryAx)\b', clean):
        violations.append('sorry_detected')
    if re.search(r'\badmit\b', clean):
        violations.append('admit_detected')
    for match in _CUSTOM_AXIOM_RE.finditer(clean):
        violations.append(f'custom_axiom_declaration:{match.group(1)}')
    if require_measurable_policy and _CLASSICAL_CHOOSE_RE.search(clean):
        if not _MEASURABLE_PROOF_RE.search(clean):
            violations.append('non_measurable_classical_choose_gap')
    if clean_target:
        short_decl = clean_target.split('.')[-1]
        if not re.search(
            rf"\b(?:theorem|lemma)\s+(?:[A-Za-z_][A-Za-z0-9_.']*\.)?{re.escape(short_decl)}(?![A-Za-z0-9_.'])",
            clean,
        ):
            violations.append(f'missing_target_declaration:{clean_target}')
    elif require_kernel_receipt:
        if not re.search(r'\b(?:theorem|lemma)\s+[A-Za-z_][A-Za-z0-9_.\']*', clean):
            violations.append('missing_theorem_declaration')

    combined_diag = '\n'.join((build_stdout, build_stderr, axiom_stdout, axiom_stderr))
    if re.search(r"\bsorryAx\b|declaration uses 'sorry'|proof placeholder", combined_diag, re.IGNORECASE):
        violations.append('sorry_in_kernel_output')
    if 'non_measurable_classical_choose' in combined_diag.lower():
        violations.append('non_measurable_classical_choose_gap')

    for m in _AXIOMS_LIST_RE.finditer(combined_diag):
        for raw_ax in m.group(1).split(','):
            ax = raw_ax.strip().strip('`"\' ')
            if not ax:
                continue
            axioms_observed.add(ax)
            if ax not in ALLOWED_LEAN_AXIOMS:
                violations.append(f'disallowed_lean_axiom:{ax}')

    if (
        ('nonstandard axiom dependency' in combined_diag.lower() or 'missing theorem:' in combined_diag.lower())
        and not any(v.startswith('disallowed_lean_axiom:') for v in violations)
    ):
        violations.append('axiom_audit_rejected')

    if build_exit_code != 0:
        violations.append(f'lake_build_failed:exit={build_exit_code}')
    if axiom_exit_code != 0:
        violations.append(f'verify_lean_axioms_failed:exit={axiom_exit_code}')

    if require_kernel_receipt and build_exit_code == 0:
        if SYNTHESIZED_COMPILE_MARKER not in build_stdout:
            violations.append('missing_synthesized_compile_receipt')
        if axiom_exit_code == 0:
            synth_block = ''
            start_idx = axiom_stdout.find(SYNTHESIZED_AUDIT_START)
            end_idx = axiom_stdout.find(SYNTHESIZED_AUDIT_END)
            if start_idx != -1 and end_idx != -1 and end_idx > start_idx:
                synth_block = axiom_stdout[start_idx + len(SYNTHESIZED_AUDIT_START) : end_idx]
            ok_match = re.search(rf'{re.escape(SYNTHESIZED_THEOREMS_MARKER)}\s*(\d+)', synth_block)
            if not ok_match or int(ok_match.group(1)) < 1:
                violations.append('missing_synthesized_axiom_receipt')
            if clean_target:
                target_receipt_re = re.compile(
                    rf"'{re.escape(clean_target)}'\s+"
                    r"(?:depends on axioms:\s*\[[^\]]*\]|does not depend on any axioms)"
                )
                if not target_receipt_re.search(synth_block):
                    violations.append(f'missing_target_axiom_receipt:{clean_target}')

    ordered_violations = tuple(dict.fromkeys(violations))
    return LeanAuditResult(
        passed=not ordered_violations,
        violations=ordered_violations,
        axioms_observed=tuple(sorted(axioms_observed)),
        source_sha256=src_sha,
    )


def _extract_json_object(text: str) -> dict[str, Any]:
    raw = text.strip()
    if raw.startswith('```'):
        lines = [line for line in raw.splitlines() if not line.strip().startswith('```')]
        raw = '\n'.join(lines).strip()
    start = raw.find('{')
    end = raw.rfind('}')
    if start == -1 or end == -1 or end <= start:
        raise ValueError('expected a JSON object in provider output')
    parsed = json.loads(raw[start : end + 1])
    if not isinstance(parsed, dict):
        raise ValueError('provider output JSON must be an object')
    return parsed


def _call_with_arity(fn: Callable, *args: Any) -> Any:
    sig = inspect.signature(fn)
    params = list(sig.parameters.values())
    if any(p.kind == inspect.Parameter.VAR_POSITIONAL for p in params):
        return fn(*args)
    positional = [
        p for p in params if p.kind in (inspect.Parameter.POSITIONAL_ONLY, inspect.Parameter.POSITIONAL_OR_KEYWORD)
    ]
    return fn(*args[: len(positional)])


def _independent_v4_origin(ctx: Attempt, author: str) -> bool:
    """Only trusted injected inputs can declare a single, non-model origin.

    A resumed run must retain that origin across the proposal, every repair
    round and the final proof. A provider call cannot be relabelled on resume.
    """
    if author not in ('human', 'deterministic'):
        return False
    artifacts = ctx.state.get('artifacts', {})
    rounds = artifacts.get('lean_rounds', [])
    if not rounds or len(rounds) != ctx.state['ledger']['rounds'].get(Stage.PROOF):
        return False
    for item in (artifacts.get('conjecture'), *rounds, artifacts.get('lean_proof')):
        if (not isinstance(item, Mapping) or item.get('author_family') != author
                or item.get('author_model') != author):
            return False
    return not any(
        event.get('role') in ('conjecture_propose', 'conjecture_refine', 'lean_proof_synthesis')
        for event in ctx.state['commands']
    )


def run_live_3family_audit_bridge(
    ctx: Attempt,
    *,
    candidate_sha: str,
    dossier_dir: Path | None,
    adapters: LiveAdapterBundle | None,
    l1_verifier: Callable[..., Mapping[str, Any]] | None,
    author_family: str = 'openai',
    repo_root: Path = REPO,
    budget_eur: float = 3.0,
) -> Outcome:
    """Bridge Stage.AUDIT directly to engine.referee_panel.RefereePanel live_3family."""
    hold = Outcome(Decision.HOLD, f'HOLD_INDEPENDENCE at {candidate_sha}')
    if not _independent_v4_origin(ctx, author_family):
        return hold
    if dossier_dir is None or not Path(dossier_dir).is_dir():
        return Outcome(Decision.HOLD, f'missing_dossier_for_live_3family_audit at {candidate_sha}')
    if adapters is None or adapters.opus is None:
        return Outcome(
            Decision.HOLD,
            f'requires live_3family adapters (google + openai + anthropic 3rd-family arbiter) at {candidate_sha}',
        )
    if l1_verifier is None:
        return Outcome(Decision.HOLD, f'missing_l1_verification_receipt at {candidate_sha}')

    l1_res = _call_with_arity(l1_verifier, ctx, candidate_sha)
    if (
        not isinstance(l1_res, Mapping)
        or l1_res.get('passed') is not True
        or str(l1_res.get('candidate_sha', '')) != candidate_sha
        or not re.fullmatch(r'[0-9a-f]{64}', str(l1_res.get('receipt_sha256', '')))
    ):
        return Outcome(Decision.HOLD, f'l1_verification_failed_or_sha_mismatch at {candidate_sha}')
    l1_receipt_sha256 = str(l1_res['receipt_sha256'])

    seats = (adapters.neon, adapters.astra, adapters.opus)
    if (not _independent_v4_origin(ctx, author_family)
            or {seat.family: seat.model for seat in seats} != REQUIRED_3FAMILY_MODELS):
        return hold
    panel_timeout = max(120.0, float(ctx.spec.timeout_sec))
    event = ctx.reserve_event('live_3family_referee_panel', tokens=min(ctx.spec.tokens, 6000))
    try:
        verdict = RefereePanel(repo_root).review(
            Path(dossier_dir),
            mode=MODE_LIVE_3FAMILY,
            budget_eur=budget_eur,
            google_client=adapters.neon.as_referee_client(timeout_sec=panel_timeout),
            openai_client=adapters.astra.as_referee_client(timeout_sec=panel_timeout),
            anthropic_client=adapters.opus.as_referee_client(timeout_sec=panel_timeout),
            google_grounded_search=True,
        )
    except (RefereeError, LiveAdapterError) as exc:
        event['status'] = 'error'
        event['error'] = redact_secrets(str(exc))
        ctx.store.save(ctx.state)
        return Outcome(Decision.HOLD, f'live_3family_audit_error: {redact_secrets(str(exc))}')

    families = sorted(r.family.strip().lower() for r in verdict.family_reviews)
    if (not _independent_v4_origin(ctx, author_family) or author_family in families
            or (verdict.decision == 'ACCEPT' and families != sorted(REQUIRED_3FAMILY_MODELS))):
        event.update(status='finished', decision='HOLD_INDEPENDENCE')
        ctx.store.save(ctx.state)
        return hold

    verdict_dict = sanitize_checkpoint_data(verdict.to_dict())
    ctx.store.write_file('referee-verdict.json', _encode(verdict_dict))
    event['status'] = 'finished'
    event['decision'] = verdict.decision
    event['mode'] = verdict.mode
    ctx.store.save(ctx.state)

    if verdict.mode != MODE_LIVE_3FAMILY or verdict.decision != 'ACCEPT':
        detail = '; '.join(verdict.blocking_issues) or 'requires all 3 distinct live families to ACCEPT'
        return Outcome(Decision.HOLD, f'live_3family_audit_{verdict.decision.lower()}: {detail}')

    l2_payload = {
        'candidate_sha': candidate_sha,
        'mode': verdict.mode,
        'decision': verdict.decision,
        'author_family': author_family,
        'reviewer_families': families,
        'family_reviews': verdict_dict['family_reviews'],
    }
    l2_receipt_sha256 = _sha(_encode(l2_payload))
    receipt = AuditReceipt(
        l1_candidate_sha=candidate_sha,
        l2_candidate_sha=candidate_sha,
        l1_receipt_sha256=l1_receipt_sha256,
        l2_receipt_sha256=l2_receipt_sha256,
        author_family=author_family,
        reviewer_family='+'.join(families),
    )
    if not receipt.matches(candidate_sha):
        return Outcome(Decision.HOLD, f'invalid_audit_receipt_parity at {candidate_sha}')

    ctx.state['audit_panel'] = sanitize_checkpoint_data(
        {
            'mode': verdict.mode,
            'decision': verdict.decision,
            'families': families,
            'independent_reviewer_families': families,
            'l1_receipt_sha256': l1_receipt_sha256,
            'l2_receipt_sha256': l2_receipt_sha256,
        }
    )
    ctx.store.save(ctx.state)
    return Outcome(
        Decision.ADVANCE,
        f'live_3family ACCEPT at {candidate_sha}; l1={l1_receipt_sha256[:12]} l2={l2_receipt_sha256[:12]}',
        receipt,
    )


def _check_clean_candidate(ctx: Attempt, repo_root: Path) -> None:
    status = ctx.run(['git', 'status', '--porcelain=v2', '--branch', '--untracked-files=normal'], cwd=repo_root)
    lines = status.stdout.splitlines()
    if f"# branch.oid {ctx.state['sha']}" not in lines or any(not line.startswith('# ') for line in lines):
        raise ValueError('candidate SHA mismatch or dirty checkout')


def build_autonomous_discovery(
    budget: BudgetSpec,
    *,
    claim_key: str,
    mode: str = 'live',
    adapters: LiveAdapterBundle | None = None,
    repo_root: Path = REPO,
    runtime_graveyard_path: Path | None = None,
    dossier_dir: Path | None = None,
    conjecture_proposer: Callable[..., Any] | None = None,
    adversarial_falsifier: Callable[..., FalsificationOutcome] | None = None,
    lean_synthesizer: Callable[..., Mapping[str, Any]] | None = None,
    lean_verifier: Callable[..., Mapping[str, Any]] | None = None,
    literature_checker: Callable[..., Mapping[str, Any]] | None = None,
    l1_verifier: Callable[..., Mapping[str, Any]] | None = None,
    audit_handler: Callable[[Attempt], Outcome] | None = None,
    check_git_clean: bool = True,
    stage_overrides: Mapping[Stage, StageSpec] | None = None,
) -> ResearchGraph:
    """Build a bounded, resumable v4 autonomous discovery graph (live Astra+Neon or offline)."""
    norm_mode = mode.strip().lower()
    if norm_mode not in {'live', 'offline'}:
        raise ValueError(f"unsupported discovery mode {mode!r}; expected 'live' or 'offline'")

    memory = GraveyardMemory(repo_root, runtime_path=runtime_graveyard_path)
    plugin = get_plugin('ogu_aro', repo_root)

    def _artifacts(ctx: Attempt) -> dict[str, Any]:
        return ctx.state.setdefault('artifacts', {})

    def intake(ctx: Attempt) -> Outcome:
        if check_git_clean:
            _check_clean_candidate(ctx, repo_root)
        _artifacts(ctx).setdefault('mode', norm_mode)
        return Outcome(
            Decision.ADVANCE,
            f'v4 autonomous discovery intake ({norm_mode}); candidate {ctx.state["sha"]}; claim {claim_key}',
        )

    def _screen_literature_novelty(
        ctx: Attempt,
        target_text: str,
        *,
        extra_context: str = '',
        artifact_file: str,
        artifact_key: str,
        token_cap: int,
        use_injected_checker: bool,
    ) -> tuple[dict[str, Any], Outcome | None]:
        if use_injected_checker and literature_checker is not None:
            report = dict(_call_with_arity(literature_checker, ctx, target_text))
        else:
            report = check_literature_novelty(target_text, repo_root=repo_root)
            if report['novel'] and extra_context.strip():
                combined_report = check_literature_novelty(
                    f'{target_text} {extra_context}', repo_root=repo_root
                )
                if not combined_report['novel']:
                    report = combined_report
            if report['novel'] and norm_mode == 'live' and adapters is not None and literature_checker is None:
                anchor_list = '\n'.join(
                    f"- {a['id']}: {a['citation']} — {a['title']}" for a in MANDATORY_LITERATURE_ANCHORS
                )
                assumptions_line = f'ASSUMPTIONS: {extra_context}\n' if extra_context.strip() else ''
                prompt = (
                    'Perform a grounded literature novelty check for the following research target.\n'
                    f'TARGET: {target_text}\n'
                    f'{assumptions_line}\n'
                    'MANDATORY CLASSIC & MODERN ANCHORS:\n'
                    f'{anchor_list}\n\n'
                    'Output a line starting with `NOVELTY_VERDICT: NOVEL` or '
                    '`NOVELTY_VERDICT: ALREADY_KNOWN` (with `MATCHED_ANCHOR: <id>` if known).'
                )
                remaining_tokens = max(0, ctx.spec.tokens - ctx.used['tokens'])
                resp = ctx.invoke_adapter(
                    adapters.neon,
                    ProviderRequest(
                        role='literature_novelty_check',
                        prompt=prompt,
                        reasoning_level=adapters.neon.reasoning_level,
                        grounded_search=True,
                        timeout_sec=min(120.0, ctx.spec.timeout_sec),
                    ),
                    cwd=repo_root,
                    tokens=min(remaining_tokens, token_cap),
                )
                verdict_match = re.search(r'(?im)^\s*NOVELTY_VERDICT\s*:\s*(NOVEL|ALREADY_KNOWN)\s*$', resp.text)
                if not verdict_match:
                    clean_partial = sanitize_checkpoint_data(report)
                    ctx.store.write_file(artifact_file, _encode(clean_partial))
                    _artifacts(ctx)[artifact_key] = clean_partial
                    ctx.store.save(ctx.state)
                    return clean_partial, Outcome(
                        Decision.HOLD, 'malformed_literature_novelty_verdict from gemini-4-neon'
                    )
                verdict_val = verdict_match.group(1).upper()
                anchor_match = re.search(r'(?im)^\s*MATCHED_ANCHOR\s*:\s*([A-Za-z0-9_.-]+)', resp.text)
                report['live_verdict'] = verdict_val
                report['live_stdout_sha256'] = resp.stdout_sha256
                if verdict_val == 'ALREADY_KNOWN':
                    report['novel'] = False
                    report['verdict'] = 'ALREADY_KNOWN'
                    if anchor_match:
                        report.setdefault('matched_anchor_ids', []).append(anchor_match.group(1))
                    report['reason'] = redact_secrets(resp.text.strip()[:300])

        clean_report = sanitize_checkpoint_data(report)
        ctx.store.write_file(artifact_file, _encode(clean_report))
        _artifacts(ctx)[artifact_key] = clean_report
        ctx.store.save(ctx.state)

        if not report.get('novel', False):
            matched = (
                ', '.join(report.get('matched_anchor_ids', []) or report.get('matched_atlas_ids', []))
                or 'prior_literature'
            )
            return clean_report, Outcome(
                Decision.DESCOPED,
                f"already_known_literature ({matched}): {report.get('reason', 'known result')}",
            )
        return clean_report, None

    def literature_pin(ctx: Attempt) -> Outcome:
        clean_report, blocked = _screen_literature_novelty(
            ctx,
            claim_key,
            artifact_file='literature-pin.json',
            artifact_key='literature_pin',
            token_cap=2500,
            use_injected_checker=True,
        )
        if blocked is not None:
            return blocked
        return Outcome(
            Decision.ADVANCE,
            f"literature_pin novel against {len(MANDATORY_LITERATURE_ANCHORS)} mandatory anchors; "
            f"digest={_sha(_encode(clean_report))[:12]}",
        )

    def falsify_first(ctx: Attempt) -> Outcome:
        priors_xml = memory.refuted_priors()
        lit_report = _artifacts(ctx).get('literature_pin', {})

        # 1. conjecture_propose
        if conjecture_proposer is not None:
            proposed = _call_with_arity(conjecture_proposer, ctx, priors_xml, lit_report)
            candidate = (
                proposed if isinstance(proposed, ConjectureCandidate) else ConjectureCandidate.from_dict(proposed)
            )
        elif norm_mode == 'live' and adapters is not None:
            prompt = (
                'Propose ONE non-trivial high-dimensional conjecture candidate (d >= 20, parametric) '
                'as a strict JSON object with keys: conjecture_id, statement, taxonomy, assumptions, '
                'dimension_regime, tested_dimension, is_parametric, parameter_quantification, '
                'structure_class, claims_scalability, lean_target_decl, lean_module, '
                'and optional exact LP falsification_spec ({instance_id, vertices, c_y, A_y, b, B_v}).\n\n'
                f'TARGET: {claim_key}\n\n{priors_xml}\n'
            )
            resp = ctx.invoke_adapter(
                adapters.astra,
                ProviderRequest(
                    role='conjecture_propose',
                    prompt=prompt,
                    reasoning_level=adapters.astra.reasoning_level,
                    timeout_sec=min(120.0, ctx.spec.timeout_sec),
                ),
                cwd=repo_root,
                tokens=min(ctx.spec.tokens, 2500),
                compactions=min(ctx.spec.compactions, 1),
            )
            parsed = _extract_json_object(resp.text)
            parsed.update(author_family=adapters.astra.family, author_model=adapters.astra.model)
            candidate = ConjectureCandidate.from_dict(parsed)
        else:
            candidate = ConjectureCandidate(
                conjecture_id=claim_key,
                statement=f'Parametric scoped candidate for {claim_key} across d >= 20.',
                taxonomy='exact_reformulation',
                assumptions=('box_uncertainty', 'fixed_recourse'),
                dimension_regime='d >= 20, T >= 10',
                tested_dimension=20,
                is_parametric=True,
                parameter_quantification='for all d >= 20 and T >= 10',
                claims_scalability=True,
            )

        # 2. Pre-screen against GraveyardMemory, Literature Novelty (anchors + Atlas + Neon),
        #    GraveyardBank, and Anti-Toy Gate BEFORE spending falsification or proof budget.
        existing_prior = memory.match_prior(candidate.conjecture_id) or memory.match_prior(candidate.statement)
        if existing_prior is not None and existing_prior.get('status') == 'refuted':
            return Outcome(Decision.REFUTED, f"{existing_prior['id']}: {existing_prior['witness']}")

        _, lit_blocked = _screen_literature_novelty(
            ctx,
            candidate.statement,
            extra_context=', '.join(candidate.assumptions),
            artifact_file='candidate-literature-pin.json',
            artifact_key='candidate_literature_pin',
            token_cap=1500,
            use_injected_checker=False,
        )
        if lit_blocked is not None:
            return lit_blocked

        bank = GraveyardBank(repo_root)
        screen = bank.screen_conjecture(
            {'statement': candidate.statement, 'assumptions': list(candidate.assumptions)}
        )
        if screen.killed:
            wit_id = f'CE-{candidate.conjecture_id}'
            matched_ids = ','.join(hit.witness_id for hit in screen.matched_witnesses)
            matched_reasons = '; '.join(f'{hit.witness_id}: {hit.reason}' for hit in screen.matched_witnesses)
            summary = f'Killed by Graveyard obstruction(s) {matched_ids}: {matched_reasons}'
            memory.record_counterexample(
                wit_id,
                claim=candidate.statement,
                witness=summary,
                aliases=(candidate.conjecture_id,),
            )
            ctx.store.write_file('refuted-priors.xml', memory.refuted_priors().encode('utf-8'))
            return Outcome(Decision.REFUTED, f'{wit_id}: {summary}')

        anti_toy = evaluate_anti_toy(candidate.to_anti_toy_claim())
        if not anti_toy.passed:
            return Outcome(
                Decision.DESCOPED,
                f"anti_toy_gate_rejected ({anti_toy.classification}): {','.join(anti_toy.reasons)}",
            )

        # 3. Adversarial exact-rational / LP falsification BEFORE spending proof budget.
        #    Only LP-formulated specs are evaluated directly (solving ARO & ADR via solve_exact_lp);
        #    unverified LLM-claimed cost arrays without LP matrices are NEVER trusted.
        if adversarial_falsifier is not None:
            falsification = _call_with_arity(adversarial_falsifier, ctx, candidate)
        elif _is_lp_falsification_spec(candidate.falsification_spec):
            falsification = run_exact_rational_falsifier(candidate.falsification_spec)
            if falsification.survived:
                controls = plugin.run_falsifiers(ctx.run)
                if controls.get('status') != 'controls_reproduced':
                    return Outcome(Decision.HOLD, 'ogu_aro_t1_t7_controls_not_reproduced')
        else:
            controls = plugin.run_falsifiers(ctx.run)
            falsification = FalsificationOutcome(
                survived=(controls.get('status') == 'controls_reproduced'),
                oracle_name='ogu_aro_t1_t7_battery',
            )

        if not falsification.survived:
            wit_id = falsification.witness_id or f'CE-{candidate.conjecture_id}'
            wit_summary = falsification.witness_summary or 'Refuted by exact-rational/LP falsifier.'
            persisted = memory.record_counterexample(
                wit_id,
                claim=candidate.statement,
                witness=wit_summary,
                evidence=falsification.evidence_paths,
                aliases=(candidate.conjecture_id,),
                minimal_dimensions=falsification.minimal_dimensions,
                instance=falsification.exact_rationals or None,
            )
            ctx.store.write_file('counterexample.json', _encode(sanitize_checkpoint_data(persisted)))
            ctx.store.write_file('refuted-priors.xml', memory.refuted_priors().encode('utf-8'))
            _artifacts(ctx)['counterexample'] = sanitize_checkpoint_data(persisted)
            ctx.store.save(ctx.state)
            return Outcome(Decision.REFUTED, f'{wit_id}: {wit_summary}')

        cand_dict = candidate.to_dict()
        ctx.store.write_file('candidate-conjecture.json', _encode(cand_dict))
        _artifacts(ctx)['conjecture'] = cand_dict
        _artifacts(ctx)['falsification'] = falsification.to_dict()
        ctx.store.save(ctx.state)
        return Outcome(
            Decision.ADVANCE,
            f"conjecture {candidate.conjecture_id} survived {falsification.oracle_name}; "
            f"tested_d={candidate.tested_dimension}",
        )

    def conjecture_refine(ctx: Attempt) -> Outcome:
        ctx.store.write_file('refuted-priors.xml', ctx.priors.encode('utf-8'))
        cand_dict = _artifacts(ctx).get('conjecture')
        if isinstance(cand_dict, Mapping):
            prior_stmt = memory.match_prior(str(cand_dict.get('statement', '')))
            if prior_stmt and prior_stmt.get('status') == 'refuted':
                return Outcome(Decision.REFUTED, f"{prior_stmt['id']}: {prior_stmt['witness']}")
            if norm_mode == 'live' and adapters is not None:
                resp = ctx.invoke_adapter(
                    adapters.neon,
                    ProviderRequest(
                        role='formalist_audit',
                        prompt=(
                            'Hostile mathematical formalist pre-check of conjecture before Lean synthesis.\n'
                            f"CONJECTURE: {cand_dict.get('statement')}\n"
                            f"ASSUMPTIONS: {cand_dict.get('assumptions')}\n"
                            f'{ctx.priors}\n'
                            'Emit P0/P1 findings if unsound, or NO FINDINGS if ready for Lean 4 formalization.'
                        ),
                        reasoning_level=adapters.neon.reasoning_level,
                        timeout_sec=min(60.0, ctx.spec.timeout_sec),
                    ),
                    cwd=repo_root,
                    tokens=min(ctx.spec.tokens, 2500),
                    compactions=min(ctx.spec.compactions, 1),
                )
                if re.search(r'(?m)^\s*P[01]\s+[A-Za-z0-9_.-]+\s*:', resp.text):
                    return Outcome(
                        Decision.HOLD,
                        f'formalist_precheck_blocked: {redact_secrets(resp.text.strip()[:240])}',
                    )
        return Outcome(
            Decision.ADVANCE,
            'refined conjecture with fresh <refuted_priors>; sha256=' + _sha(ctx.priors.encode('utf-8'))[:16],
        )

    def lean_prover_loop(ctx: Attempt) -> Outcome:
        round_num = int(ctx.state['ledger']['rounds'][Stage.PROOF])
        rounds_log: list[dict[str, Any]] = _artifacts(ctx).setdefault('lean_rounds', [])
        prior_errors = [err for entry in rounds_log for err in entry.get('violations', [])][-8:]
        cand_dict = _artifacts(ctx).get('conjecture', {})

        if lean_synthesizer is not None:
            synth = dict(_call_with_arity(lean_synthesizer, ctx, cand_dict, round_num, prior_errors))
            proof_author = sanitize_checkpoint_data({
                'author_family': synth.get('author_family'),
                'author_model': synth.get('author_model'),
            })
            lean_source = str(synth.get('lean_source', ''))
            target = str(synth.get('target', cand_dict.get('lean_module', 'AroProofs.Inventory')))
            target_decl = str(synth.get('lean_target_decl', cand_dict.get('lean_target_decl', ''))).strip()
        elif norm_mode == 'live' and adapters is not None:
            proof_author = {'author_family': adapters.astra.family, 'author_model': adapters.astra.model}
            feedback = '\n'.join(f'- {e}' for e in prior_errors) if prior_errors else 'none (first round)'
            target = str(cand_dict.get('lean_module', 'AroProofs.Inventory'))
            target_decl = str(cand_dict.get('lean_target_decl', '')).strip()
            target_line = f'TARGET DECLARATION: {target_decl}\n' if target_decl else ''
            prompt = (
                f'Synthesize Lean 4 proof (round {round_num}/{budget.max_rounds_per_stage}). '
                'Strict rules: ZERO sorry, ZERO admit, ZERO custom axioms, ZERO native_decide, '
                'ZERO non-measurable Classical.choose.\n'
                f"CONJECTURE: {cand_dict.get('statement', claim_key)}\n"
                f'{target_line}'
                f'PRIOR ROUND ERRORS (COMPACTED):\n{feedback}\n'
            )
            resp = ctx.invoke_adapter(
                adapters.astra,
                ProviderRequest(
                    role='lean_proof_synthesis',
                    prompt=prompt,
                    reasoning_level=adapters.astra.reasoning_level,
                    timeout_sec=min(120.0, ctx.spec.timeout_sec),
                ),
                cwd=repo_root,
                tokens=min(ctx.spec.tokens, 2000),
                compactions=min(ctx.spec.compactions, 1),
            )
            lean_source = _extract_lean_source(resp.text)
        else:
            raise ValueError('lean_prover_loop requires a live Astra adapter or injected lean_synthesizer')

        ctx.store.write_file(f'lean-round-{round_num}.lean', lean_source.encode('utf-8'))

        # Static audit runs immediately (fail-closed before wasting kernel time if broken,
        # while still requiring genuine kernel verification when static checks pass).
        static_audit = audit_lean_proof_artifacts(
            lean_source,
            target_decl=target_decl,
            require_kernel_receipt=False,
        )
        if not static_audit.passed:
            rounds_log.append(
                {
                    **proof_author,
                    'round': round_num,
                    'passed': False,
                    'violations': list(static_audit.violations),
                    'source_sha256': static_audit.source_sha256,
                    'target': target,
                    'target_decl': target_decl,
                }
            )
            ctx.store.save(ctx.state)
            return Outcome(
                Decision.RETRY,
                f"lean_round_{round_num}_rejected: {','.join(static_audit.violations)}",
            )

        if lean_verifier is not None:
            ver = dict(_call_with_arity(lean_verifier, ctx, lean_source, target, target_decl))
            build_stdout = str(ver.get('build_stdout', ''))
            build_stderr = str(ver.get('build_stderr', ''))
            build_exit = int(ver.get('build_exit_code', 0))
            axiom_stdout = str(ver.get('axiom_stdout', ''))
            axiom_stderr = str(ver.get('axiom_stderr', ''))
            axiom_exit = int(ver.get('axiom_exit_code', 0))
            require_kernel_receipt = False
        else:
            lean_dir = repo_root / 'verification' / 'lean'
            stage_dir = persistent_path(ctx.store.directory / 'scratch' / f'lean_round_{round_num}')
            stage_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
            mod_name = f'SynthesizedRound{round_num}'
            staged_file = stage_dir / f'{mod_name}.lean'
            staged_file.write_text(lean_source, encoding='utf-8')
            compile_argv = [
                sys.executable,
                '-B',
                '-m',
                'engine.lean_verifier',
                'compile',
                '--lean-dir',
                str(lean_dir),
                '--stage-dir',
                str(stage_dir),
                '--module-name',
                mod_name,
                '--source-file',
                str(staged_file),
                '--build-target',
                target,
            ]
            try:
                build_res = ctx.run(compile_argv, cwd=repo_root)
                build_stdout, build_stderr, build_exit = build_res.stdout, build_res.stderr, build_res.returncode
            except subprocess.CalledProcessError as exc:
                build_stdout = exc.stdout or ''
                build_stderr = exc.stderr or ''
                build_exit = exc.returncode

            if build_exit == 0:
                audit_argv = [
                    sys.executable,
                    '-B',
                    '-m',
                    'engine.lean_verifier',
                    'audit-axioms',
                    '--lean-dir',
                    str(lean_dir),
                    '--stage-dir',
                    str(stage_dir),
                    '--module-name',
                    mod_name,
                    '--verify-baseline-script',
                    str(repo_root / 'scripts' / 'verify_lean_axioms.sh'),
                    '--repo-root',
                    str(repo_root),
                ]
                if target_decl:
                    audit_argv.extend(['--target-decl', target_decl])
                try:
                    ax_res = ctx.run(audit_argv, cwd=repo_root)
                    axiom_stdout, axiom_stderr, axiom_exit = ax_res.stdout, ax_res.stderr, ax_res.returncode
                except subprocess.CalledProcessError as exc:
                    axiom_stdout = exc.stdout or ''
                    axiom_stderr = exc.stderr or ''
                    axiom_exit = exc.returncode
            else:
                axiom_stdout, axiom_stderr, axiom_exit = '', '', 0
            require_kernel_receipt = True

        full_audit = audit_lean_proof_artifacts(
            lean_source,
            build_stdout=build_stdout,
            build_stderr=build_stderr,
            build_exit_code=build_exit,
            axiom_stdout=axiom_stdout,
            axiom_stderr=axiom_stderr,
            axiom_exit_code=axiom_exit,
            target_decl=target_decl,
            require_kernel_receipt=require_kernel_receipt,
        )
        violations = list(full_audit.violations)

        # In live mode, verify Lean-vs-LaTeX semantic parity using gemini-4-neon
        if full_audit.passed and norm_mode == 'live' and adapters is not None:
            parity_resp = ctx.invoke_adapter(
                adapters.neon,
                ProviderRequest(
                    role='lean_latex_parity',
                    prompt=(
                        'Verify strict Lean-vs-LaTeX semantic parity (quantifiers, chronology, hypotheses, signs).\n'
                        f"CONJECTURE: {cand_dict.get('statement', claim_key)}\n"
                        f'LEAN SOURCE:\n{lean_source}\n'
                        'Output `PARITY_VERDICT: ALIGNED` or `PARITY_VERDICT: MISMATCH` with explanation.'
                    ),
                    reasoning_level=adapters.neon.reasoning_level,
                    timeout_sec=min(120.0, ctx.spec.timeout_sec),
                ),
                cwd=repo_root,
                tokens=min(ctx.spec.tokens - ctx.used['tokens'], 1000),
            )
            if not re.search(r'(?im)^\s*PARITY_VERDICT\s*:\s*ALIGNED\s*$', parity_resp.text):
                violations.append('lean_latex_parity_mismatch')

        passed = not violations
        round_record = {
            **proof_author,
            'round': round_num,
            'passed': passed,
            'violations': violations,
            'axioms_observed': list(full_audit.axioms_observed),
            'source_sha256': full_audit.source_sha256,
            'target': target,
            'target_decl': target_decl,
        }
        rounds_log.append(round_record)
        ctx.store.save(ctx.state)

        if not passed:
            return Outcome(Decision.RETRY, f"lean_round_{round_num}_rejected: {','.join(violations)}")

        ctx.store.write_file('lean-proof-receipt.json', _encode(round_record))
        _artifacts(ctx)['lean_proof'] = round_record
        ctx.store.save(ctx.state)
        return Outcome(
            Decision.ADVANCE,
            f"lean_prover_loop passed on round {round_num}; source_sha256={full_audit.source_sha256[:12]}",
        )

    def cross_family_audit(ctx: Attempt) -> Outcome:
        if norm_mode != 'live':
            if audit_handler is not None:
                return audit_handler(ctx)
            return Outcome(
                Decision.HOLD,
                f"requires live_3family cross-family audit at {ctx.state['sha']}",
            )
        cand_dict = _artifacts(ctx).get('conjecture', {})
        author_family = str(cand_dict.get('author_family', 'openai'))
        if audit_handler is not None:
            hold = Outcome(Decision.HOLD, f"HOLD_INDEPENDENCE at {ctx.state['sha']}")
            if not _independent_v4_origin(ctx, author_family):
                return hold
            result = audit_handler(ctx)
            if result.decision == Decision.ADVANCE and (
                not _independent_v4_origin(ctx, author_family) or not result.audit
                or result.audit.author_family != author_family
                or result.audit.reviewer_family != '+'.join(sorted(REQUIRED_3FAMILY_MODELS))
            ):
                return hold
            return result
        return run_live_3family_audit_bridge(
            ctx,
            candidate_sha=ctx.state['sha'],
            dossier_dir=dossier_dir,
            adapters=adapters,
            l1_verifier=l1_verifier,
            author_family=author_family,
            repo_root=repo_root,
        )

    def study_guide(ctx: Attempt) -> Outcome:
        text = plugin.export_study_brief().encode('utf-8')
        ctx.store.write_file('study.md', text)
        return Outcome(Decision.ADVANCE, 'study.md sha256=' + _sha(text))

    # Resource envelope fitting inside default BudgetSpec() even under a 4-round lean_proof run:
    #   calls: 1 + 2 + 6 + 1 + 4*4 + 4 + 1 = 31 <= 32
    #   tokens: 0 + 2500 + 4000 + 2500 + 4*3000 + 6000 + 0 = 27000 <= 32000
    #   compactions: 0 + 0 + 1 + 1 + 4*1 + 0 + 0 = 6 <= 6
    default_specs = (
        StageSpec(Stage.INTAKE, timeout_sec=10, calls=1, tokens=0, compactions=0, replay_safe=True),
        StageSpec(Stage.LITERATURE, timeout_sec=120, calls=2, tokens=2500, compactions=0, replay_safe=True),
        StageSpec(Stage.FALSIFY, timeout_sec=120, calls=6, tokens=4000, compactions=1, replay_safe=True),
        StageSpec(Stage.REFINE, timeout_sec=60, calls=1, tokens=2500, compactions=1, replay_safe=True),
        StageSpec(Stage.PROOF, timeout_sec=120, calls=4, tokens=3000, compactions=1, replay_safe=True),
        StageSpec(Stage.AUDIT, timeout_sec=120, calls=4, tokens=6000, compactions=0, replay_safe=False),
        StageSpec(Stage.GUIDE, timeout_sec=30, calls=1, tokens=0, compactions=0, replay_safe=True),
    )
    overrides = dict(stage_overrides or {})
    plan = [overrides.get(spec.stage, spec) for spec in default_specs]

    handlers = {
        Stage.INTAKE: intake,
        Stage.LITERATURE: literature_pin,
        Stage.FALSIFY: falsify_first,
        Stage.REFINE: conjecture_refine,
        Stage.PROOF: lean_prover_loop,
        Stage.AUDIT: cross_family_audit,
        Stage.GUIDE: study_guide,
    }
    # Earlier live checkpoints could already be past a self-graded audit.
    recipe_version = 'v4.1' if norm_mode == 'live' else 'v4'
    return ResearchGraph(
        plan,
        handlers,
        budget,
        recipe=f'ogu_aro:autonomous-discovery-{norm_mode}:{recipe_version}',
        priors=memory.refuted_priors,
        claim_key=claim_key,
        lookup=memory.match_prior,
    )


def main(argv: Sequence[str] | None = None) -> int:
    """Unified CLI entrypoint for offline OPR-02 replay and live Astra+Neon discovery."""
    from engine.v4_replay import build_replay

    ap = argparse.ArgumentParser(description='Autoresearcher v4 resumable discovery & replay runner.')
    ap.add_argument('--mode', choices=('replay', 'live'), default='replay',
                    help='Execution mode: deterministic offline OPR-02 replay or live Astra+Neon discovery')
    ap.add_argument('--run-id', required=True, help='unique local receipt ID for an existing card')
    ap.add_argument('--sha', required=True, help='full clean candidate commit (also required on resume)')
    ap.add_argument('--claim-key', default='terminal_buffer_exact')
    ap.add_argument('--resume', action='store_true')
    ap.add_argument('--preflight', action='store_true', help='print the estimate without running any stages')
    ap.add_argument('--dossier', default=None, help='dossier directory for live_3family cross-family audit')
    ap.add_argument('--neon-backend', choices=('agy', 'gemini_api'), default='agy',
                    help='Google gemini-4-neon transport backend in --mode live')
    ap.add_argument('--neon-effort', choices=('high', 'xhigh'), default='high',
                    help='Google gemini-4-neon reasoning effort in --mode live')
    args = ap.parse_args(argv)
    try:
        if args.mode == 'replay':
            graph = build_replay(BudgetSpec(), args.claim_key)
        else:
            store_preview = DurableRunStore(args.run_id)
            bundle = LiveAdapterBundle(
                astra=PiAstraAdapter(),
                neon=NeonAdapter(backend=args.neon_backend, reasoning_level=args.neon_effort),
                opus=OpusArbiterAdapter(),
            )
            graph = build_autonomous_discovery(
                BudgetSpec(),
                claim_key=args.claim_key,
                mode='live',
                adapters=bundle,
                runtime_graveyard_path=store_preview.directory / 'graveyard_runtime.json',
                dossier_dir=Path(args.dossier) if args.dossier else None,
            )
        if args.preflight:
            print(json.dumps(graph.estimate, sort_keys=True))
            return 0
        store = DurableRunStore(args.run_id)
        state = graph.execute(store, args.sha, resume=args.resume)
        print(json.dumps({k: state[k] for k in ('stage', 'sha', 'ledger')}, sort_keys=True))
        print(f"{state['history'][-1]['reason']}\nCheckpoint: {store.path}")
        ok_stages = (Stage.READY, Stage.REFUTED) if args.mode == 'replay' else (Stage.READY, Stage.REFUTED, Stage.DESCOPED)
        return 0 if state['stage'] in ok_stages else 2
    except (ValueError, OSError, KeyError, LiveAdapterError) as exc:
        ap.exit(2, f'v4: {redact_secrets(str(exc))}\n')


if __name__ == '__main__':
    raise SystemExit(main())

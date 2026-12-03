"""Local v4 execution kernel. Stages are trusted code, not a sandbox or a queue.

An attempt is charged *before* it starts. A crash never refunds a call or a
round. Only explicitly replay-safe handlers can be retried after interruption.
Run `python -m engine.workflow_graph --help` for the offline replay driver.
"""
from __future__ import annotations

import contextlib
import dataclasses
import enum
import fcntl
import hashlib
import json
import math
import os
import re
import selectors
import signal
import subprocess
import tempfile
import time
from collections.abc import Callable, Mapping, Sequence
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
STATE = Path.home() / '.local/state/autoresearcher'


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
    path = path.expanduser().resolve()
    if path.is_relative_to('/tmp') or not any(path.is_relative_to(p.resolve()) for p in (STATE, REPO)):
        raise ValueError('state must be under the repository or ~/.local/state/autoresearcher, never /tmp')
    return path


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
    """Receipt *references*, supplied only by a trusted Board audit handler.

    The controller authenticates the L1 pass and independent L2 ACCEPT first.
    Hash and SHA checks here bind that handoff; they are not authentication.
    """
    l1_candidate_sha: str
    l2_candidate_sha: str
    l1_receipt_sha256: str
    l2_receipt_sha256: str
    author_family: str
    reviewer_family: str

    def matches(self, sha):
        return (self.l1_candidate_sha == self.l2_candidate_sha == sha and
                all(re.fullmatch('[0-9a-f]{64}', d) for d in
                    (self.l1_receipt_sha256, self.l2_receipt_sha256)) and
                self.l1_receipt_sha256 != self.l2_receipt_sha256 and
                all(s.strip() for s in (self.author_family, self.reviewer_family)) and
                self.author_family.strip().casefold() != self.reviewer_family.strip().casefold())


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

    def run(self, argv, *, cwd: Path, tokens: int = 0, compactions: int = 0, cloud_cu: float = 0):
        """Debit an operation against this attempt's prepaid allowance before launch.

        Local checkers cost zero provider units. A trusted provider adapter must
        request its *maximum*, not an optimistic estimate, and cap the provider
        call accordingly. There is no provider adapter in the offline recipe.
        """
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
        event = {'stage': self.spec.stage, 'round': ledger['rounds'][self.spec.stage],
                 'argv': list(argv), 'status': 'reserved', 'cost': cost}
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

    Handlers must use Attempt.run for external work; use bounded local data for
    in-process bookkeeping. A nonzero checker is a hold, never a refutation.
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
                state['history'].append({'from': state['stage'], 'to': dest, 'reason': reason,
                                         'sha': candidate_sha, 'time': time.time(),
                                         'evidence_sha256': _sha(evidence.encode()),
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
                    transition(stage, f'hold: {type(exc).__name__}: {exc}')
                    break
                dest = {Decision.ADVANCE: NEXT[stage], Decision.HOLD: stage, Decision.RETRY: stage,
                        Decision.REFUTED: Stage.REFUTED, Decision.DESCOPED: Stage.DESCOPED}[result.decision]
                transition(dest, f'{result.decision.value}: {result.evidence}', result.evidence)
                if result.decision == Decision.HOLD:
                    break
            return state


if __name__ == '__main__':
    from engine.v4_replay import main
    raise SystemExit(main())

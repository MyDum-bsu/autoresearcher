"""Domain hooks for the durable runtime. Plugins do not spawn processes.

The runtime supplies a bounded, offline runner with a persistent TMPDIR, records
command receipts, and decides stage transitions. Checks report evidence for the
specified domain bundle only; they do not attest a claim or review a new one.
"""

from __future__ import annotations

from abc import ABC, abstractmethod
from importlib import import_module
from pathlib import Path
from typing import Any, ClassVar, Protocol


class CommandOutput(Protocol):
    @property
    def returncode(self) -> int: ...

    @property
    def stdout(self) -> bytes | str: ...


class CommandRunner(Protocol):
    def __call__(self, argv: list[str], *, cwd: Path) -> CommandOutput: ...


def checked_stdout(run: CommandRunner, argv: list[str], *, cwd: Path) -> str:
    """Require an actual successful exit; propagate runtime errors/timeouts unchanged."""
    receipt = run(argv, cwd=cwd)
    if receipt.returncode != 0:
        raise RuntimeError(f"{argv!r} exited with {receipt.returncode} in {cwd}")
    stdout = receipt.stdout
    return stdout.decode("utf-8") if isinstance(stdout, bytes) else stdout


class DomainPlugin(ABC):
    name: ClassVar[str]
    problem_families: ClassVar[tuple[str, ...]]

    def __init__(self, repo_root: Path | None = None):
        self.repo_root = (repo_root or Path(__file__).resolve().parents[1]).resolve()

    @abstractmethod
    def run_falsifiers(self, run: CommandRunner) -> dict[str, Any]:
        """Replay registered controls, raising on missing evidence or failure."""

    @abstractmethod
    def run_formal_verifier(self, run: CommandRunner) -> dict[str, Any]:
        """Check the specified bundle, not arbitrary claims in a problem family."""

    @abstractmethod
    def extract_witnesses(self) -> list[dict[str, Any]]:
        """Return sourced witness descriptions, not claims of a fresh replay."""

    @abstractmethod
    def export_study_brief(self) -> str:
        """Return local Markdown. Export is not a verification stage."""


class ContractOnlyPlugin(DomainPlugin):
    """Starter domains must never advance by treating an absent checker as success."""

    contract: ClassVar[str]

    def run_falsifiers(self, run: CommandRunner) -> dict[str, Any]:
        raise NotImplementedError(f"{self.name}: no pinned local falsifier; {self.contract}")

    def run_formal_verifier(self, run: CommandRunner) -> dict[str, Any]:
        raise NotImplementedError(f"{self.name}: no pinned local verifier; {self.contract}")

    def extract_witnesses(self) -> list[dict[str, Any]]:
        return []  # No evidence in this checkout. Do not import a sibling worktree.

    def export_study_brief(self) -> str:
        return f"# {self.name}: starter contract\n\n{self.contract}\n\nNo local verified bundle.\n"


_DOMAINS = {
    "ogu_aro": "OguAroPlugin",
    "rlvr_verifiers": "RlvrVerifiersPlugin",
    "discrete_search": "DiscreteSearchPlugin",
}


def get_plugin(name: str, repo_root: Path | None = None) -> DomainPlugin:
    """Load only registered local adapters; no module paths from study inputs."""
    if name not in _DOMAINS:
        raise ValueError(f"unknown domain {name!r}; expected one of {tuple(_DOMAINS)}")
    module = import_module(f"domains.{name}.plugin")
    return getattr(module, _DOMAINS[name])(repo_root)

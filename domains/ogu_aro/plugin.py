"""Local OPR-02 checks. A successful replay concerns the archived controls only."""

from __future__ import annotations

import json
import re
import sys
from typing import Any

from domains.ogu_aro import OguAroDomainAdapter
from engine.domain_spec import CommandRunner, DomainPlugin, checked_stdout
from engine.graveyard_memory import GraveyardMemory
from engine.study_guide_exporter import export_opr02


class OguAroPlugin(DomainPlugin):
    name = "ogu_aro"
    problem_families = (
        "tier1_ogu_aro_bridge",
        "tier2a_closure_scheduling",
        "tier2b_causal_adr_lifting",
        "tier3_frontier_nonrectangular",
    )

    def run_falsifiers(self, run: CommandRunner) -> dict[str, Any]:
        """Four bounded calls: registry and exact T1–T7, normal and optimized."""
        registry = OguAroDomainAdapter(self.repo_root).list_graveyard_witnesses()
        py = [sys.executable, "-B"]  # keep the runtime's venv, including for -O

        def paired(module: str, *args: str) -> str:
            cmd = ["-m", module, *args]
            normal = checked_stdout(run, [*py, *cmd], cwd=self.repo_root)
            optimized = checked_stdout(run, [*py, "-O", *cmd], cwd=self.repo_root)
            if not normal.strip() or normal != optimized:
                raise ValueError(f"missing or nonidentical replay evidence: {module}")
            return normal

        replay = paired("domains.ogu_aro.graveyard_witnesses.replay")
        hashes = {}
        for line in replay.splitlines():
            key, digest = line.split()
            if key in hashes or not re.fullmatch(r"[0-9a-f]{64}", digest):
                raise ValueError(f"invalid witness receipt: {key}")
            hashes[key] = digest
        if set(hashes) != {row["id"] for row in registry}:
            raise ValueError("incomplete Graveyard replay")
        battery = json.loads(paired("verification.falsifiers.battery_t1_t7", "--json"))
        cases = battery["cases"]
        if (
            battery["status"] != "ok"
            or [r["case_id"] for r in cases] != [f"T{i}" for i in range(1, 8)]
            or not all(r["passed"] is True for r in cases)
        ):
            raise ValueError("incomplete or failed T1-T7 battery")
        return {"status": "controls_reproduced", "cases": cases, "witness_sha256": hashes}

    def run_formal_verifier(self, run: CommandRunner) -> dict[str, Any]:
        # Source the check under the runtime's single process-group deadline rather
        # than launch the standalone demo's nested timeout or its unrelated pytest step.
        output = checked_stdout(
            run,
            ["bash", "-c", "source scripts/verify_lean_axioms.sh && verify_lean_axioms"],
            cwd=self.repo_root,
        )
        if "55/55 named theorems" not in output:
            raise ValueError("missing OPR-02 Lean axiom audit receipt")
        return {"status": "local_kernel_check", "bundle": "OPR-02", "declarations_checked": 55}

    def extract_witnesses(self) -> list[dict[str, Any]]:
        nodes = GraveyardMemory(self.repo_root).frontier_graph()["nodes"]
        return [row for row in nodes.values() if "witness" in row]

    def export_study_brief(self) -> str:
        return export_opr02(self.repo_root)

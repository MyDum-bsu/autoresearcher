"""End-to-end Autoresearcher v3 Stage 0-6 wiring.

The orchestrator wires real modules in sequence and never fabricates scientific
acceptance. On a bare problem spec it produces a machinery dossier whose draft
theorem inventory correctly causes the referee panel to reject the dossier;
only externally supplied proved evidence can change that verdict.
"""

from __future__ import annotations

import argparse
import dataclasses
import json
import shutil
import sys
from pathlib import Path
from typing import Any

from engine.anti_toy_gate import evaluate_anti_toy
from engine.certificates import verify_certificate
from engine.dossier_builder import validate_dossier
from engine.hypothesis_tree import HypothesisTree
from engine.lit_cartographer import run_cartography
from engine.memory.graveyard import GraveyardBank
from engine.phase_sweep import run_phase_sweep
from engine.referee_panel import RefereePanel, RefereeVerdict
from engine.spec_schema import ProblemSpec, load_problem_spec


class OrchestratorError(RuntimeError):
    """Raised when pipeline wiring cannot complete."""


@dataclasses.dataclass(frozen=True)
class OrchestrationResult:
    spec_id: str
    out_dir: Path
    dossier_dir: Path
    stage_order: tuple[str, ...]
    referee_verdict: RefereeVerdict
    dossier_valid: bool
    dossier_violations: tuple[str, ...]
    report_path: Path

    def to_dict(self) -> dict[str, Any]:
        return {
            "spec_id": self.spec_id,
            "out_dir": self.out_dir.name,
            "dossier_dir": self.dossier_dir.name,
            "stage_order": list(self.stage_order),
            "referee_verdict": self.referee_verdict.to_dict(),
            "dossier_valid": self.dossier_valid,
            "dossier_violations": list(self.dossier_violations),
            "report_path": self.report_path.name,
        }


def _write_json(path: Path, payload: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(f".{path.name}.tmp")
    if dataclasses.is_dataclass(payload):
        payload = dataclasses.asdict(payload)
    def clean(value: Any) -> Any:
        if isinstance(value, dict):
            return {str(k): clean(v) for k, v in value.items()}
        if isinstance(value, (list, tuple)):
            return [clean(v) for v in value]
        if isinstance(value, Path):
            return value.name
        return value
    tmp.write_text(json.dumps(clean(payload), indent=2, sort_keys=True, ensure_ascii=False) + "\n", encoding="utf-8")
    tmp.replace(path)


def _fraction_text(value: Any) -> str:
    return str(value.numerator) if getattr(value, "denominator", 1) == 1 else f"{value.numerator}/{value.denominator}"


def _model_assumptions(spec: ProblemSpec) -> tuple[str, ...]:
    return tuple(f"model_family.{key}" for key in sorted(spec.model_family))


def _build_hypothesis_stage(spec: ProblemSpec, repo_root: Path, out_dir: Path) -> tuple[HypothesisTree, list[dict[str, Any]]]:
    tree = HypothesisTree(GraveyardBank(repo_root))
    claims: list[dict[str, Any]] = []
    assumptions = _model_assumptions(spec)
    for index, target in enumerate(spec.central_question.get("targets", []), start=1):
        node_id = f"H{index}"
        node = tree.propose(
            node_id,
            str(target),
            assumptions=assumptions,
            taxonomy_tag=spec.result_taxonomy[0],
        )
        for assumption in assumptions:
            tree.record_ablation_row(
                node.id,
                assumption,
                "unresolved",
                note="Orchestrator machinery run records the required ablation slot; it does not fabricate evidence.",
            )
        claim = {
            "kind": "positive_theorem",
            "id": node.id,
            "taxonomy": spec.result_taxonomy[0],
            "is_parametric": True,
            "parameter_quantification": "for every admissible parameter in the problem-spec sweep",
            "structure_class": spec.domain,
            "approximate": True,
            "certificate": {"lower_bound": 0, "upper_bound": 0, "tolerance": 0},
        }
        verdict = evaluate_anti_toy(claim)
        claims.append({"claim": claim, "anti_toy_passed": verdict.passed, "reasons": list(verdict.reasons)})
    ledger = {
        "nodes": [dataclasses.asdict(node) for node in tree.nodes()],
        "ablations": [dataclasses.asdict(row) for row in tree.ablations()],
    }
    _write_json(out_dir / "hypothesis_tree.json", ledger)
    _write_json(out_dir / "anti_toy_claims.json", {"claims": [item["claim"] for item in claims]})
    return tree, claims


def _copy_if_exists(src: Path | None, dst: Path) -> None:
    if src is not None and src.is_file():
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(src, dst)


def _assemble_machinery_dossier(
    spec: ProblemSpec,
    out_dir: Path,
    phase_result: Any,
    tree: HypothesisTree,
) -> Path:
    dossier = out_dir / "dossier"
    dossier.mkdir(parents=True, exist_ok=True)
    _copy_if_exists(phase_result.csv_path, dossier / "phase_map.csv")
    _copy_if_exists(phase_result.tex_path, dossier / "fig_phase_map.tex")
    _copy_if_exists(phase_result.pdf_path, dossier / "fig_phase_map.pdf")

    certificates = []
    for row in phase_result.rows:
        cert = row.certificate
        verdict = verify_certificate(cert)
        if not verdict.valid:
            raise OrchestratorError("phase sweep emitted an invalid certificate")
        certificates.append(
            {
                "lower_bound": _fraction_text(cert.lower_bound),
                "upper_bound": _fraction_text(cert.upper_bound),
                "policy_value": _fraction_text(cert.policy_value),
                "tolerance": _fraction_text(cert.tolerance),
                "taxonomy": cert.taxonomy,
                "lower_method": cert.lower_method,
                "upper_method": cert.upper_method,
                "solver_tolerance": _fraction_text(cert.solver_tolerance),
            }
        )
    _write_json(dossier / "certificates.json", {"certificates": certificates})
    shutil.copyfile(out_dir / "anti_toy_claims.json", dossier / "anti_toy_claims.json")

    hypotheses = []
    for node in tree.nodes():
        hypotheses.append(
            {
                "id": node.id,
                "statement": node.statement,
                "assumptions": list(node.assumptions),
                "status": "draft",
                "evidence": "unverified orchestrator machinery output; no proof evidence supplied",
            }
        )
    _write_json(dossier / "theorem_inventory.json", {"hypotheses": hypotheses})
    _write_json(
        dossier / "taxonomy.json",
        {
            "taxonomy": [
                "exact_reformulation",
                "policy_class_exactness",
                "ldr_sparsity",
                "feasibility_and_stability",
            ]
        },
    )
    ablations = [
        {
            "hypothesis_id": row.hypothesis_id,
            "dropped_assumption": row.dropped_assumption,
            "outcome": row.outcome,
            **({"witness_id": row.witness_id} if row.witness_id else {}),
            **({"note": row.note} if row.note else {}),
        }
        for row in tree.ablations()
    ]
    _write_json(dossier / "02_assumption_necessity.json", ablations)

    (dossier / "01_positive_theory.md").write_text(
        "# Positive theory\n\n"
        "No positive theorem is asserted by this machinery run. The four result classes are "
        "`exact_reformulation`, `policy_class_exactness`, `ldr_sparsity`, and "
        "`feasibility_and_stability`; the pipeline keeps them distinct. The target hypotheses "
        "remain draft until exact evidence is supplied.\n",
        encoding="utf-8",
    )
    (dossier / "02_assumption_necessity.md").write_text(
        "# Assumption necessity\n\n"
        "The JSON table contains one required ablation slot for every model assumption. "
        "Rows marked unresolved are explicit non-evidence.\n",
        encoding="utf-8",
    )
    (dossier / "03_phase_diagram.md").write_text(
        "# Phase diagram\n\n"
        "The CSV and vector figure describe the exact scalar transport-control relaxation. "
        "This control is a plotting/transport calibration and is not a theorem about the full model.\n",
        encoding="utf-8",
    )
    (dossier / "04_applicability_verdict.md").write_text(
        "# Applicability verdict\n\n"
        "The machinery output applies only to pipeline validation. It does not establish "
        "transfer from OGU to ARO and must not be cited as a mathematical result.\n",
        encoding="utf-8",
    )
    return dossier


class CartographerOrchestrator:
    """Wire Stage 0 through Stage 6 with no orphan modules."""

    def __init__(self, repo_root: str | Path | None = None) -> None:
        self.repo_root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]

    def run_spec(
        self,
        spec_path: str | Path,
        out_dir: str | Path,
        *,
        live: bool = False,
        budget_eur: float = 3.0,
    ) -> OrchestrationResult:
        out = Path(out_dir)
        if out.exists() and any(out.iterdir()):
            raise OrchestratorError(f"out_dir_not_empty: {out}")
        out.mkdir(parents=True, exist_ok=True)

        stage_order = (
            "spec_schema",
            "lit_cartographer",
            "phase_sweep",
            "hypothesis_tree_graveyard",
            "anti_toy_gate",
            "certificates_domain_adapter",
            "referee_panel",
            "dossier_builder",
        )
        spec = load_problem_spec(spec_path)

        cartography = run_cartography(
            spec_path,
            repo_root=self.repo_root,
            live=live,
            budget_eur=budget_eur,
            out_path=out / "stage0_cartography.json",
        )

        compile_pdf = shutil.which("pdflatex") is not None
        phase = run_phase_sweep(
            spec,
            out_dir=out,
            compile_pdf=compile_pdf,
            taxonomy=spec.result_taxonomy[0],
        )

        tree, _claims = _build_hypothesis_stage(spec, self.repo_root, out)

        adapter_summary: dict[str, Any] = {"domain": spec.domain, "adapter": None}
        if spec.domain == "ogu_aro":
            from domains.ogu_aro.domain_adapter import OguAroDomainAdapter

            adapter = OguAroDomainAdapter(self.repo_root)
            adapter_summary = {
                "domain": spec.domain,
                "adapter": "OguAroDomainAdapter",
                "lean_declaration_count": len(adapter.list_verified_lean_decls()),
                "falsifier_battery": adapter.run_falsifier_battery(),
                "cartography_mode": cartography.mode,
            }
        _write_json(out / "stage4_domain_adapter.json", adapter_summary)

        dossier = _assemble_machinery_dossier(spec, out, phase, tree)
        verdict = RefereePanel(self.repo_root).review(dossier, live=live, budget_eur=budget_eur)
        _write_json(out / "stage5_referee_verdict.json", verdict.to_dict())

        dossier_verdict = validate_dossier(dossier, self.repo_root)
        report_path = out / "orchestration_report.json"
        result = OrchestrationResult(
            spec_id=spec.spec_id,
            out_dir=out,
            dossier_dir=dossier,
            stage_order=stage_order,
            referee_verdict=verdict,
            dossier_valid=dossier_verdict.valid,
            dossier_violations=dossier_verdict.violations,
            report_path=report_path,
        )
        _write_json(report_path, result.to_dict())
        return result


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Run the offline Autoresearcher v3 Stage 0-6 wiring.")
    parser.add_argument("--spec", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--budget-eur", type=float, default=3.0)
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        result = CartographerOrchestrator().run_spec(
            args.spec,
            args.out,
            live=args.live,
            budget_eur=args.budget_eur,
        )
    except (OrchestratorError, ValueError, OSError) as exc:
        print(f"ORCHESTRATOR ERROR: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result.to_dict(), indent=2, sort_keys=True, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

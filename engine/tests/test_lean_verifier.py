"""Unit & kernel integration tests for engine.lean_verifier (AR4-02)."""

from __future__ import annotations

import tempfile
from pathlib import Path

import pytest

from engine.lean_verifier import (
    SYNTHESIZED_AUDIT_END,
    SYNTHESIZED_AUDIT_START,
    SYNTHESIZED_COMPILE_MARKER,
    SYNTHESIZED_THEOREMS_MARKER,
    audit_synthesized_axioms,
    build_kernel_axiom_audit_script,
    compile_synthesized_module,
    resolve_repo_build_targets,
)
from engine.workflow_graph import REPO, STATE

LEAN_DIR = REPO / "verification" / "lean"


@pytest.fixture
def stage_dir():
    root = STATE / "tmp"
    root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="ar402-lean-stage-", dir=root) as work:
        yield Path(work)


def test_lean_verifier_rejects_unsafe_identifiers(stage_dir):
    src = stage_dir / "Good.lean"
    src.write_text("theorem ok : True := trivial\n", encoding="utf-8")

    with pytest.raises(ValueError, match="unsafe synthesized Lean module name"):
        compile_synthesized_module(
            lean_dir=LEAN_DIR,
            stage_dir=stage_dir,
            module_name="Bad;rm",
            source_file=src,
            build_target="AroProofs.Inventory",
            skip_repo_build=True,
        )
    with pytest.raises(ValueError, match="unsafe Lean build target"):
        resolve_repo_build_targets(LEAN_DIR, "AroProofs;bad", "")
    with pytest.raises(ValueError, match="unsafe Lean target declaration"):
        build_kernel_axiom_audit_script("SynthesizedRound1", target_decl="foo; bar")


def test_resolve_repo_build_targets_handles_existing_and_new_module_names():
    assert resolve_repo_build_targets(LEAN_DIR, "AroProofs.Inventory", "") == ["AroProofs.Inventory"]
    # Brand-new module name resolves to imported local repo modules (or fallback Inventory)
    assert resolve_repo_build_targets(
        LEAN_DIR,
        "AroProofs.BrandNewCandidate",
        "import AroProofs.Aroform\ntheorem t : True := trivial\n",
    ) == ["AroProofs.Aroform"]
    assert resolve_repo_build_targets(
        LEAN_DIR,
        "AroProofs.BrandNewCandidate",
        "theorem t : True := trivial\n",
    ) == ["AroProofs.Inventory"]


def test_audit_synthesized_axioms_fails_closed_when_olean_missing(stage_dir):
    code, _out, err = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="MissingRound1",
        target_decl="d40_exact",
    )
    assert code != 0
    assert "missing compiled .olean" in err


def test_compile_and_audit_rejects_wrong_target_decl_and_private_sorry_in_kernel(stage_dir):
    # 1. Valid proof of `other_thm` MUST fail when target_decl is `d40_exact`
    src1 = stage_dir / "SynthesizedUnit1.lean"
    src1.write_text("theorem other_thm : True := trivial\n", encoding="utf-8")
    c1, out1, _err1 = compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedUnit1",
        source_file=src1,
        skip_repo_build=True,
    )
    assert c1 == 0
    assert SYNTHESIZED_COMPILE_MARKER in out1

    a1, aout1, _aerr1 = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedUnit1",
        target_decl="d40_exact",
    )
    assert a1 != 0
    assert "missing theorem: d40_exact" in aout1

    # 2. Unused private sorry MUST be caught by kernel collectAxioms
    src2 = stage_dir / "SynthesizedUnit2.lean"
    src2.write_text(
        "private theorem hidden_cheat : False := by sorry\n"
        "theorem d40_exact : True := trivial\n",
        encoding="utf-8",
    )
    c2, _out2, _err2 = compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedUnit2",
        source_file=src2,
        skip_repo_build=True,
    )
    assert c2 == 0
    a2, aout2, _aerr2 = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedUnit2",
        target_decl="d40_exact",
    )
    assert a2 != 0
    assert "sorryAx" in aout2

    # 3. Genuine theorem passes kernel audit cleanly with structured delimiters
    src3 = stage_dir / "SynthesizedUnit3.lean"
    src3.write_text(
        "namespace AroProofs.Discovery\n"
        "theorem d40_exact (n : Nat) : n + 0 = n := Nat.add_zero n\n"
        "end AroProofs.Discovery\n",
        encoding="utf-8",
    )
    c3, out3, _err3 = compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedUnit3",
        source_file=src3,
        skip_repo_build=True,
    )
    assert c3 == 0
    assert SYNTHESIZED_COMPILE_MARKER in out3

    a3, aout3, _aerr3 = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedUnit3",
        target_decl="AroProofs.Discovery.d40_exact",
    )
    assert a3 == 0
    assert SYNTHESIZED_AUDIT_START in aout3
    assert SYNTHESIZED_AUDIT_END in aout3
    assert SYNTHESIZED_THEOREMS_MARKER in aout3
    assert "'AroProofs.Discovery.d40_exact' depends on axioms: []" in aout3

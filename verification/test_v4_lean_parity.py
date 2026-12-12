"""Use real Lean to verify the legacy v4 audit rejects same-name True substitutions."""

from pathlib import Path

from engine.lean_verifier import (
    SYNTHESIZED_COMPILE_MARKER,
    SYNTHESIZED_THEOREMS_MARKER,
    audit_synthesized_axioms,
    compile_synthesized_module,
)

LEAN_DIR = Path(__file__).resolve().parent / "lean"


def test_real_kernel_rejects_same_name_true_substitution(tmp_path):
    """Both proofs must compile. Reject the substitution in the independent .olean read."""
    # The reproducer uses only core Lean. Pin the project toolchain without
    # asking Lake to resolve the unrelated Mathlib dependency graph.
    project = tmp_path / "probe"
    project.mkdir()
    (project / "lean-toolchain").write_bytes((LEAN_DIR / "lean-toolchain").read_bytes())
    (project / "lakefile.toml").write_text('name = "parityprobe"\n', encoding="utf-8")
    src = tmp_path / "Candidate.lean"

    def compile_and_audit(text: str):
        src.write_text(text, encoding="utf-8")
        compiled, out, err = compile_synthesized_module(
            lean_dir=project, stage_dir=tmp_path, module_name="Candidate", source_file=src,
        )
        assert compiled == 0 and SYNTHESIZED_COMPILE_MARKER in out, out + err
        return audit_synthesized_axioms(
            lean_dir=project, stage_dir=tmp_path, module_name="Candidate",
            target_decl="Candidate.result",
        )

    code, out, err = compile_and_audit(
        "theorem Candidate.result : ∀ n : Nat, n + 0 = n := fun _ => rfl\n"
    )
    assert code == 0 and SYNTHESIZED_THEOREMS_MARKER in out, out + err
    assert "'Candidate.result' depends on axioms: []" in out

    for mutation in (
        "theorem Candidate.result : True := True.intro\n",
        "abbrev Ersatz := True\ntheorem Candidate.result : Ersatz := True.intro\n",
    ):
        code, out, err = compile_and_audit(mutation)
        assert code != 0 and "trivial target type: Candidate.result : True" in out, out + err
        assert SYNTHESIZED_THEOREMS_MARKER not in out

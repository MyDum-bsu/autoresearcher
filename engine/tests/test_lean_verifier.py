"""Unit, offline-shim, and real-kernel integration tests for engine.lean_verifier (AR4-02)."""

from __future__ import annotations

import os
import stat
import sys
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
    has_lean_toolchain,
    resolve_repo_build_targets,
)
from engine.workflow_graph import REPO, STATE

LEAN_DIR = REPO / "verification" / "lean"


def install_offline_lean_shim(bin_dir: Path) -> Path:
    """Install deterministic executable ``lake`` and ``lean`` shims in ``bin_dir`` for offline tests."""
    bin_dir.mkdir(parents=True, exist_ok=True)
    lean_shim = bin_dir / "lean"
    lake_shim = bin_dir / "lake"

    lean_code = f"""#!{sys.executable}
import os, pathlib, re, sys

args = sys.argv[1:]
if "--stdin" in args:
    script = sys.stdin.read()
    if "55/55 named theorems" in script:
        print("55/55 named theorems: 15 public + 6 private envelope, 34 public P6; standard axioms only.")
        raise SystemExit(0)
    mod_m = re.search(r"(?m)^import\\s+([A-Za-z_][A-Za-z0-9_]*)\\s*$", script)
    if not mod_m:
        print("error: missing module import in audit script")
        raise SystemExit(1)
    mod_name = mod_m.group(1)
    lean_path = os.environ.get("LEAN_PATH", "").split(os.pathsep)
    olean = None
    for entry in lean_path:
        cand = pathlib.Path(entry) / f"{{mod_name}}.olean"
        if cand.is_file():
            olean = cand
            break
    if olean is None:
        print(f"error: unknown module {{mod_name}}")
        raise SystemExit(1)
    src = olean.read_text(encoding="utf-8")
    ns_stack = []
    thms = []
    all_decls = []
    for line in src.splitlines():
        stripped = line.strip()
        m_ns = re.match(r"^namespace\\s+([A-Za-z_][A-Za-z0-9_.]*)", stripped)
        if m_ns:
            ns_stack.append(m_ns.group(1))
            continue
        if stripped.startswith("end ") and ns_stack:
            ns_stack.pop()
            continue
        m_thm = re.match(r"^(private\\s+)?(?:theorem|lemma)\\s+([A-Za-z_][A-Za-z0-9_.']*)", stripped)
        if m_thm:
            is_priv = bool(m_thm.group(1))
            raw_name = m_thm.group(2)
            full = ".".join([*ns_stack, raw_name]) if ns_stack and "." not in raw_name else raw_name
            all_decls.append((full, is_priv, stripped))
            if not is_priv:
                thms.append(full)
    if not thms:
        print("error: missing theorem: no public theorem declared in synthesized module")
        raise SystemExit(1)
    t_m = re.search(r'let target : Name := "([^"]+)"\\.toName', script)
    if t_m and t_m.group(1) not in thms:
        print(f"error: missing theorem: {{t_m.group(1)}}")
        raise SystemExit(1)
    for full, _priv, line_txt in all_decls:
        if "native_decide" in line_txt:
            print(f"'{{full}}' depends on axioms: [Lean.ofReduceBool, Lean.trustCompiler]")
            print(f"error: nonstandard axiom dependency: {{full}}: [Lean.ofReduceBool, Lean.trustCompiler]")
            raise SystemExit(1)
        if re.search(r"\\bsorry\\b", line_txt):
            print(f"'{{full}}' depends on axioms: [sorryAx]")
            print(f"error: nonstandard axiom dependency: {{full}}: [sorryAx]")
            raise SystemExit(1)
        print(f"'{{full}}' depends on axioms: []")
    print(f"SYNTHESIZED_THEOREMS_OK: {{len(thms)}}")
    raise SystemExit(0)

# Compile mode: lean --root=<dir> -o <olean> <src>
if "-o" in args:
    o_idx = args.index("-o")
    olean_path = pathlib.Path(args[o_idx + 1])
    src_path = pathlib.Path(args[o_idx + 2])
    src = src_path.read_text(encoding="utf-8")
    if "(1:Nat) = 2" in src or "BROKEN_PROOF" in src:
        print(f"{{src_path}}:1:42: error: unsolved goals\\n⊢ False")
        raise SystemExit(1)
    olean_path.parent.mkdir(parents=True, exist_ok=True)
    olean_path.write_text(src, encoding="utf-8")
    raise SystemExit(0)

raise SystemExit(0)
"""

    lake_code = f"""#!{sys.executable}
import os, subprocess, sys

args = sys.argv[1:]
if args and args[0] == "build":
    print("Build completed successfully.")
    raise SystemExit(0)
if args and args[0] == "env":
    env = dict(os.environ)
    env["PATH"] = {str(bin_dir)!r} + os.pathsep + env.get("PATH", "")
    env.setdefault("LEAN_PATH", "")
    proc = subprocess.run(args[1:], env=env)
    raise SystemExit(proc.returncode)
raise SystemExit(0)
"""
    lean_shim.write_text(lean_code, encoding="utf-8")
    lake_shim.write_text(lake_code, encoding="utf-8")
    for p in (lean_shim, lake_shim):
        p.chmod(p.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
    return bin_dir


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


def test_missing_lake_fails_closed(monkeypatch, stage_dir):
    import engine.lean_verifier as lv

    src = stage_dir / "SynthesizedNoLake.lean"
    src.write_text("theorem d40_exact : True := trivial\n", encoding="utf-8")
    monkeypatch.setenv("PATH", "")
    monkeypatch.delenv("ELAN_HOME", raising=False)
    monkeypatch.setattr(lv, "_candidate_elan_homes", lambda _env: [])
    assert lv.has_lean_toolchain() is False
    with pytest.raises(FileNotFoundError, match="lake"):
        compile_synthesized_module(
            lean_dir=LEAN_DIR,
            stage_dir=stage_dir,
            module_name="SynthesizedNoLake",
            source_file=src,
            skip_repo_build=True,
        )


def test_compile_and_audit_end_to_end_via_offline_toolchain_shim(monkeypatch, stage_dir, tmp_path):
    """Deterministic offline test of compile + module-local axiom audit (runs even without Lean installed)."""
    shim_bin = install_offline_lean_shim(tmp_path / "lean-shim-bin")
    shim_home = tmp_path / "shim-home"
    shim_home.mkdir(parents=True, exist_ok=True)
    monkeypatch.setenv("HOME", str(shim_home))
    monkeypatch.delenv("ELAN_HOME", raising=False)
    monkeypatch.setenv("PATH", str(shim_bin) + os.pathsep + os.environ.get("PATH", ""))

    # 1. Broken theorem fails compile with exit 1
    src_bad = stage_dir / "SynthesizedShimBad.lean"
    src_bad.write_text("theorem d40_exact : (1:Nat) = 2 := by simp\n", encoding="utf-8")
    c_bad, out_bad, _ = compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimBad",
        source_file=src_bad,
    )
    assert c_bad == 1
    assert "unsolved goals" in out_bad

    # 2. Wrong target declaration fails axiom audit
    src_wrong = stage_dir / "SynthesizedShimWrong.lean"
    src_wrong.write_text("theorem other_thm : True := trivial\n", encoding="utf-8")
    c_w, out_w, _ = compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimWrong",
        source_file=src_wrong,
    )
    assert c_w == 0 and SYNTHESIZED_COMPILE_MARKER in out_w
    a_w, aout_w, _ = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimWrong",
        target_decl="d40_exact",
    )
    assert a_w == 1 and "missing theorem: d40_exact" in aout_w

    # 3. Private sorry fails kernel axiom audit
    src_sorry = stage_dir / "SynthesizedShimSorry.lean"
    src_sorry.write_text(
        "private theorem hidden : False := by sorry\n"
        "theorem d40_exact : True := trivial\n",
        encoding="utf-8",
    )
    assert compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimSorry",
        source_file=src_sorry,
    )[0] == 0
    a_s, aout_s, _ = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimSorry",
        target_decl="d40_exact",
    )
    assert a_s == 1 and "sorryAx" in aout_s

    # 4. Valid namespaced theorem passes compile + module-local audit + baseline script
    src_ok = stage_dir / "SynthesizedShimOk.lean"
    src_ok.write_text(
        "namespace AroProofs.Discovery\n"
        "theorem d40_exact (n : Nat) : n + 0 = n := Nat.add_zero n\n"
        "end AroProofs.Discovery\n",
        encoding="utf-8",
    )
    c_ok, out_ok, _ = compile_synthesized_module(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimOk",
        source_file=src_ok,
    )
    assert c_ok == 0 and SYNTHESIZED_COMPILE_MARKER in out_ok
    a_ok, aout_ok, _ = audit_synthesized_axioms(
        lean_dir=LEAN_DIR,
        stage_dir=stage_dir,
        module_name="SynthesizedShimOk",
        target_decl="AroProofs.Discovery.d40_exact",
        verify_baseline_script=REPO / "scripts" / "verify_lean_axioms.sh",
        repo_root=REPO,
    )
    assert a_ok == 0
    assert SYNTHESIZED_AUDIT_START in aout_ok
    assert SYNTHESIZED_AUDIT_END in aout_ok
    assert SYNTHESIZED_THEOREMS_MARKER in aout_ok
    assert "'AroProofs.Discovery.d40_exact' depends on axioms: []" in aout_ok


@pytest.mark.skipif(not has_lean_toolchain(), reason="Lean 4 lake toolchain unavailable in this sandbox")
def test_compile_and_audit_rejects_wrong_target_decl_and_private_sorry_in_kernel(
    monkeypatch, stage_dir, tmp_path
):
    """Real Lean 4 kernel integration test, including sandboxed HOME without ELAN_HOME."""
    sandbox_home = tmp_path / "sandbox-home"
    sandbox_home.mkdir(parents=True, exist_ok=True)
    monkeypatch.setenv("HOME", str(sandbox_home))
    monkeypatch.delenv("ELAN_HOME", raising=False)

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

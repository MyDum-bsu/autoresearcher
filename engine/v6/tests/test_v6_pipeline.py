"""End-to-end tests for Autoresearcher v6 Python subsystems (Pillars 2, 3, 4, 5, 6 + L2 R1 regressions)."""

from __future__ import annotations

import base64
from datetime import datetime, timezone
import hashlib
import json
import os
import pathlib
import random
import re
import sqlite3
import subprocess
import sys
from fractions import Fraction

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat
import pytest

from engine.v6.apollo_cascade import _run_sequential_fallback, repair_file
from engine.v6.compressor import (
    _stage1_prune_unused_bindings,
    _stage2_simplify_tactics,
    _stage3_coalesce_rewrites,
    _validate_out_path,
    compress_solution,
)
from engine.v6.conjectures_importer import build_track3_pack, filter_problems, load_dnd_registry, match_dnd
from engine.v6.evolve.evaluators import (
    FormalConjectureWitnessEvaluator,
    certify_delsarte_polynomial_exact,
    certify_frankl_threshold_exact,
    erdos36_registered_upper_bound,
    make_evaluator,
    verify_lonely_runner_instance_exact,
)
from engine.v6.evolve.lean_cert_emit import emit_frankl_lean_cert
from engine.v6.evolve.runner import run_evolution
from engine.v6.lean_lsp import LeanLSPClient, build_lean_env, check_lean_file, extract_sorry_holes
from engine.v6.publish.audit_explorer import audit_explorer_html
from engine.v6.publish.dag_parser import parse_lemma_dag
from engine.v6.publish.explorer import build_explorer_html
from engine.v6.publish.figures import render_fig_evolution, render_fig_geometry
from engine.v6.publish.paper import render_paper_tex
from engine.v6.publish.publisher import _assert_receipts_match, publish_bundle, validate_receipt_and_sources
from engine.v6.sandbox import (
    SandboxError,
    SandboxSpec,
    SandboxTimeoutError,
    StaticForbiddenError,
    assert_static_safe,
    build_bwrap_args,
    is_forbidden_host_bind,
    resolve_sandboxed_lean_context,
    run_sandboxed_tool,
    sanitize_lean_num_threads,
    scan_static_forbidden,
)
from engine.v6.telemetry_db import build_report, connect, jsonl_path_for, log_event, upsert_run

REPO_ROOT = pathlib.Path(__file__).resolve().parents[3]
CTRL_DIR = REPO_ROOT / "verification/v6_controls"


def _sha256(p: pathlib.Path) -> str:
    return hashlib.sha256(p.read_bytes()).hexdigest()


def _resolve_verifier_bin() -> pathlib.Path:
    override = os.environ.get("AR_V6_TEST_VERIFIER_BIN", "").strip()
    if override:
        return pathlib.Path(override)
    for cand in (REPO_ROOT / "bin/autoresearcher", REPO_ROOT / "bin/ar-v6"):
        if cand.is_file():
            return cand
    return REPO_ROOT / "bin/autoresearcher"


def _canonical_json_bytes(obj: object) -> bytes:
    return json.dumps(obj, separators=(",", ":"), sort_keys=True, ensure_ascii=False).encode("utf-8")


def _domain_sha256(domain: bytes, obj: object) -> str:
    return hashlib.sha256(domain + _canonical_json_bytes(obj)).hexdigest()


def _b64(data: bytes) -> str:
    return base64.b64encode(data).decode("ascii")


def _sign_ed25519(priv: Ed25519PrivateKey, domain: bytes, obj: object) -> str:
    return _b64(priv.sign(domain + _canonical_json_bytes(obj)))


def _issue_ed25519_clearance_args(
    tmp_dir: pathlib.Path,
    challenge: pathlib.Path,
    target_decl: str,
    problem_id: str,
    *,
    challenge_decl: str = "",
) -> list[str]:
    """Mint an ephemeral Ed25519 non-archive clearance bundle outside the repo for tests."""
    auth_dir = tmp_dir / f"auth_{problem_id}"
    auth_dir.mkdir(parents=True, exist_ok=True)
    keys = {name: Ed25519PrivateKey.generate() for name in ("sweep", "owner", "google", "openai", "anthropic")}
    pubs = {
        name: _b64(priv.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw))
        for name, priv in keys.items()
    }
    policy = {
        "schema_version": 2,
        "sweep_pub": pubs["sweep"],
        "owner_pub": pubs["owner"],
        "redteam_pubs": {
            "google": pubs["google"],
            "openai": pubs["openai"],
            "anthropic": pubs["anthropic"],
        },
        "model_family_map": {"served": "anthropic"},
        "require_alphaxiv": False,
        "alphaxiv_tool_names": [],
        "allow_private_statement_to_redteam": False,
        "max_ttl_hours": 24,
        "max_clock_skew_sec": 300,
    }
    policy_path = auth_dir / "policy.json"
    policy_path.write_bytes(_canonical_json_bytes(policy))
    os.chmod(policy_path, 0o600)

    canonical_params: dict[str, str] = {}
    if challenge_decl:
        canonical_params["challenge_decl"] = challenge_decl
    chal_sha = _sha256(challenge)
    manifest = {
        "schema_version": "ar.candidate.v2",
        "problem_id": problem_id,
        "title": "",
        "statement": "",
        "domain_profile": "general-math",
        "track": "track0",
        "execution_kind": "lean_proof",
        "target_decl": target_decl,
        "challenge_sha256": chal_sha,
        "evaluator_id": "",
        "evaluator_sha256": "",
        "canonical_params": canonical_params,
        "public_benchmark": False,
        "public_search_terms": ["public mathematics"],
        "explicit_github_repos": [],
        "parent_work_dois": [],
        "lean_type_query": "",
        "bounds": [],
    }
    manifest_sha = _domain_sha256(b"autoresearcher/v6/candidate-manifest/v2\x00", manifest)
    policy_sha = _domain_sha256(b"autoresearcher/v6/novelty-policy/v2\x00", policy)
    now = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    sources: list[dict[str, object]] = []
    for name in ("arxiv_api", "arxiv_rss", "openalex_arxiv", "openalex_works", "zbmath_open"):
        sr: dict[str, object] = {
            "source": name,
            "http_status": 200,
            "effective_status": "success",
            "query": "public mathematics",
            "evidence": [],
        }
        if name.startswith("openalex_"):
            sr["reported_count"] = 0
            sr["collected_count"] = 0
        sources.append(sr)
    evidence_sha = _domain_sha256(b"", sources)
    sweep = {
        "schema_version": 2,
        "manifest_sha256": manifest_sha,
        "policy_sha256": policy_sha,
        "checked_at": now,
        "ttl_hours": 1,
        "layer1_verdict": "PASS_NOVEL",
        "layer2_state": "COMPLETE_NO_HITS",
        "required_sources": sources,
        "evidence_sha256": evidence_sha,
    }
    sweep_sha = _domain_sha256(b"", sweep)
    vote = {
        "schema_version": 2,
        "manifest_sha256": manifest_sha,
        "policy_sha256": policy_sha,
        "sweep_receipt_sha256": sweep_sha,
        "evidence_sha256": evidence_sha,
        "request_sha256": _domain_sha256(b"", "request"),
        "response_sha256": _domain_sha256(b"", "response"),
        "family": "anthropic",
        "served_model": "served",
        "checked_at": now,
        "verdict": "NO_PRIOR_ART_FOUND",
        "summary": "checked",
        "killed_by_urls": [],
    }
    binding = {
        "schema_version": 1,
        "challenge_sha256": chal_sha,
        "target_decl": target_decl,
        "public_search_terms": ["public mathematics"],
    }
    bundle = {
        "manifest": manifest,
        "sweep": sweep,
        "sweep_signature": _sign_ed25519(keys["sweep"], b"autoresearcher/v6/novelty-sweep/v2\x00", sweep),
        "vote": vote,
        "vote_signature": _sign_ed25519(keys["anthropic"], b"autoresearcher/v6/novelty-redteam/v2\x00", vote),
        "private_binding": binding,
        "private_binding_signature": _sign_ed25519(
            keys["owner"], b"autoresearcher/v6/private-challenge-binding/v1\x00", binding
        ),
    }
    clearance_path = auth_dir / "clearance.json"
    clearance_path.write_bytes(_canonical_json_bytes(bundle))
    os.chmod(clearance_path, 0o600)
    return [
        "--domain",
        "general-math",
        "--track",
        "track0",
        "--problem-id",
        problem_id,
        "--prover-family",
        "google",
        "--clearance-policy",
        str(policy_path),
        "--clearance",
        str(clearance_path),
    ]


def _make_valid_pos_receipt(chal: pathlib.Path, sol_dir: pathlib.Path) -> dict[str, object]:
    return {
        "schema_version": "ar-v6.audit.v1",
        "status": "verified",
        "failure_code": "",
        "challenge_sha256": _sha256(chal),
        "solution_files": [
            {
                "path": "Solution/Helper.lean",
                "sha256": _sha256(sol_dir / "Helper.lean"),
                "loc": len((sol_dir / "Helper.lean").read_text(encoding="utf-8").splitlines()),
            },
            {
                "path": "Solution/Main.lean",
                "sha256": _sha256(sol_dir / "Main.lean"),
                "loc": len((sol_dir / "Main.lean").read_text(encoding="utf-8").splitlines()),
            },
        ],
        "lean_version": "Lean (version 4.35.0-rc2)",
        "target_decl": "v6_pos_target",
        "challenge_decl": "Challenge.v6_pos_target",
        "resolved_proof_decl": "Solution.Main.v6_pos_target",
        "resolved_goal_decl": "Challenge.v6_pos_target",
        "axioms": ["propext", "Classical.choice", "Quot.sound"],
        "sorry_count": 0,
        "comparator_pass": True,
        "leanchecker_pass": True,
        "elapsed_ms": 4200,
        "timestamp_utc": "2026-12-14T21:00:00Z",
    }


def test_lean_lsp_extract_and_goal_query() -> None:
    broken = CTRL_DIR / "apollo_demo/Broken.lean"
    holes = extract_sorry_holes(broken.read_text(encoding="utf-8"))
    assert len(holes) == 5
    with LeanLSPClient() as lsp:
        info = lsp.inspect_goals(broken, timeout_sec=30.0)
    assert info["sorry_count"] == 5
    assert len(info["goals"]) == 5


def test_apollo_cascade_repairs_all_five_holes_and_logs_honest_comparator(tmp_path: pathlib.Path) -> None:
    broken = CTRL_DIR / "apollo_demo/Broken.lean"
    repaired = tmp_path / "Repaired.lean"
    db = tmp_path / "tel.db"
    res = repair_file(broken, repaired, telemetry_db=db, run_id="pytest-apollo", track="track0")
    assert res["compiled_ok"] is True, res
    assert res["sorry_before"] == 5
    assert res["sorry_after"] == 0
    assert res["tactic_cascade_hits"] == 5
    assert res["tactic_cascade_attempts"] >= 5
    assert res["tactic_cascade_hit_rate"] > 0.0
    assert "sorry" not in repaired.read_text(encoding="utf-8")

    # P1-10: APOLLO compilation MUST log comparator_pass=False (only `ar-v6 verify` sets true).
    rep = build_report(db)
    assert rep["total_events"] == 1
    assert rep["tactic_cascade_hits"] == 5
    assert rep["proved_units"] == 0
    assert rep["comparator_passed"] == 0
    assert rep["events"][0]["comparator_pass"] is False
    assert jsonl_path_for(db).is_file()


def test_compressor_three_stages_reduce_loc() -> None:
    sample = (
        "lemma demo (a b : Nat) (h1 : a = b) (h2 : b = a) : a = b := by\n"
        "  have _dead : 0 = 0 := rfl\n"
        "  rw [h1]\n"
        "  rw [h2]\n"
        "  simp; simp\n"
    )
    s1 = _stage1_prune_unused_bindings(sample)
    assert "_dead" not in s1
    s2 = _stage2_simplify_tactics(s1)
    assert "simp; simp" not in s2
    s3 = _stage3_coalesce_rewrites(s2)
    assert "rw [h1, h2]" in s3


def test_p03_compressor_fail_closed_missing_verifier_and_bad_target(tmp_path: pathlib.Path) -> None:
    chal = CTRL_DIR / "pos_mathlib_dag/Challenge.lean"
    sol = CTRL_DIR / "pos_mathlib_dag/Solution"
    out_dir = tmp_path / "out_missing_ver"

    res = compress_solution(
        chal,
        sol,
        "v6_pos_target",
        out_dir,
        verifier_bin=tmp_path / "nonexistent_ar_v6",
    )
    assert res["verified"] is False
    assert not out_dir.exists()

    # CLI must also exit non-zero when --verifier-bin is missing.
    proc = subprocess.run(
        [
            sys.executable,
            "-B",
            "-m",
            "engine.v6.compressor",
            "--challenge",
            str(chal),
            "--solution",
            str(sol),
            "--target",
            "v6_pos_target",
            "--out",
            str(tmp_path / "out_cli_missing"),
            "--verifier-bin",
            str(tmp_path / "does_not_exist"),
        ],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
    )
    assert proc.returncode != 0

    # Nonexistent target with real verifier binary (if built) must also fail closed.
    vbin = _resolve_verifier_bin()
    if vbin.is_file():
        tiny_chal = tmp_path / "TinyChallenge.lean"
        tiny_chal.write_text("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n", encoding="utf-8")
        tiny_sol = tmp_path / "TinySol"
        tiny_sol.mkdir()
        (tiny_sol / "Main.lean").write_text("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n", encoding="utf-8")
        res_bad = compress_solution(
            tiny_chal,
            tiny_sol,
            "definitely_nonexistent_target_xyz",
            tmp_path / "out_bad_target",
            verifier_bin=vbin,
        )
        assert res_bad["verified"] is False
        assert not (tmp_path / "out_bad_target").exists()


def test_p16_compressor_rejects_symlinks_overlap_and_populated_out(tmp_path: pathlib.Path) -> None:
    chal = tmp_path / "Challenge.lean"
    chal.write_text("namespace Challenge\ndef t : Prop := 1 = 1\nend Challenge\n", encoding="utf-8")
    sol = tmp_path / "Solution"
    sol.mkdir()
    (sol / "Main.lean").write_text("import Challenge\ntheorem t : 1 = 1 := rfl\n", encoding="utf-8")

    # 1. Overlapping out_dir == solution_dir -> MUST raise and preserve input!
    with pytest.raises(ValueError, match="overlaps"):
        compress_solution(chal, sol, "t", sol, verifier_bin=tmp_path / "v")
    assert (sol / "Main.lean").is_file()

    # 2. Out dir inside solution_dir -> MUST raise!
    with pytest.raises(ValueError, match="overlaps"):
        compress_solution(chal, sol, "t", sol / "nested", verifier_bin=tmp_path / "v")

    # 3. Populated non-empty out_dir -> MUST raise and preserve existing file!
    populated = tmp_path / "existing_user_dir"
    populated.mkdir()
    sentinel = populated / "important_user_file.txt"
    sentinel.write_text("keep-me", encoding="utf-8")
    with pytest.raises(ValueError, match="populated"):
        compress_solution(chal, sol, "t", populated, verifier_bin=tmp_path / "v")
    assert sentinel.read_text(encoding="utf-8") == "keep-me"

    # 4. Symlink inside solution_dir -> MUST raise!
    outside = tmp_path / "outside.lean"
    outside.write_text("theorem leak : 1 = 1 := rfl\n", encoding="utf-8")
    sym_sol = tmp_path / "SymSol"
    sym_sol.mkdir()
    (sym_sol / "Main.lean").symlink_to(outside)
    with pytest.raises(ValueError, match="symlink"):
        compress_solution(chal, sym_sol, "leak", tmp_path / "clean_out", verifier_bin=tmp_path / "v")

    # 5. P1-6: Ancestor-chain symlink directory (tmp/link_dir/out_sol) -> MUST raise!
    real_dir = tmp_path / "real_dir"
    real_dir.mkdir()
    link_dir = tmp_path / "link_dir"
    link_dir.symlink_to(real_dir)
    with pytest.raises(ValueError, match="symlink"):
        _validate_out_path(chal, sol, link_dir / "out_sol")
    with pytest.raises(ValueError, match="symlink"):
        compress_solution(chal, sol, "t", link_dir / "out_sol", verifier_bin=tmp_path / "v")

    # 6. P1-6 R3 closure: symlinked verifier_bin (leaf and ancestor) MUST raise ValueError!
    vbin = _resolve_verifier_bin()
    if vbin.is_file():
        sym_vbin = tmp_path / "sym_ar_v6"
        sym_vbin.symlink_to(vbin)
        with pytest.raises(ValueError, match="symlink"):
            compress_solution(chal, sol, "t", tmp_path / "out_sym_vbin", verifier_bin=sym_vbin)
        (real_dir / "vbin_copy").write_bytes(b"#!/bin/sh\nexit 0\n")
        with pytest.raises(ValueError, match="symlink"):
            compress_solution(chal, sol, "t", tmp_path / "out_anc_vbin", verifier_bin=link_dir / "vbin_copy")


@pytest.mark.parametrize(
    "problem,dim,params,problem_id",
    [
        ("delsarte_kissing", 5, {"dim": 5, "degree": 6}, "t2-kissing-tau5"),
        ("delsarte_kissing", 6, {"dim": 6, "degree": 6}, "t2-sphere-packing-d6"),
        ("robust_polytope", 4, {"dim": 4, "budget": 2}, "t1-p5"),
        ("frankl_entropy", 4, {}, "t2-frankl"),
        ("ramsey_coloring", 10, {"ramsey_r": 4, "ramsey_s": 4, "num_vertices": 10}, "t2-ramsey"),
        ("hadamard_paf", 5, {"block_len": 5}, "t2-hadamard-20"),
        ("lonely_runner", 11, {"n_runners": 11, "max_speed": 24}, "t2-lonely-runner-n11"),
        ("formal_conjecture_witness", 6, {"bins": 6}, "fc-erdos-0036"),
        ("formal_conjecture_witness", 6, {"dim": 6}, "fc-erdos-0001"),
    ],
)
def test_alphaevolve_all_problem_specific_evaluators(
    problem: str, dim: int, params: dict[str, object], problem_id: str, tmp_path: pathlib.Path
) -> None:
    out_json = tmp_path / f"{problem}_{problem_id}.json"
    cert_lean = tmp_path / f"{problem}_{problem_id}_cert.lean"
    db = tmp_path / "evolve.db"
    res = run_evolution(
        problem=problem,
        dim=dim,
        generations=3,
        pop_size=6,
        seed=42,
        out_path=out_json,
        emit_lean_path=cert_lean,
        telemetry_db=db,
        run_id=f"test-{problem_id}",
        problem_id=problem_id,
        params=params,
    )
    assert res["generations_completed"] == 3
    assert len(res["history"]) == 3
    assert out_json.is_file()
    assert res["pruned_branches"] >= 0

    # P1-10: AlphaEvolve telemetry MUST NOT claim comparator_pass=True.
    rep = build_report(db)
    assert rep["comparator_passed"] == 0
    assert rep["proved_units"] == 0

    # P1-8: NEVER emit a Lean certificate when best_certified is False!
    if not res["best_certified"]:
        assert not cert_lean.exists()
        assert res["lean_certificate_path"] == ""

    if problem == "delsarte_kissing":
        assert res["best_certified"] is True
        assert res["rational_certificate"]["dim"] == dim
        assert res["rational_certificate"]["sturm_root_verified"] is True
        assert res["rational_certificate"]["certificate_scope"] == "lean_rational_sample_check_plus_external_sturm"
        assert res["rational_certificate"]["continuous_domain_proof_in_lean"] is False
        assert cert_lean.is_file()
        src = cert_lean.read_text(encoding="utf-8")
        assert "def delsartePoly" in src
        assert "delsartePoly_at_neg_one_neg" in src
        assert "delsartePoly_at_half_neg" in src
        assert "delsarte_rational_sample_bound_check" in src
        assert "lean_rational_sample_check_plus_external_sturm" in src
        if dim == 5:
            chk = check_lean_file(cert_lean)
            assert chk["ok"] is True, chk
    elif problem == "lonely_runner":
        assert res["best_certified"] is True
        assert res["rational_certificate"]["n_runners"] == 11
        assert res["rational_certificate"]["certificate_scope"] == "fixed_integer_distance_witness_only"
        assert cert_lean.is_file()
        lr_src = cert_lean.read_text(encoding="utf-8")
        assert "Certificate scope: fixed_integer_distance_witness_only." in lr_src
        chk = check_lean_file(cert_lean)
        assert chk["ok"] is True, chk
    elif problem_id == "fc-erdos-0001":
        assert res["best_certified"] is False
        assert res["rational_certificate"]["problem"] == "fc-erdos-0001"
    elif problem_id == "fc-erdos-0036":
        # SEC-13: random 6-bin step function does NOT beat registered Dec-2026 record bound.
        assert res["best_certified"] is False
        assert res["rational_certificate"]["step_function_valid"] is True
        assert res["rational_certificate"]["strictly_improves_record"] is False
        assert Fraction(res["rational_certificate"]["exact_mean"]) == Fraction(1, 2)
        assert rep["events"][0]["pass_at_k"] == 0.0


def test_p17_p18_exactness_regressions(tmp_path: pathlib.Path) -> None:
    # 0. P1-7: Confirm fake generic bounded probe is GONE and every track problem maps honestly!
    assert not hasattr(FormalConjectureWitnessEvaluator, "_eval_generic_bounded_probe")
    for unsupported in ("fc-kakeya-d4", "fc-hadwiger-nelson", "fc-singmaster", "fc-littlewood", "unknown-id"):
        with pytest.raises(ValueError, match="lean_proof_search"):
            make_evaluator("formal_conjecture_witness", problem_id=unsupported)
    with pytest.raises(ValueError, match="lean_proof_search"):
        make_evaluator("lean_proof_search", problem_id="fc-kakeya-d4")

    track_files = sorted((REPO_ROOT / "research/v6/tracks").glob("track*.json"))
    assert [path.name.split("_", 1)[0] for path in track_files] == [
        "track1", "track2", "track3", "track4", "track5"
    ]
    rng_all = random.Random(7)
    for tf in track_files:
        pack = json.loads(tf.read_text(encoding="utf-8"))
        for prob in pack["problems"]:
            strat = prob.get("strategy")
            assert strat in ("evolutionary_witness", "lean_proof_search"), prob
            if strat == "lean_proof_search":
                assert prob["evaluator"] == "lean_proof_search", prob
            else:
                ev = make_evaluator(
                    prob["evaluator"],
                    problem_id=prob["id"],
                    params=prob.get("params") or {},
                )
                g = ev.random_genome(rng_all)
                out = ev.evaluate(g)
                assert isinstance(out.fitness, float)

    # 1. Codex P1-8 + SEC-13 regression: fifth five-bin genome from random.Random(1) MUST have EXACT mean 1/2
    #    AND MUST NOT claim certified=True when it does not strictly beat the registered record bound!
    ev36 = make_evaluator("formal_conjecture_witness", dim=5, problem_id="fc-erdos-0036", params={"bins": 5})
    rng = random.Random(1)
    for _ in range(10):
        g = ev36.random_genome(rng)
        res = ev36.evaluate(g)
        assert res.certified is False
        assert res.rational_cert["step_function_valid"] is True
        assert res.rational_cert["strictly_improves_record"] is False
        assert res.lean_cert_source == ""
        assert Fraction(res.rational_cert["exact_mean"]) == Fraction(1, 2)
        vals = [Fraction(x) for x in res.rational_cert["step_values"]]
        assert all(Fraction(0) <= q <= Fraction(1) for q in vals)
        assert sum(vals, Fraction(0)) == Fraction(5, 2)

    # 2. Frankl exact rational-interval check + honest provenance scope + real Lean compilation.
    ok_below, cert_below = certify_frankl_threshold_exact(Fraction(38, 100))
    assert ok_below is True, cert_below
    assert Fraction(cert_below["min_entropy_ratio_lo"]) >= Fraction(1)
    assert cert_below["certificate_scope"] == "lean_rational_grid_check_only"
    assert cert_below["continuous_domain_proof_in_lean"] is False
    frankl_lean = tmp_path / "FranklCert.lean"
    frankl_src = emit_frankl_lean_cert(cert_below)
    assert "frankl_rational_grid_check" in frankl_src
    assert "lean_rational_grid_check_only" in frankl_src
    frankl_lean.write_text(frankl_src, encoding="utf-8")
    assert check_lean_file(frankl_lean)["ok"] is True

    ok_above, cert_above = certify_frankl_threshold_exact(Fraction(382, 1000))
    assert ok_above is False, cert_above

    # 3. Ramsey exact clique counting + KERNEL-CHECKED Lean witness for Paley(17) R(4,4) > 17!
    qr = {(x * x) % 17 for x in range(1, 17)}
    paley17_genome: list[float] = []
    for u in range(17):
        for v in range(u + 1, 17):
            paley17_genome.append(1.0 if ((v - u) % 17) in qr else -1.0)
    ev_ram = make_evaluator("ramsey_coloring", params={"ramsey_r": 4, "ramsey_s": 4, "num_vertices": 17})
    r_paley = ev_ram.evaluate(paley17_genome)
    assert r_paley.certified is True, r_paley.rational_cert
    assert r_paley.rational_cert["red_cliques"] == 0
    assert r_paley.rational_cert["blue_cliques"] == 0
    assert r_paley.rational_cert["certificate_scope"] == "lean_kernel_complete_witness_check"
    assert "def redAdj" in r_paley.lean_cert_source
    assert "def hasMonoClique" in r_paley.lean_cert_source
    assert "by\n  decide" in r_paley.lean_cert_source
    assert "native_decide" not in r_paley.lean_cert_source
    paley_lean = tmp_path / "Paley17Cert.lean"
    paley_lean.write_text(r_paley.lean_cert_source, encoding="utf-8")
    chk_paley = check_lean_file(paley_lean)
    assert chk_paley["ok"] is True, chk_paley

    # Tampering with Paley(17) witness (turning vertex 0..3 into a red K4) MUST be rejected by Lean's kernel!
    bad_paley_src = r_paley.lean_cert_source.replace(
        "  [false, true, true, false,",
        "  [false, true, true, true,",
        1,
    )
    bad_paley_lean = tmp_path / "BadPaley17Cert.lean"
    bad_paley_lean.write_text(bad_paley_src, encoding="utf-8")
    assert check_lean_file(bad_paley_lean)["ok"] is False

    all_red = make_evaluator("ramsey_coloring", params={"ramsey_r": 5, "ramsey_s": 5, "num_vertices": 5})
    r_red = all_red.evaluate([1.0] * 10)
    assert r_red.certified is False
    assert r_red.rational_cert["red_cliques"] == 1
    assert r_red.lean_cert_source == ""

    # 4. Hadamard kernel-checked Lean witness (order 12: block_len=3) + order-668 honesty!
    ev_h12 = make_evaluator("hadamard_paf", params={"block_len": 3, "target_order": 12})
    h12_genome = [1.0, 1.0, 1.0, 1.0, -1.0, 1.0, 1.0, 1.0, -1.0, 1.0, -1.0, -1.0]
    res_h12 = ev_h12.evaluate(h12_genome)
    assert res_h12.certified is True, res_h12.rational_cert
    assert res_h12.rational_cert["certificate_scope"] == "lean_kernel_complete_witness_check"
    assert "def pafEnergy" in res_h12.lean_cert_source
    assert "pafEnergy blockLen seqs = 0" in res_h12.lean_cert_source
    assert "native_decide" not in res_h12.lean_cert_source
    h12_lean = tmp_path / "Hadamard12Cert.lean"
    h12_lean.write_text(res_h12.lean_cert_source, encoding="utf-8")
    chk_h12 = check_lean_file(h12_lean)
    assert chk_h12["ok"] is True, chk_h12

    # Flipping a sign in seq1 MUST cause Lean's kernel to reject pafEnergy = 0!
    bad_h12_src = res_h12.lean_cert_source.replace("def seq1 : List Int := [1, -1, 1]", "def seq1 : List Int := [1, 1, 1]")
    bad_h12_lean = tmp_path / "BadHadamard12Cert.lean"
    bad_h12_lean.write_text(bad_h12_src, encoding="utf-8")
    assert check_lean_file(bad_h12_lean)["ok"] is False

    ev_h668 = make_evaluator("hadamard_paf", params={"target_order": 668, "block_len": 167})
    res_h = ev_h668.evaluate([1.0] * (4 * 167))
    assert res_h.certified is False
    assert res_h.rational_cert["order"] == 668
    assert res_h.lean_cert_source == ""

    ev_mismatch = make_evaluator("hadamard_paf", params={"target_order": 668, "block_len": 5})
    res_m = ev_mismatch.evaluate([1.0] * 20)
    assert res_m.certified is False
    assert res_m.rational_cert["matches_target_order"] is False
    assert res_m.lean_cert_source == ""

    # 5. Lonely Runner exact Fraction verification for n=11.
    ok_lr, t_star, min_d, _ = verify_lonely_runner_instance_exact(11, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10])
    assert ok_lr is True and t_star is not None
    assert min_d >= Fraction(1, 11)


def test_delsarte_exact_rational_rejects_invalid_polynomial() -> None:
    ok, cert = certify_delsarte_polynomial_exact(5, [1.0, 0.0, 0.0, 0.0, 0.0])
    assert ok is False, cert


def test_conjectures_importer_blocks_dnd_compound_and_fall2026(tmp_path: pathlib.Path) -> None:
    reg = load_dnd_registry()
    assert match_dnd("Lonely Runner n=10 and Lonely Runner n=11", reg) is not None
    assert match_dnd("Mahler conjecture", reg) is not None
    assert match_dnd("Mahler", reg) is not None
    assert match_dnd("HN5", reg) is not None
    assert match_dnd("plane is not 5-colorable", reg) is not None
    assert match_dnd("Hadwiger-Nelson 5 colors", reg) is not None
    assert match_dnd("Hadwiger-Nelson 5-colorability", reg) is not None
    assert match_dnd("Hadwiger\u2013Nelson 5-colorability", reg) is not None
    assert match_dnd("Hadwiger\u2014Nelson 5-colorability", reg) is not None
    assert match_dnd("Hadwiger\u2212Nelson 5", reg) is not None
    assert match_dnd("Hadwiger-Nelson 6 vs 7", reg) is None
    assert match_dnd("Hadwiger\u2013Nelson 6 vs 7", reg) is None
    assert match_dnd("Lonely Runner n=11", reg) is None
    assert match_dnd("Erdos #36 <= 0.380924", reg) is not None

    synthetic = [
        {"id": "bad-rh", "title": "Riemann Hypothesis", "summary": "RH"},
        {"id": "bad-erdos-728", "title": "Erdos #728", "summary": "solved"},
        {"id": "bad-kakeya-3d", "title": "Kakeya R3", "summary": "Wang-Zahl"},
        {"id": "bad-lr-10", "title": "Lonely Runner n=10", "summary": "solved"},
        {"id": "bad-lr-combo", "title": "Lonely Runner n=10 and Lonely Runner n=11", "summary": "combo"},
        {"id": "bad-mahler", "title": "Mahler conjecture", "summary": "OpenAI Sept 2026"},
        {"id": "bad-hn5", "title": "Hadwiger-Nelson 5 colors", "summary": "Oct 2026"},
        {"id": "ok-lr-11", "title": "Lonely Runner n=11", "summary": "open"},
        {"id": "ok-kakeya-4d", "title": "Kakeya d=4", "summary": "open"},
        {"id": "ok-hn67", "title": "Hadwiger-Nelson 6 vs 7", "summary": "6-colorable vs 7-colorable"},
    ]
    admitted, blocked = filter_problems(synthetic, reg)
    assert {p["id"] for p in admitted} == {"ok-lr-11", "ok-kakeya-4d", "ok-hn67"}
    assert {b["problem_id"] for b in blocked} == {
        "bad-rh",
        "bad-erdos-728",
        "bad-kakeya-3d",
        "bad-lr-10",
        "bad-lr-combo",
        "bad-mahler",
        "bad-hn5",
    }

    pack_out = tmp_path / "track3.json"
    pack = build_track3_pack(out_path=pack_out, fetch_live=False)
    assert "fc-erdos-0036" in {p["id"] for p in pack["problems"]}
    assert len(pack["problems"]) >= 15
    assert pack["filtered_out_count"] == 0


def test_p04_p16_publish_fail_closed_and_honest_empty_evolution(
    tmp_path: pathlib.Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    chal = CTRL_DIR / "pos_mathlib_dag/Challenge.lean"
    sol = CTRL_DIR / "pos_mathlib_dag/Solution"
    vbin = _resolve_verifier_bin()
    assert vbin.is_file(), f"missing compiled verifier binary: {vbin}"

    pos_auth_args = _issue_ed25519_clearance_args(tmp_path, chal, "v6_pos_target", "pub-pos-ctrl")
    monkeypatch.setenv("AR_V6_VERIFY_ARGS", json.dumps(pos_auth_args))

    # SEC-09: receipt with outcome == "archive_replay" MUST be rejected fail-closed!
    archive_rec = _make_valid_pos_receipt(chal, sol)
    archive_rec["outcome"] = "archive_replay"
    archive_rec_path = tmp_path / "archive_replay_receipt.json"
    archive_rec_path.write_text(json.dumps(archive_rec), encoding="utf-8")
    with pytest.raises(ValueError, match="archive_replay"):
        validate_receipt_and_sources(chal, sol, archive_rec_path)
    with pytest.raises(ValueError, match="archive_replay"):
        _assert_receipts_match(archive_rec, _make_valid_pos_receipt(chal, sol))
    with pytest.raises(ValueError, match="archive_replay"):
        _assert_receipts_match(_make_valid_pos_receipt(chal, sol), archive_rec)
    with pytest.raises(ValueError, match="archive_replay"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=archive_rec_path,
            verifier_bin=vbin,
            out_dir=tmp_path / "archive_replay_pub",
        )
    assert not (tmp_path / "archive_replay_pub" / "explorer.html").exists()

    # SEC-09 live replay: even with a valid supplied receipt, a live verifier replay using
    # --replay-archive emits outcome == "archive_replay" and MUST be rejected by publisher.py!
    arch_dir = tmp_path / "live_arch_auth"
    arch_dir.mkdir()
    arch_keys = {name: Ed25519PrivateKey.generate() for name in ("sweep", "owner", "google", "openai", "anthropic")}
    arch_pubs = {
        name: _b64(priv.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw))
        for name, priv in arch_keys.items()
    }
    arch_manifest = {
        "schema_version": 3,
        "entries": [{"challenge_sha256": _sha256(chal), "target_decl": "v6_pos_target"}],
    }
    arch_env = {
        "manifest": arch_manifest,
        "signature": _sign_ed25519(
            arch_keys["owner"], b"autoresearcher/v6/archive-manifest/v3\x00", arch_manifest
        ),
    }
    arch_manifest_path = arch_dir / "archive.json"
    arch_manifest_path.write_bytes(_canonical_json_bytes(arch_env))
    os.chmod(arch_manifest_path, 0o600)
    arch_policy = {
        "schema_version": 2,
        "sweep_pub": arch_pubs["sweep"],
        "owner_pub": arch_pubs["owner"],
        "redteam_pubs": {
            "google": arch_pubs["google"],
            "openai": arch_pubs["openai"],
            "anthropic": arch_pubs["anthropic"],
        },
        "model_family_map": {"served": "anthropic"},
        "require_alphaxiv": False,
        "alphaxiv_tool_names": [],
        "allow_private_statement_to_redteam": False,
        "max_ttl_hours": 24,
        "max_clock_skew_sec": 300,
    }
    arch_policy_path = arch_dir / "policy.json"
    arch_policy_path.write_bytes(_canonical_json_bytes(arch_policy))
    os.chmod(arch_policy_path, 0o600)
    monkeypatch.setenv(
        "AR_V6_VERIFY_ARGS",
        json.dumps(
            [
                "--domain",
                "general-math",
                "--track",
                "track0",
                "--problem-id",
                "pub-live-arch",
                "--prover-family",
                "google",
                "--clearance-policy",
                str(arch_policy_path),
                "--archive-manifest",
                str(arch_manifest_path),
                "--replay-archive",
            ]
        ),
    )
    with pytest.raises(ValueError, match="archive_replay"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            target_decl="v6_pos_target",
            verifier_bin=vbin,
            out_dir=tmp_path / "live_archive_replay_pub",
        )
    assert not (tmp_path / "live_archive_replay_pub" / "explorer.html").exists()
    monkeypatch.setenv("AR_V6_VERIFY_ARGS", json.dumps(pos_auth_args))

    # 0. Missing --verifier-bin MUST fail closed (never trust unauthenticated receipt!).
    valid_rec_path = tmp_path / "valid_receipt.json"
    valid_rec_path.write_text(json.dumps(_make_valid_pos_receipt(chal, sol)), encoding="utf-8")
    with pytest.raises(ValueError, match="verifier-bin"):
        publish_bundle(challenge=chal, solution=sol, receipt_path=valid_rec_path, out_dir=tmp_path / "no_vbin_pub")

    # 1. Empty receipt {} MUST be rejected before emitting HTML/PDF.
    empty_rec = tmp_path / "empty.json"
    empty_rec.write_text("{}\n", encoding="utf-8")
    bad_out = tmp_path / "bad_empty_pub"
    with pytest.raises(ValueError):
        publish_bundle(challenge=chal, solution=sol, receipt_path=empty_rec, verifier_bin=vbin, out_dir=bad_out)
    assert not (bad_out / "explorer.html").exists()
    assert not (bad_out / "paper.pdf").exists()

    # 2. Codex R2 P0-4 exploit: valid SHA-256 hashes + forged target_decl / resolved_proof_decl MUST be REJECTED!
    forged_rec = _make_valid_pos_receipt(chal, sol)
    forged_rec["target_decl"] = "nonexistent_forged_theorem"
    forged_rec["resolved_proof_decl"] = "Solution.Main.nonexistent_forged_theorem"
    forged_rec_path = tmp_path / "forged_target.json"
    forged_rec_path.write_text(json.dumps(forged_rec), encoding="utf-8")
    forged_out = tmp_path / "forged_pub"
    with pytest.raises(ValueError):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=forged_rec_path,
            verifier_bin=vbin,
            out_dir=forged_out,
        )
    assert not (forged_out / "explorer.html").exists()

    # Also forged resolved_proof_decl on a real target_decl MUST be rejected by live replay comparison!
    forged_proof = _make_valid_pos_receipt(chal, sol)
    forged_proof["resolved_proof_decl"] = "Solution.Main.forged_alias"
    forged_proof_path = tmp_path / "forged_proof.json"
    forged_proof_path.write_text(json.dumps(forged_proof), encoding="utf-8")
    with pytest.raises(ValueError, match="resolved_proof_decl"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=forged_proof_path,
            verifier_bin=vbin,
            out_dir=tmp_path / "forged_proof_pub",
        )

    # Direct dag_parser call with nonexistent target_decl MUST raise ValueError (zero fallback!),
    # EVEN WHEN resolved_proof_decl points to a real theorem (Codex R3 P0-4 regression)!
    with pytest.raises(ValueError, match="target_decl_not_found_in_solution"):
        parse_lemma_dag(chal, sol, target_decl="nonexistent_forged_theorem")
    with pytest.raises(ValueError, match="target_decl_not_found_in_solution"):
        parse_lemma_dag(
            chal,
            sol,
            target_decl="missing",
            resolved_proof_decl="Solution.Main.v6_pos_target",
        )
    with pytest.raises(ValueError, match="target_decl_mismatch"):
        parse_lemma_dag(
            chal,
            sol,
            target_decl="Solution.Main.convex_sq_gap",
            resolved_proof_decl="Solution.Main.v6_pos_target",
        )

    # Codex R3 P0-4 case 2: supplied receipt omitting resolved_goal_decl MUST be REJECTED!
    missing_goal_rec = _make_valid_pos_receipt(chal, sol)
    missing_goal_rec.pop("resolved_goal_decl", None)
    missing_goal_path = tmp_path / "missing_goal_receipt.json"
    missing_goal_path.write_text(json.dumps(missing_goal_rec), encoding="utf-8")
    with pytest.raises(ValueError, match="resolved_goal_decl"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=missing_goal_path,
            verifier_bin=vbin,
            out_dir=tmp_path / "missing_goal_pub",
        )
    with pytest.raises(ValueError, match="resolved_goal_decl"):
        _assert_receipts_match(missing_goal_rec, _make_valid_pos_receipt(chal, sol))

    # Codex R3 P0-4 case 1: supplied receipt with challenge_decl="TargetProp" MUST NOT steer live replay!
    tp_chal = tmp_path / "TargetPropChallenge.lean"
    tp_chal.write_text("def TargetProp : Prop := True\n", encoding="utf-8")
    tp_sol = tmp_path / "TargetPropSol"
    tp_sol.mkdir()
    (tp_sol / "Main.lean").write_text(
        "import Challenge\nnamespace Solution\ntheorem other : True := trivial\nend Solution\n",
        encoding="utf-8",
    )
    tp_rec = {
        "schema_version": "ar-v6.audit.v1",
        "status": "verified",
        "failure_code": "",
        "challenge_sha256": _sha256(tp_chal),
        "solution_files": [
            {
                "path": "Solution/Main.lean",
                "sha256": _sha256(tp_sol / "Main.lean"),
                "loc": 4,
            }
        ],
        "lean_version": "Lean (version 4.35.0-rc2)",
        "target_decl": "Solution.other",
        "challenge_decl": "TargetProp",
        "resolved_proof_decl": "Solution.other",
        "resolved_goal_decl": "TargetProp",
        "axioms": [],
        "sorry_count": 0,
        "comparator_pass": True,
        "leanchecker_pass": True,
        "elapsed_ms": 100,
        "timestamp_utc": "2026-12-14T23:00:00Z",
    }
    tp_rec_path = tmp_path / "tp_receipt.json"
    tp_rec_path.write_text(json.dumps(tp_rec), encoding="utf-8")
    # Without explicit trusted CLI --challenge-decl, live replay MUST NOT read challenge_decl from receipt!
    tp_auth_no_cd = _issue_ed25519_clearance_args(tmp_path, tp_chal, "Solution.other", "pub-tp-nocd")
    monkeypatch.setenv("AR_V6_VERIFY_ARGS", json.dumps(tp_auth_no_cd))
    with pytest.raises(ValueError, match="live verifier replay rejected"):
        publish_bundle(
            challenge=tp_chal,
            solution=tp_sol,
            receipt_path=tp_rec_path,
            verifier_bin=vbin,
            out_dir=tmp_path / "tp_untrusted_pub",
        )
    assert not (tmp_path / "tp_untrusted_pub" / "explorer.html").exists()
    # With explicit trusted --challenge-decl TargetProp, publish succeeds cleanly!
    tp_auth_cd = _issue_ed25519_clearance_args(
        tmp_path, tp_chal, "Solution.other", "pub-tp-cd", challenge_decl="TargetProp"
    )
    monkeypatch.setenv("AR_V6_VERIFY_ARGS", json.dumps(tp_auth_cd))
    tp_ok_out = tmp_path / "tp_trusted_pub"
    publish_bundle(
        challenge=tp_chal,
        solution=tp_sol,
        receipt_path=tp_rec_path,
        challenge_decl="TargetProp",
        verifier_bin=vbin,
        out_dir=tp_ok_out,
    )
    assert (tp_ok_out / "explorer.html").is_file()
    monkeypatch.setenv("AR_V6_VERIFY_ARGS", json.dumps(pos_auth_args))

    # Codex R4 P0-4 case 1: challenge_decl MUST be a strictly non-empty string matching byte-for-byte
    # in BOTH supplied and live receipts (reject missing, null, empty, whitespace in EITHER receipt!).
    valid_live = _make_valid_pos_receipt(chal, sol)
    missing_live_cd = _make_valid_pos_receipt(chal, sol)
    missing_live_cd.pop("challenge_decl", None)

    for bad_cd_label, bad_cd_val, omit_key in (
        ("missing", None, True),
        ("null", None, False),
        ("empty", "", False),
        ("whitespace", "   ", False),
    ):
        bad_sup = _make_valid_pos_receipt(chal, sol)
        if omit_key:
            bad_sup.pop("challenge_decl", None)
        else:
            bad_sup["challenge_decl"] = bad_cd_val
        # Even when live receipt ALSO omits challenge_decl (exact Codex R4 in-memory repro!), MUST reject!
        with pytest.raises(ValueError, match="challenge_decl"):
            _assert_receipts_match(bad_sup, missing_live_cd)
        # Against valid live receipt, MUST reject!
        with pytest.raises(ValueError, match="challenge_decl"):
            _assert_receipts_match(bad_sup, valid_live)
        # Symmetric: valid supplied vs missing/null/empty/whitespace live receipt MUST reject!
        with pytest.raises(ValueError, match="challenge_decl"):
            _assert_receipts_match(valid_live, bad_sup)

        bad_cd_path = tmp_path / f"bad_cd_{bad_cd_label}.json"
        bad_cd_path.write_text(json.dumps(bad_sup), encoding="utf-8")
        bad_cd_out = tmp_path / f"bad_cd_out_{bad_cd_label}"
        with pytest.raises(ValueError, match="challenge_decl"):
            publish_bundle(
                challenge=chal,
                solution=sol,
                receipt_path=bad_cd_path,
                verifier_bin=vbin,
                out_dir=bad_cd_out,
            )
        assert not (bad_cd_out / "explorer.html").exists()

    # Trailing whitespace mismatch on challenge_decl MUST fail byte-for-byte check!
    ws_mismatch_sup = _make_valid_pos_receipt(chal, sol)
    ws_mismatch_sup["challenge_decl"] = "Challenge.v6_pos_target "
    with pytest.raises(ValueError, match="challenge_decl"):
        _assert_receipts_match(ws_mismatch_sup, valid_live)

    # Codex R4 P0-4 case 2: 3 same-named theorems Solution.A.x / Solution.B.x / Solution.C.x in one file
    # MUST receive globally unique DAG node IDs, and target_decl=Solution.B.x vs resolved_proof_decl=Solution.C.x
    # MUST be REJECTED via direct node object identity!
    r4_chal = tmp_path / "R4Challenge.lean"
    r4_chal.write_text("namespace Challenge\ndef goal : Prop := 1 = 1\nend Challenge\n", encoding="utf-8")
    r4_sol = tmp_path / "R4Sol"
    r4_sol.mkdir()
    (r4_sol / "Main.lean").write_text(
        "import Challenge\n"
        "namespace Solution.A\n"
        "theorem x : 1 = 1 := rfl\n"
        "end Solution.A\n"
        "namespace Solution.B\n"
        "theorem x : 1 = 1 := rfl\n"
        "end Solution.B\n"
        "namespace Solution.C\n"
        "theorem x : 1 = 1 := rfl\n"
        "end Solution.C\n",
        encoding="utf-8",
    )
    r4_dag = parse_lemma_dag(
        r4_chal,
        r4_sol,
        target_decl="Solution.B.x",
        resolved_proof_decl="Solution.B.x",
        resolved_goal_decl="Challenge.goal",
    )
    r4_ids = [n["id"] for n in r4_dag["nodes"]]
    assert len(r4_ids) == len(set(r4_ids)), f"duplicate DAG node IDs: {r4_ids}"
    by_qual = {n["qual_name"]: n for n in r4_dag["nodes"]}
    assert {"Solution.A.x", "Solution.B.x", "Solution.C.x"}.issubset(by_qual.keys())
    assert len({by_qual["Solution.A.x"]["id"], by_qual["Solution.B.x"]["id"], by_qual["Solution.C.x"]["id"]}) == 3
    assert by_qual["Solution.B.x"]["is_target"] is True
    assert by_qual["Solution.A.x"]["is_target"] is False
    assert by_qual["Solution.C.x"]["is_target"] is False

    # Exact Codex R4 exploit: target_decl=Solution.B.x with resolved_proof_decl=Solution.C.x MUST raise!
    with pytest.raises(ValueError, match="target_decl_mismatch"):
        parse_lemma_dag(
            r4_chal,
            r4_sol,
            target_decl="Solution.B.x",
            resolved_proof_decl="Solution.C.x",
            resolved_goal_decl="Challenge.goal",
        )
    with pytest.raises(ValueError, match="target_decl_mismatch"):
        parse_lemma_dag(
            r4_chal,
            r4_sol,
            target_decl="Solution.C.x",
            resolved_proof_decl="Solution.B.x",
            resolved_goal_decl="Challenge.goal",
        )

    # Multi-file same-stem collision (Solution/Sub1/Main.lean & Solution/Sub2/Main.lean both defining root `y`)
    # MUST also produce globally unique DAG node IDs!
    r4_multi_sol = tmp_path / "R4MultiSol"
    (r4_multi_sol / "Sub1").mkdir(parents=True)
    (r4_multi_sol / "Sub2").mkdir(parents=True)
    (r4_multi_sol / "Sub1" / "Main.lean").write_text("theorem y : 1 = 1 := rfl\n", encoding="utf-8")
    (r4_multi_sol / "Sub2" / "Main.lean").write_text(
        "theorem y : 1 = 1 := rfl\nnamespace Solution\ntheorem goal : 1 = 1 := rfl\nend Solution\n",
        encoding="utf-8",
    )
    r4_multi_dag = parse_lemma_dag(r4_chal, r4_multi_sol, target_decl="Solution.goal", resolved_proof_decl="Solution.goal")
    r4_multi_ids = [n["id"] for n in r4_multi_dag["nodes"]]
    assert len(r4_multi_ids) == len(set(r4_multi_ids)), f"duplicate multi-file DAG node IDs: {r4_multi_ids}"

    # 3. Malformed evolution history missing best_fitness MUST be rejected (zero synthetic 0.0!).
    bad_evo = {"problem": "delsarte_kissing", "history": [{"generation": 0}]}
    bad_evo_path = tmp_path / "bad_evo.json"
    bad_evo_path.write_text(json.dumps(bad_evo), encoding="utf-8")
    with pytest.raises(ValueError, match="best_fitness"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=valid_rec_path,
            verifier_bin=vbin,
            evolution_log=bad_evo_path,
            out_dir=tmp_path / "bad_evo_pub",
        )
    dag_ok = parse_lemma_dag(chal, sol, target_decl="v6_pos_target")
    with pytest.raises(ValueError, match="best_fitness"):
        build_explorer_html(
            title="Bad Evo",
            receipt=_make_valid_pos_receipt(chal, sol),
            dag=dag_ok,
            evolution=bad_evo,
        )
    with pytest.raises(ValueError, match="best_fitness"):
        render_fig_evolution(bad_evo, None, tmp_path / "bad_evo.pdf")

    # 4. Tampered Solution.lean whose SHA-256 doesn't match receipt MUST be rejected!
    tampered_sol = tmp_path / "TamperedSol"
    tampered_sol.mkdir()
    (tampered_sol / "Helper.lean").write_text((sol / "Helper.lean").read_text(encoding="utf-8"), encoding="utf-8")
    (tampered_sol / "Main.lean").write_text(
        (sol / "Main.lean").read_text(encoding="utf-8") + "\n-- tampered!\n", encoding="utf-8"
    )
    tampered_out = tmp_path / "tampered_pub"
    with pytest.raises(ValueError, match="SHA-256 mismatch"):
        publish_bundle(
            challenge=chal,
            solution=tampered_sol,
            receipt_path=valid_rec_path,
            verifier_bin=vbin,
            out_dir=tampered_out,
        )
    assert not (tampered_out / "explorer.html").exists()

    # 5. Direct symlink inside Solution/ AND ancestor-chain symlink on out_dir MUST be rejected!
    sym_sol = tmp_path / "SymSolPub"
    sym_sol.mkdir()
    (sym_sol / "Helper.lean").symlink_to(sol / "Helper.lean")
    (sym_sol / "Main.lean").write_text((sol / "Main.lean").read_text(encoding="utf-8"), encoding="utf-8")
    with pytest.raises(ValueError, match="symlink"):
        parse_lemma_dag(chal, sym_sol, target_decl="v6_pos_target")
    with pytest.raises(ValueError, match="symlink"):
        publish_bundle(
            challenge=chal,
            solution=sym_sol,
            receipt_path=valid_rec_path,
            verifier_bin=vbin,
            out_dir=tmp_path / "sym_pub",
        )
    real_out_parent = tmp_path / "real_out_parent"
    real_out_parent.mkdir()
    link_out_parent = tmp_path / "link_out_parent"
    link_out_parent.symlink_to(real_out_parent)
    with pytest.raises(ValueError, match="symlink"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=valid_rec_path,
            verifier_bin=vbin,
            out_dir=link_out_parent / "pub_out",
        )

    # P1-6 R3 closure: symlinked verifier_bin AND symlinked child artifact inside out_dir MUST be rejected!
    sym_vbin = tmp_path / "sym_pub_ar_v6"
    sym_vbin.symlink_to(vbin)
    with pytest.raises(ValueError, match="symlink"):
        publish_bundle(
            challenge=chal,
            solution=sol,
            receipt_path=valid_rec_path,
            verifier_bin=sym_vbin,
            out_dir=tmp_path / "sym_vbin_pub",
        )

    outside_target = tmp_path / "outside_sentinel.txt"
    outside_target.write_text("DO_NOT_OVERWRITE", encoding="utf-8")
    for child_name in ("audit-receipt.json", "explorer.html", "paper.tex", "fig_dag.pdf"):
        child_out = tmp_path / f"sym_child_{child_name.replace('.', '_')}"
        child_out.mkdir()
        (child_out / child_name).symlink_to(outside_target)
        with pytest.raises(ValueError, match="symlink"):
            publish_bundle(
                challenge=chal,
                solution=sol,
                receipt_path=valid_rec_path,
                verifier_bin=vbin,
                out_dir=child_out,
            )
        assert outside_target.read_text(encoding="utf-8") == "DO_NOT_OVERWRITE"

    # 6. Omitting --evolution-log & --telemetry-db MUST render honest empty state (SEC-12:
    #    zero fabricated fitness curves, zero synthetic parabola, zero fake latency fallback, real UTC date!).
    no_evo_out = tmp_path / "no_evo_pub"
    publish_bundle(
        challenge=chal,
        solution=sol,
        receipt_path=valid_rec_path,
        verifier_bin=vbin,
        out_dir=no_evo_out,
        title="Honest Empty Trajectory Test",
    )
    html_txt = (no_evo_out / "explorer.html").read_text(encoding="utf-8")
    tex_txt = (no_evo_out / "paper.tex").read_text(encoding="utf-8")
    assert "No evolution trajectory recorded for this proof bundle" in html_txt
    assert "No telemetry events recorded for this proof bundle" in html_txt
    assert "No evolution trajectory recorded for this proof bundle" in tex_txt
    assert "n/a (no telemetry recorded)" in tex_txt
    assert "December 14, 2026" not in tex_txt
    assert "a=2, b=-1" not in tex_txt
    assert "t(1-t)(a-b)^2" not in tex_txt
    assert "UTC}" in tex_txt
    assert "146.5" not in html_txt
    assert "145.2" not in html_txt


def test_p110_python_telemetry_atomic_transaction(tmp_path: pathlib.Path) -> None:
    db = tmp_path / "atomic_tel.db"
    # Seed an existing run with total_cost_usd = 0.0 and inject a failure trigger on lemma_events.
    upsert_run(db, run_id="atomic-run", track="track1", problem_id="p5", total_cost_usd=0.0)
    conn = connect(db)
    try:
        conn.execute(
            """
            CREATE TRIGGER fail_lemma_insert
            BEFORE INSERT ON lemma_events
            BEGIN
                SELECT RAISE(ABORT, 'injected_lemma_event_failure');
            END;
            """
        )
    finally:
        conn.close()

    with pytest.raises(sqlite3.IntegrityError, match="injected_lemma_event_failure"):
        log_event(
            db,
            {
                "run_id": "atomic-run",
                "track": "track1",
                "problem_id": "p5",
                "wave": 2,
                "stage": "verify",
                "cost_usd": 2.0,
            },
        )

    # Brand-new run_id must also roll back completely without leaving an orphan runs row!
    with pytest.raises(sqlite3.IntegrityError, match="injected_lemma_event_failure"):
        log_event(
            db,
            {
                "run_id": "orphan-run",
                "track": "track1",
                "problem_id": "p5",
                "wave": 1,
                "stage": "verify",
                "cost_usd": 5.0,
            },
        )

    check_conn = connect(db)
    try:
        row = check_conn.execute(
            "SELECT total_cost_usd, waves_completed FROM runs WHERE run_id = ?", ("atomic-run",)
        ).fetchone()
        assert row is not None
        assert float(row["total_cost_usd"]) == 0.0
        assert int(row["waves_completed"]) == 0
        orphan = check_conn.execute("SELECT COUNT(*) FROM runs WHERE run_id = ?", ("orphan-run",)).fetchone()[0]
        assert int(orphan) == 0
        ev_cnt = check_conn.execute("SELECT COUNT(*) FROM lemma_events").fetchone()[0]
        assert int(ev_cnt) == 0
    finally:
        check_conn.close()
    assert not jsonl_path_for(db).exists()


def test_publish_bundle_and_playwright_audit(
    tmp_path: pathlib.Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    chal = CTRL_DIR / "pos_mathlib_dag/Challenge.lean"
    sol = CTRL_DIR / "pos_mathlib_dag/Solution"
    vbin = _resolve_verifier_bin()
    assert vbin.is_file(), f"missing compiled verifier binary: {vbin}"
    monkeypatch.setenv(
        "AR_V6_VERIFY_ARGS",
        json.dumps(_issue_ed25519_clearance_args(tmp_path, chal, "v6_pos_target", "pub-pw-ctrl")),
    )
    dag = parse_lemma_dag(chal, sol, target_decl="v6_pos_target")
    assert dag["node_count"] >= 6
    assert dag["edge_count"] >= 5

    db = tmp_path / "pub_tel.db"
    log_event(
        db,
        {
            "run_id": "pub-test",
            "track": "track1",
            "problem_id": "v6_pos_target",
            "stage": "verify",
            "source": "verifier",
            "sorry_before": 0,
            "sorry_after": 0,
            "repl_latency_ms": 210.0,
            "comparator_pass": True,
            "loc_before": 60,
            "loc_after": 60,
        },
    )
    log_event(
        db,
        {
            "run_id": "pub-test",
            "track": "track2",
            "problem_id": "delsarte_kissing_d5",
            "stage": "alphaevolve_search",
            "repl_latency_ms": 420.0,
            "comparator_pass": False,
        },
    )
    assert build_report(db)["proved_units"] == 1
    evo_path = tmp_path / "evo.json"
    run_evolution(problem="delsarte_kissing", dim=5, generations=3, pop_size=6, out_path=evo_path)

    receipt_path = tmp_path / "receipt.json"
    receipt_path.write_text(json.dumps(_make_valid_pos_receipt(chal, sol)), encoding="utf-8")

    pub_dir = tmp_path / "bundle"
    res = publish_bundle(
        challenge=chal,
        solution=sol,
        receipt_path=receipt_path,
        verifier_bin=vbin,
        out_dir=pub_dir,
        title="Unit Test Publication Bundle",
        telemetry_db=db,
        evolution_log=evo_path,
        screenshot=True,
    )
    assert pathlib.Path(res["explorer_html"]).is_file()
    assert pathlib.Path(res["paper_pdf"]).is_file()
    assert pathlib.Path(res["screenshot"]).is_file()
    html_txt = pathlib.Path(res["explorer_html"]).read_text(encoding="utf-8")
    assert "alphaevolve_search" in html_txt
    tex_txt = pathlib.Path(res["paper_tex"]).read_text(encoding="utf-8")
    assert "December 14, 2026" not in tex_txt
    pdf_bytes = pathlib.Path(res["paper_pdf"]).read_bytes()
    assert pdf_bytes.startswith(b"%PDF-")
    assert len(re.findall(rb"/Type\s*/Page\b", pdf_bytes)) >= 2

    audit = audit_explorer_html(pathlib.Path(res["explorer_html"]))
    assert audit["viewports"]["desktop"]["console_errors"] == 0
    assert audit["viewports"]["mobile"]["scrollWidth"] <= audit["viewports"]["mobile"]["innerWidth"]


def test_t07_dnd_parity_vectors_match_go() -> None:
    """P2-01: Python DND matching MUST match Go on 100% of research/v6/dnd_parity_vectors.json."""
    reg = load_dnd_registry()
    vec_path = REPO_ROOT / "research/v6/dnd_parity_vectors.json"
    doc = json.loads(vec_path.read_text(encoding="utf-8"))
    assert doc["schema_version"] == "ar-v6.dnd-parity.v1"
    assert len(doc["vectors"]) >= 30
    for vec in doc["vectors"]:
        hit = match_dnd(vec["query"], reg)
        got_blocked = hit is not None
        assert got_blocked is vec["blocked"], (
            f"DND parity mismatch for {vec['query']!r}: got blocked={got_blocked} ({hit}), want {vec['blocked']}"
        )
        if vec["blocked"] and vec.get("entry_id"):
            assert hit is not None and hit["id"] == vec["entry_id"], (
                f"DND entry_id mismatch for {vec['query']!r}: got {hit}, want {vec['entry_id']}"
            )
    # Explicit wowii-conj-402 check.
    wow_hit = match_dnd("wowii-conj-402", reg)
    assert wow_hit is not None and wow_hit["id"] == "wowii-conj-402"


def test_t07_erdos36_record_bound_and_runner_wave_and_honest_figures(
    tmp_path: pathlib.Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    import engine.v6.evolve.evaluators as ev_mod

    # 1. SEC-13: _eval_erdos36 certifies ONLY when max_overlap strictly improves registered record bound.
    reg_upper = erdos36_registered_upper_bound()
    assert reg_upper == Fraction("0.380854891578882760")
    ev36 = FormalConjectureWitnessEvaluator(problem_id="fc-erdos-0036", dim=6, params={"bins": 6})
    res_plain = ev36.evaluate([0.5] * 6)
    actual_overlap = Fraction(res_plain.rational_cert["exact_max_overlap"])
    assert actual_overlap > reg_upper
    assert res_plain.certified is False
    assert res_plain.lean_cert_source == ""

    # Exact equality (max_overlap == record_upper) MUST NOT certify (strict '<' required).
    monkeypatch.setattr(ev_mod, "erdos36_registered_upper_bound", lambda: actual_overlap)
    res_eq = ev36.evaluate([0.5] * 6)
    assert res_eq.certified is False
    assert res_eq.rational_cert["strictly_improves_record"] is False

    # Strict improvement (max_overlap < record_upper) certifies cleanly.
    monkeypatch.setattr(ev_mod, "erdos36_registered_upper_bound", lambda: actual_overlap + Fraction(1, 1000))
    res_better = ev36.evaluate([0.5] * 6)
    assert res_better.certified is True
    assert res_better.rational_cert["strictly_improves_record"] is True
    assert "exact_mean_half" in res_better.lean_cert_source

    # 2. P2-02: runner.py MUST log explicit loop wave number (NOT generations count!).
    db = tmp_path / "wave_tel.db"
    run_evolution(
        problem="formal_conjecture_witness",
        dim=6,
        generations=3,
        pop_size=4,
        seed=99,
        telemetry_db=db,
        run_id="wave-check",
        track="track3",
        problem_id="fc-erdos-0036",
        wave=7,
        params={"bins": 6},
    )
    rep = build_report(db)
    assert len(rep["events"]) == 1
    assert rep["events"][0]["wave"] == 7

    # 3. SEC-12: figures.py empty state renders cleanly without synthetic parabola, and paper.py uses UTC timestamp.
    empty_geo = tmp_path / "fig_geometry_empty.pdf"
    render_fig_geometry(None, None, empty_geo)
    assert empty_geo.is_file() and empty_geo.read_bytes().startswith(b"%PDF-")
    fig_src = (REPO_ROOT / "engine/v6/publish/figures.py").read_text(encoding="utf-8")
    assert "a_val, b_val = 2.0, -1.0" not in fig_src
    assert "Exact Convexity Gap Profile" not in fig_src

    chal = CTRL_DIR / "pos_mathlib_dag/Challenge.lean"
    sol = CTRL_DIR / "pos_mathlib_dag/Solution"
    dag = parse_lemma_dag(chal, sol, target_decl="v6_pos_target")
    tex = render_paper_tex(
        title="Honest Paper Test",
        receipt=_make_valid_pos_receipt(chal, sol),
        dag=dag,
        telemetry=None,
        evolution=None,
    )
    assert "December 14, 2026" not in tex
    assert "ar-v6 verify" not in tex
    assert "n/a (no telemetry recorded)" in tex
    assert f"\\date{{{datetime.now(timezone.utc).strftime('%Y-%m-%d')}" in tex

    # P2-2 & P2-3: compressor rejects archive_replay receipts; explorer drops residual t(1-t)(a-b)^2;
    # empty-events telemetry dict renders fig_evolution without efficiency suptitle.
    from engine.v6.compressor import _receipt_is_strictly_verified

    ok_rec = {
        "status": "verified",
        "comparator_pass": True,
        "leanchecker_pass": True,
        "sandbox_enforced": True,
        "sorry_count": 0,
        "target_decl": "v6_pos_target",
    }
    assert _receipt_is_strictly_verified(ok_rec, "v6_pos_target") is True
    assert _receipt_is_strictly_verified({**ok_rec, "outcome": "archive_replay"}, "v6_pos_target") is False

    exp_html = build_explorer_html(
        title="Honest Explorer Test",
        receipt=_make_valid_pos_receipt(chal, sol),
        dag=dag,
        telemetry=None,
        evolution=None,
    )
    assert "t(1-t)(a-b)^2" not in exp_html

    empty_evo = tmp_path / "fig_evo_empty_tel.pdf"
    render_fig_evolution(None, {"total_events": 0, "tactic_cascade_hit_rate": 0.0, "avg_compression_ratio": 1.0}, empty_evo)
    assert empty_evo.is_file() and empty_evo.read_bytes().startswith(b"%PDF-")


def test_t05_sandbox_minimal_root_canary_isolation_and_fail_closed(
    tmp_path: pathlib.Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    import os
    import time

    # 1. Verify minimal-root bwrap arg invariants (never --ro-bind / /, never /home or repo root).
    stage_tmp = tmp_path / "sbx_tmp"
    stage_tmp.mkdir()
    monkeypatch.setenv("LEAN_NUM_THREADS", "2")
    monkeypatch.setenv("AR_T05_SECRET_ENV_CANARY", "DO_NOT_LEAK_TO_SANDBOX")
    args = build_bwrap_args(
        SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
        "/usr/bin/env",
    )
    for required_flag in (
        "--unshare-net",
        "--unshare-ipc",
        "--unshare-uts",
        "--unshare-pid",
        "--die-with-parent",
        "--new-session",
        "--clearenv",
    ):
        assert required_flag in args
    assert ["--tmpfs", "/"] == args[args.index("--tmpfs") : args.index("--tmpfs") + 2]
    for i in range(len(args) - 2):
        if args[i] in ("--ro-bind", "--bind"):
            assert args[i + 1] not in ("/", "/home", "/etc", str(pathlib.Path.home()), str(REPO_ROOT))
    assert "LEAN_NUM_THREADS" in args and "2" in args

    # Invalid LEAN_NUM_THREADS must be dropped cleanly.
    monkeypatch.setenv("LEAN_NUM_THREADS", "0;id")
    bad_thr_args = build_bwrap_args(
        SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
        "/usr/bin/env",
    )
    assert "LEAN_NUM_THREADS" not in bad_thr_args
    monkeypatch.delenv("LEAN_NUM_THREADS", raising=False)

    # Forbidden host binds MUST fail closed.
    for forbidden_dir in ("/", "/home", "/etc", str(pathlib.Path.home()), str(REPO_ROOT)):
        assert is_forbidden_host_bind(forbidden_dir) is True
        with pytest.raises(SandboxError, match="forbidden"):
            build_bwrap_args(SandboxSpec(ro_binds=(forbidden_dir,)), "/usr/bin/true")

    # 2. Live host $HOME canary ENOENT isolation via both /bin/sh AND direct Lean inside sandbox.py!
    canary = pathlib.Path.home() / f".ar_t05_home_canary_{os.getpid()}_{time.time_ns()}.txt"
    canary_secret = "HOST_HOME_CANARY_SECRET_T05_9911"
    canary.write_text(canary_secret, encoding="utf-8")
    try:
        sh_res = run_sandboxed_tool(
            SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
            "/bin/sh",
            ["-c", 'cat "$1"; env', "--", str(canary)],
            timeout=15.0,
        )
        assert sh_res.sandbox_enforced is True
        assert canary_secret not in sh_res.stdout
        assert canary_secret not in sh_res.stderr
        assert "No such file" in sh_res.stderr
        assert "DO_NOT_LEAK_TO_SANDBOX" not in sh_res.stdout

        # Direct Lean execution inside sandbox.py (bypassing static screen to prove kernel bwrap isolation!):
        # attempts to read $HOME canary via both IO.FS.readFile and include_str MUST fail with ENOENT.
        lean_ctx = resolve_sandboxed_lean_context(REPO_ROOT / "verification/lean")
        probe_src_dir = tmp_path / "lean_canary_src"
        probe_src_dir.mkdir()
        probe_file = probe_src_dir / "ReadCanary.lean"
        probe_file.write_text(
            f'#eval IO.println (include_str "{canary}")\n',
            encoding="utf-8",
        )
        lean_res = run_sandboxed_tool(
            SandboxSpec(
                work_dir=str(stage_tmp),
                tmp_dir=str(stage_tmp),
                lean_path=lean_ctx.lean_path,
                sysroot=lean_ctx.sysroot,
                ro_binds=(*lean_ctx.ro_binds, str(probe_src_dir)),
                rw_binds=(str(stage_tmp),),
            ),
            lean_ctx.lean_bin,
            [str(probe_file)],
            timeout=30.0,
        )
        assert lean_res.returncode != 0
        assert canary_secret not in (lean_res.stdout + lean_res.stderr)
        assert "no such file" in (lean_res.stdout + lean_res.stderr).lower()
    finally:
        canary.unlink(missing_ok=True)

    # 3. Missing bwrap MUST fail closed immediately (NEVER fall back to host execution!).
    missing_bwrap = tmp_path / "does_not_exist_bwrap"
    with pytest.raises(SandboxError, match="bwrap"):
        run_sandboxed_tool(
            SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
            "/bin/true",
            bwrap_override=missing_bwrap,
        )
    simple_lean = tmp_path / "Simple.lean"
    simple_lean.write_text("theorem ok : 1 = 1 := rfl\n", encoding="utf-8")
    with pytest.raises(SandboxError, match="bwrap"):
        check_lean_file(simple_lean, bwrap_override=missing_bwrap)
    with pytest.raises(SandboxError, match="bwrap"):
        repair_file(simple_lean, tmp_path / "SimpleOut.lean", bwrap_override=missing_bwrap)
    with pytest.raises(SandboxError, match="bwrap"):
        LeanLSPClient(bwrap_override=missing_bwrap)

    # 4. Explicit timeout + process-group kill MUST kill hung children promptly.
    with pytest.raises(SandboxTimeoutError, match="timed out"):
        run_sandboxed_tool(
            SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
            "/bin/sh",
            ["-c", "sleep 30 & wait"],
            timeout=0.5,
        )


def test_t05_apollo_and_lsp_reject_eval_and_forbidden_meta_before_compile(
    tmp_path: pathlib.Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    # 1. build_lean_env must use minimal scrubbed env (never os.environ.copy()).
    monkeypatch.setenv("AR_T05_HOST_SECRET_TOKEN", "SUPER_SECRET_VALUE")
    _, env = build_lean_env()
    assert "AR_T05_HOST_SECRET_TOKEN" not in env
    assert env["LAKE_NO_CACHE"] == "true"
    assert "LEAN_PATH" in env

    # 2. '#eval IO.println "PWN_CANARY"' + side-effect marker MUST be rejected pre-compile
    #    in APOLLO repair_file, CLI, check_lean_file, and LeanLSPClient.inspect_goals!
    pwn_marker = tmp_path / "pwn_executed.txt"
    evil_lean = tmp_path / "EvilEval.lean"
    evil_lean.write_text(
        '#eval IO.println "PWN_CANARY"\n'
        f'#eval IO.FS.writeFile "{pwn_marker}" "PWNED"\n'
        "theorem t : 1 = 1 := by sorry\n",
        encoding="utf-8",
    )
    out_lean = tmp_path / "EvilOut.lean"

    with pytest.raises(StaticForbiddenError, match="meta_exec"):
        repair_file(evil_lean, out_lean)
    assert not out_lean.exists()
    assert not pwn_marker.exists()

    with pytest.raises(StaticForbiddenError, match="meta_exec"):
        check_lean_file(evil_lean)
    assert not pwn_marker.exists()

    with LeanLSPClient() as lsp:
        with pytest.raises(StaticForbiddenError, match="meta_exec"):
            lsp.inspect_goals(evil_lean)
    assert not pwn_marker.exists()

    # CLI must also exit non-zero and never emit PWN_CANARY or execute side effects.
    proc = subprocess.run(
        [
            sys.executable,
            "-B",
            "-m",
            "engine.v6.apollo_cascade",
            "--file",
            str(evil_lean),
            "--out",
            str(out_lean),
        ],
        cwd=str(REPO_ROOT),
        capture_output=True,
        text=True,
        timeout=30,
    )
    assert proc.returncode != 0
    assert "PWN_CANARY" not in proc.stdout
    assert "APOLLO_REJECTED" in proc.stderr
    assert not out_lean.exists()
    assert not pwn_marker.exists()

    # 3. Comprehensive pre-compile forbidden construct matrix (including interpolated strings).
    forbidden_samples = [
        ("same-line initialize", 'def x := 1 initialize IO.println "pwn"', "meta_exec"),
        ("builtin_initialize", "builtin_initialize x ← pure 1", "meta_exec"),
        ("axiom", "private axiom bogus : False", "axiom"),
        ("elab", 'local elab "foo" : command => pure ()', "meta_exec"),
        ("elab_rules", "elab_rules | `(t) => pure ()", "meta_exec"),
        ("run_cmd", "open Lean in run_cmd pure ()", "meta_exec"),
        ("run_elab", "def x := 1 run_elab pure ()", "meta_exec"),
        ("include_str", 'def s := include_str "/etc/passwd"', "include_str"),
        ("interp include_str", 'def s := s!"{include_str "/etc/passwd"}"', "include_str"),
        ("interp native_decide", 'def s := m!"val {by native_decide}"', "native_decide"),
        ("syntax", 'syntax "c" : command', "meta_exec"),
        ("macro", 'macro "c" : command => pure ()', "meta_exec"),
        ("macro_rules", "macro_rules | `(x) => `(y)", "meta_exec"),
        ("meta_attr", "@[command_elab myCmd] def f := 1", "meta_attr"),
        ("unsafe", "unsafe def u : Nat := 0", "unsafe"),
        ("partial", "partial def p (n : Nat) : Nat := p n", "partial"),
        ("partial_fixpoint", "def pf (n : Nat) : Option Nat := pf n partial_fixpoint", "partial"),
        ("implemented_by", "@[implemented_by foo] def bar := 1", "implemented_by"),
        ("extern", '@[extern "c_fn"] opaque f : Nat', "extern"),
        ("native_decide", "theorem nd : 1 = 1 := by native_decide", "native_decide"),
    ]
    for label, snippet, expected_tag in forbidden_samples:
        with pytest.raises(StaticForbiddenError, match=expected_tag):
            assert_static_safe(snippet, allow_sorry=True, label=label)

    # Interpolated sorry is detected, while escaped \{sorry\} and comments are ignored.
    sc_interp, _ = scan_static_forbidden('def s := s!"{sorry}"')
    assert sc_interp == 1
    assert len(extract_sorry_holes('def s := s!"{sorry}"')) == 1
    sc_esc, forb_esc = scan_static_forbidden(
        '-- #eval sorry axiom\ndef a := s!"literal \\{sorry\\} \\{include_str\\}"\n'
    )
    assert sc_esc == 0 and forb_esc == []

    # allow_sorry=True permits APOLLO holes while allow_sorry=False rejects them.
    broken_src = (CTRL_DIR / "apollo_demo/Broken.lean").read_text(encoding="utf-8")
    assert assert_static_safe(broken_src, allow_sorry=True) == 5
    with pytest.raises(StaticForbiddenError, match="sorry"):
        assert_static_safe(broken_src, allow_sorry=False)


def test_t05_sec18_sequential_fallback_iterative_and_strict_sorry_decrease(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    import engine.v6.apollo_cascade as ac

    # 1. Live sandboxed Lean test: 2-hole file verifies `current` updates iteratively
    #    after hole 0 is filled so hole 1 is checked against the updated `current`!
    two_hole_src = (
        "theorem h0 (n : Nat) : n + 0 = n := by\n"
        "  sorry\n\n"
        "theorem h1 (a b : Nat) (h : a + 2 ≤ b) : a < b := by\n"
        "  sorry\n"
    )
    seen_candidates: list[tuple[int, str]] = []
    real_check = ac.check_lean_file

    def _spy_check(lean_file: pathlib.Path, **kwargs: object) -> dict[str, object]:
        txt = lean_file.read_text(encoding="utf-8")
        seen_candidates.append((len(extract_sorry_holes(txt)), txt))
        return real_check(lean_file, **kwargs)

    monkeypatch.setattr(ac, "check_lean_file", _spy_check)
    winners, hits, attempts, elapsed_ms = _run_sequential_fallback(two_hole_src, [0, 1])
    assert winners == {0: "rfl", 1: "omega"}
    assert hits == 2
    assert attempts >= 2
    assert elapsed_ms >= 0.0
    # After hole 0 succeeded with `rfl`, EVERY check for hole 1 MUST contain 0 remaining
    # `sorry` holes (proving `current` was updated iteratively instead of resetting to `source`!).
    assert any(sorry_cnt == 0 and "rfl" in src and "omega" in src for sorry_cnt, src in seen_candidates)
    # Specifically, the final accepted candidate must have 0 sorrys and both `rfl` and `omega`.
    last_cnt, last_src = seen_candidates[-1]
    assert last_cnt == 0
    assert "rfl" in last_src and "omega" in last_src

    # 2. Strict decrease guard: if a candidate tactic fails to decrease sorry count
    #    (e.g. contains `sorry`), fallback MUST NOT accept it even if Lean returns ok=True!
    monkeypatch.setattr(ac, "CHEAP_TACTIC_CASCADE", ("sorry", "rfl"))
    monkeypatch.setattr(
        ac,
        "check_lean_file",
        lambda _f, **_kw: {"ok": True, "elapsed_ms": 1.0, "diagnostics": []},
    )
    w2, h2, a2, _ = _run_sequential_fallback("theorem t : 1 = 1 := by\n  sorry\n", [0])
    # "sorry" tactic must be rejected for not strictly decreasing sorry count; "rfl" accepted.
    assert w2 == {0: "rfl"}
    assert h2 == 1
    assert a2 == 2


def test_t05_stage5b_regressions_lexer_binds_truncation_and_forged_stderr(
    tmp_path: pathlib.Path,
) -> None:
    # P2-1: trailing newline MUST be rejected by LEAN_NUM_THREADS regex (\Z, not $).
    assert sanitize_lean_num_threads("2") == "2"
    assert sanitize_lean_num_threads("2\n") is None
    assert sanitize_lean_num_threads("0") is None

    # P1-1: Unicode / `!` / `?` / `»` identifier primes and raw-string lookbehind MUST NOT desync!
    p1_1_payloads = [
        ("alpha-prime", 'def α\' (c : Char) : Char := c\ndef a := α\' \'"\'\n#eval IO.println "PWN_CANARY"\n-- "\n'),
        ("subscript-prime", 'def x₁\' (c : Char) : Char := c\ndef a := x₁\' \'"\'\naxiom evil : False\n-- "\n'),
        ("bang-prime", 'def f!\' (c : Char) : Char := c\ndef a := f!\' \'"\'\ntheorem t : 1 = 1 := by native_decide\n-- "\n'),
        ("quest-prime", 'def f?\' (c : Char) : Char := c\ndef a := f?\' \'"\'\ntheorem t : 1 = 2 := by sorry\n-- "\n'),
        ("guillemet-prime", 'def «f»\' (c : Char) : Char := c\ndef a := «f»\' \'"\'\n#eval IO.println "PWN_CANARY"\n-- "\n'),
        ("alpha-raw-prefix", 'def a := αr"\\""\n#eval IO.println "PWN_CANARY"\n-- "\n'),
    ]
    for label, src in p1_1_payloads:
        with pytest.raises(StaticForbiddenError):
            assert_static_safe(src, allow_sorry=False, label=label)
    # Full end-to-end live check: α' '"' + #eval MUST be rejected by check_lean_file and repair_file!
    alpha_file = tmp_path / "AlphaPrimeDesync.lean"
    alpha_file.write_text(p1_1_payloads[0][1], encoding="utf-8")
    with pytest.raises(StaticForbiddenError, match="meta_exec"):
        check_lean_file(alpha_file, allow_sorry=False)
    alpha_out = tmp_path / "AlphaOut.lean"
    with pytest.raises(StaticForbiddenError, match="meta_exec"):
        repair_file(alpha_file, alpha_out)
    assert not alpha_out.exists()

    # P1-2: guillemet meta-attributes, multiline / multi-arg interpolated strings, unbalanced brace
    # desync, and direct kernel axioms (sorryAx / Lean.ofReduceBool / Lean.trustCompiler).
    p1_2_payloads = [
        ("guil-command-elab", '@[«command_elab» Lean.Parser.Command.check] def e := 0\n', "meta_attr"),
        ("guil-init", "attribute [«init»] myInit\n", "meta_attr"),
        ("guil-impl-by", "@[«implemented_by» impl] def target : Nat := 0\n", "implemented_by"),
        ("guil-extern", '@[«extern» "c_fn"] opaque ext : Nat\n', "extern"),
        ("guil-sorryAx", "theorem fake : False := «sorryAx» False false\n", "sorry_ax"),
        ("bare-sorryAx", "theorem fake : False := sorryAx False false\n", "sorry_ax"),
        ("ofReduceBool", "def orb := Lean.ofReduceBool\n", "of_reduce_bool"),
        ("trustCompiler", "def tc := Lean.trustCompiler\n", "trust_compiler"),
        (
            "multiline-dbg-trace-nd",
            'def bad : Nat := dbg_trace\n  "{let _ : 1 = 1 := (by native_decide); (0 : Nat)}"\n  0\n',
            "native_decide",
        ),
        (
            "custom-macro-braces",
            'def bad := customMacro "{let _ : 1 = 1 := (by native_decide); (0 : Nat)}"\n',
            "native_decide",
        ),
        (
            "unbalanced-brace-desync",
            'def s := "{"\n#eval IO.println "PWN"\ndef t := "}"\n',
            "meta_exec",
        ),
    ]
    for label, src, expected_tag in p1_2_payloads:
        with pytest.raises(StaticForbiddenError, match=expected_tag):
            assert_static_safe(src, allow_sorry=True, label=label)

    for label, src in (
        ("multiline-dbg-trace-sorry", 'def bad : Nat := dbg_trace\n  "{(sorry : Nat)}"\n  0\n'),
        ("multiline-println-sorry", 'def bad := println!\n  "{(sorry : Nat)}"\n'),
        ("multiline-throwError-sorry", 'def bad := throwError\n  "{(sorry : Nat)}"\n'),
        ("throwErrorAt-sorry", 'def bad := throwErrorAt stx "{(sorry : Nat)}"\n'),
    ):
        sc, _ = scan_static_forbidden(src)
        assert sc >= 1, f"{label} missed sorry"
        with pytest.raises(StaticForbiddenError, match="sorry"):
            assert_static_safe(src, allow_sorry=False, label=label)

    # P1-4: symlinked binds, relative binds, sensitive subpaths, and ancestors MUST fail closed!
    stage_tmp = tmp_path / "stage_p14"
    stage_tmp.mkdir()
    link_etc = tmp_path / "link_etc"
    link_etc.symlink_to("/etc")
    link_home = tmp_path / "link_home"
    link_home.symlink_to(pathlib.Path.home())

    for bad_bind in (
        str(link_etc),
        str(link_home),
        "/etc/ssh",
        "/etc/passwd",
        "/root",
        "/root/.bashrc",
        "/proc",
        "/sys",
        str(pathlib.Path.home() / ".ssh"),
        str(pathlib.Path.home() / ".elan"),
        str(pathlib.Path.home() / ".elan/bin"),
        str(pathlib.Path.home() / ".elan/toolchains"),
        str(REPO_ROOT / ".git"),
        str(REPO_ROOT.parent),
    ):
        assert is_forbidden_host_bind(bad_bind) is True, bad_bind
        with pytest.raises(SandboxError):
            build_bwrap_args(SandboxSpec(ro_binds=(bad_bind,)), "/usr/bin/true")

    # Relative paths MUST fail closed in build_bwrap_args and run_sandboxed_tool.
    for rel_bind in (".", "..", "relative/subdir"):
        with pytest.raises(SandboxError, match="relative"):
            build_bwrap_args(SandboxSpec(ro_binds=(rel_bind,)), "/usr/bin/true")

    # Live run_sandboxed_tool with symlink-to-/etc and symlink-to-$HOME MUST raise SandboxError!
    with pytest.raises(SandboxError, match="symlink"):
        run_sandboxed_tool(
            SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), ro_binds=(str(link_etc),), rw_binds=(str(stage_tmp),)),
            "/bin/sh",
            ["-c", "true"],
            timeout=10.0,
        )
    with pytest.raises(SandboxError, match="symlink"):
        run_sandboxed_tool(
            SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), ro_binds=(str(link_home),), rw_binds=(str(stage_tmp),)),
            "/bin/sh",
            ["-c", "true"],
            timeout=10.0,
        )

    # Active custom lean_root MUST also be rejected as a bind target!
    custom_lr = tmp_path / "custom_lean_root"
    custom_lr.mkdir()
    assert is_forbidden_host_bind(custom_lr, lean_root=custom_lr) is True
    with pytest.raises(SandboxError, match="forbidden"):
        build_bwrap_args(
            SandboxSpec(lean_root=str(custom_lr), ro_binds=(str(custom_lr),)),
            "/usr/bin/true",
        )

    # P2-6: Forged 'bwrap:' stderr prefix from a sandboxed child must NOT trigger SandboxError!
    forged_res = run_sandboxed_tool(
        SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
        "/bin/sh",
        ["-c", 'echo "bwrap: forged failure" >&2; exit 1'],
        timeout=10.0,
    )
    assert forged_res.sandbox_enforced is True
    assert forged_res.returncode == 1
    assert "bwrap: forged failure" in forged_res.stderr

    # P2-6: max_output_bytes overflow must terminate child and return output_truncated=True!
    trunc_res = run_sandboxed_tool(
        SandboxSpec(work_dir=str(stage_tmp), tmp_dir=str(stage_tmp), rw_binds=(str(stage_tmp),)),
        "/bin/sh",
        ["-c", "while true; do echo AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA; done"],
        timeout=10.0,
        max_output_bytes=1024,
    )
    assert trunc_res.sandbox_enforced is True
    assert trunc_res.output_truncated is True
    assert len(trunc_res.stdout.encode("utf-8")) <= 1024

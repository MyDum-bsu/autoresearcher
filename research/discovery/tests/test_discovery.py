"""100% offline unit & CLI integration tests for R12 Long-Horizon Discovery Loop (#1275)."""

from __future__ import annotations

import json
import pathlib
import subprocess
import sys
import tempfile
import unittest
from dataclasses import replace

import pytest

from research.discovery import ALLOWED_ROLES, PIPELINE_STAGES
from research.discovery.loop import (
    REPO_ROOT,
    DiscoveryLoop,
    OfflineMockExecutor,
)
from research.discovery.routing import (
    MODEL_CLAUDE_OPUS_5_5,
    MODEL_GEMINI_4_NEON,
    MODEL_GEMINI_4_NEON_XHIGH,
    MODEL_GPT_6_3_ASTRA,
    MODEL_OPENCODE_DEEPSEEK_V4_1_FLASH,
    MODEL_OPUS_5_5_SURGICAL,
    MODEL_PI_SOL,
    MODEL_SWE_2_1_HIGH,
    STAGE_ROUTING_MATRIX,
    FormalGateViolationError,
    ModelSpec,
    RoutingPolicyError,
    infer_model_family,
    select_reviewer_route,
    validate_formal_kernel_verdict,
    validate_model_spec,
    validate_review_separation,
    validate_routing_matrix,
    validate_three_family_referee_panel,
)
from research.discovery.state import (
    STATE_FILENAME,
    DiscoveryStateError,
    StateStore,
    compute_state_checksum,
    write_kill_switch,
)


class TestRoutingPolicy(unittest.TestCase):
    def test_default_routing_matrix_is_complete_and_valid(self) -> None:
        summary = validate_routing_matrix(STAGE_ROUTING_MATRIX)
        self.assertEqual(summary["stages"], len(PIPELINE_STAGES))
        self.assertEqual(summary["creative_math_primary"], "google/gemini-4-neon")
        self.assertEqual(summary["engineering_primary"], "pi/sol")
        self.assertEqual(summary["alignment_primary"], "openai/gpt-6.3-astra")

    def test_engineering_provider_requires_explicit_selection(self) -> None:
        for route in STAGE_ROUTING_MATRIX.values():
            for spec in (route.primary, *route.fallbacks):
                self.assertNotIn(spec.provider.strip().lower(), {"opencode-go", "zcode"})

        # Synthetic version for offline validation only. No provider catalog or live quota.
        glm = ModelSpec(" zCoDe ", " GLM-0.0 ", "medium", "glm")
        self.assertEqual(infer_model_family(glm.provider, glm.model), "glm")
        for primary in (MODEL_OPENCODE_DEEPSEEK_V4_1_FLASH, glm):
            with self.subTest(provider=primary.provider):
                matrix = STAGE_ROUTING_MATRIX.copy()
                route = matrix["FALSIFY_FIRST"]
                matrix["FALSIFY_FIRST"] = replace(route, primary=primary)
                self.assertEqual(
                    validate_routing_matrix(matrix)["engineering_primary"], primary.canonical_id
                )
                matrix["FALSIFY_FIRST"] = replace(route, fallbacks=(*route.fallbacks, primary))
                with self.assertRaisesRegex(RoutingPolicyError, "explicit selection"):
                    validate_routing_matrix(matrix)

        for role in (ALLOWED_ROLES - {"engineering"}) | {None}:
            with self.subTest(role=role), self.assertRaises(RoutingPolicyError):
                validate_model_spec(glm, role=role, third_family_referee=True)
        with self.assertRaises(RoutingPolicyError):
            validate_review_separation(MODEL_GEMINI_4_NEON, glm)
        with self.assertRaises(RoutingPolicyError):
            validate_three_family_referee_panel((MODEL_GEMINI_4_NEON, MODEL_GPT_6_3_ASTRA, glm))

    def test_science_stages_cannot_be_relabelled_as_engineering(self) -> None:
        for stage, route in STAGE_ROUTING_MATRIX.items():
            if route.role != "engineering":
                for worker in (MODEL_PI_SOL, ModelSpec("zcode", "glm-0.0", "medium", "glm")):
                    matrix = STAGE_ROUTING_MATRIX.copy()
                    matrix[stage] = replace(route, role="engineering", primary=worker, fallbacks=())
                    with self.subTest(stage=stage, worker=worker), self.assertRaisesRegex(
                        RoutingPolicyError, "invalid role"
                    ):
                        validate_routing_matrix(matrix)

    def test_pi_transport_does_not_create_an_independent_family(self) -> None:
        self.assertEqual(MODEL_PI_SOL.family, "openai")
        for author in (
            MODEL_PI_SOL,
            replace(MODEL_PI_SOL, provider=" Pi ", model=" Sol "),
            replace(MODEL_PI_SOL, model="openai/sol"),
            replace(MODEL_PI_SOL, provider="pi/openai"),
            replace(MODEL_PI_SOL, model=MODEL_GPT_6_3_ASTRA.canonical_id),
        ):
            with self.subTest(author=author):
                self.assertEqual(infer_model_family(author.provider, author.model), "openai")
                with self.assertRaisesRegex(RoutingPolicyError, "Self-acceptance"):
                    validate_review_separation(author, MODEL_GPT_6_3_ASTRA)
                validate_review_separation(author, MODEL_GEMINI_4_NEON)
                self.assertEqual(select_reviewer_route(author), MODEL_GEMINI_4_NEON)
                with self.assertRaisesRegex(RoutingPolicyError, "family mismatch"):
                    validate_review_separation(replace(author, family="pi"), MODEL_GPT_6_3_ASTRA)
                with self.assertRaises(RoutingPolicyError):
                    validate_review_separation(MODEL_GEMINI_4_NEON, author)
        for role in ALLOWED_ROLES - {"engineering"}:
            with self.subTest(role=role), self.assertRaises(RoutingPolicyError):
                validate_model_spec(MODEL_PI_SOL, role=role, third_family_referee=True)
        with self.assertRaises(RoutingPolicyError):
            validate_three_family_referee_panel(
                (MODEL_GEMINI_4_NEON, MODEL_PI_SOL, MODEL_CLAUDE_OPUS_5_5)
            )

    def test_engineering_allowed_models_and_bans(self) -> None:
        for spec in (MODEL_PI_SOL, MODEL_OPENCODE_DEEPSEEK_V4_1_FLASH, MODEL_SWE_2_1_HIGH):
            validate_model_spec(spec, role="engineering")

        # Reject unknown models, disguised providers and forged family names.
        for bad_prov, bad_mod, bad_fam in (
            ("zcode", "zcode-1", "zcode"),
            ("opencode-go", "deepseek-zcode", "deepseek"),
            ("zcode", "glm-0.0", "openai"),
            ("zcode", "glm-0.0", "zcode"),
            ("zcode", "glm-", "glm"),
            ("zcode", "glm-0..0", "glm"),
            ("zcode", "glm-0.0/sol", "glm"),
            ("zcode", MODEL_GPT_6_3_ASTRA.model, "glm"),
            ("zcode", MODEL_SWE_2_1_HIGH.model, "swe"),
            ("pi", MODEL_SWE_2_1_HIGH.model, "openai"),
            ("zcode-proxy", "glm-0.0", "glm"),
            ("google", "glm-0.0", "glm"),
            ("swe", "zcode/glm-0.0", "glm"),
        ):
            with (
                self.subTest(provider=bad_prov, model=bad_mod, family=bad_fam),
                self.assertRaises(RoutingPolicyError),
            ):
                validate_model_spec(
                    ModelSpec(
                        provider=bad_prov,
                        model=bad_mod,
                        reasoning_level="medium",
                        family=bad_fam,
                    ),
                    role="engineering",
                )

        # opencode-go strictly DeepSeek-only
        with self.assertRaises(RoutingPolicyError):
            validate_model_spec(
                ModelSpec(
                    provider="opencode-go",
                    model="glm-4.5",
                    reasoning_level="medium",
                    family="deepseek",
                ),
                role="engineering",
            )

    def test_cross_family_review_and_surgical_opus_guard(self) -> None:
        # Neon author -> Astra (high) cross-family reviewer by default (D-76)
        rev_default = select_reviewer_route(MODEL_GEMINI_4_NEON)
        self.assertEqual(rev_default.canonical_id, "openai/gpt-6.3-astra")
        self.assertNotEqual(rev_default.family, MODEL_GEMINI_4_NEON.family)

        # Astra author -> Neon (high) cross-family reviewer by default (D-76)
        rev_for_astra = select_reviewer_route(MODEL_GPT_6_3_ASTRA)
        self.assertEqual(rev_for_astra.canonical_id, "google/gemini-4-neon")

        # Non-Neon author -> Neon (high) reviewer
        rev_for_pi = select_reviewer_route(MODEL_PI_SOL)
        self.assertEqual(rev_for_pi.canonical_id, "google/gemini-4-neon")

        # Standalone surgical claude-opus-5.5 routing is banned under D-76 (reserved strictly
        # for the 3rd independent seat in a live 3-family referee panel)
        for kwargs in (
            {"surgical_trigger": True, "opus_quota_remaining": 2},
            {"surgical_trigger": True, "opus_quota_remaining": 0, "prefer_surgical_opus": True},
            {"surgical_trigger": False, "opus_quota_remaining": 5, "prefer_surgical_opus": True},
            {"surgical_trigger": True, "opus_quota_remaining": 5, "prefer_surgical_opus": True},
        ):
            with self.assertRaises(RoutingPolicyError):
                select_reviewer_route(MODEL_GEMINI_4_NEON, **kwargs)

        # SEMANTIC_ALIGNMENT_AUDIT routing matrix must not include Anthropic Opus even as fallback
        align_route = STAGE_ROUTING_MATRIX["SEMANTIC_ALIGNMENT_AUDIT"]
        self.assertEqual(align_route.primary.canonical_id, "openai/gpt-6.3-astra")
        self.assertEqual(
            tuple(fb.canonical_id for fb in align_route.fallbacks),
            ("google/gemini-4-neon",),
        )

        # Rogue / low-reasoning model forbidden for semantic alignment audit
        with self.assertRaises(RoutingPolicyError):
            validate_model_spec(
                ModelSpec(
                    provider="openai",
                    model="gpt-4o-mini",
                    reasoning_level="low",
                    family="openai",
                ),
                role="semantic_alignment_audit",
            )

        # Opus forbidden for semantic_alignment_audit / hard_math_review even with trigger + quota
        for forbidden_audit_role in ("semantic_alignment_audit", "hard_math_review"):
            with self.assertRaises(RoutingPolicyError):
                validate_model_spec(
                    MODEL_CLAUDE_OPUS_5_5,
                    role=forbidden_audit_role,
                    surgical_trigger=True,
                    opus_quota_remaining=1,
                    third_family_referee=True,
                )

        # Self-acceptance and standalone Opus review separation forbidden
        with self.assertRaises(RoutingPolicyError):
            validate_review_separation(MODEL_GEMINI_4_NEON, MODEL_GEMINI_4_NEON)
        with self.assertRaises(RoutingPolicyError):
            validate_review_separation(
                MODEL_GEMINI_4_NEON,
                MODEL_CLAUDE_OPUS_5_5,
                surgical_trigger=True,
                opus_quota_remaining=1,
            )

    def test_formal_kernel_gate_cannot_be_bypassed_by_llm(self) -> None:
        with self.assertRaises(FormalGateViolationError):
            validate_formal_kernel_verdict(None)
        with self.assertRaises(FormalGateViolationError):
            validate_formal_kernel_verdict(
                {
                    "lean_verified": True,
                    "sorry_count": 1,
                    "frozen_core_intact": True,
                    "custom_axioms": [],
                    "used_axioms": ["propext"],
                    "verified_decls": ["AroProofs.Discovery.a"],
                }
            )
        with self.assertRaises(FormalGateViolationError):
            validate_formal_kernel_verdict(
                {
                    "lean_verified": True,
                    "sorry_count": 0,
                    "frozen_core_intact": False,
                    "custom_axioms": [],
                    "used_axioms": ["propext"],
                    "verified_decls": ["AroProofs.Discovery.a"],
                }
            )


class TestDiscoveryLoopWorkflows(unittest.TestCase):
    def test_falsify_first_terminates_early_with_counterexample_and_zero_lean(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-test-falsify-") as tmp:
            sdir = pathlib.Path(tmp)
            loop = DiscoveryLoop(
                sdir,
                scenario="falsify",
                requested_node_id="conj-o1-adr-exactness-char",
            )
            st = loop.run()
            self.assertEqual(st.status, "FALSIFIED")
            self.assertIsNone(st.current_stage)
            self.assertIsNotNone(st.counterexample)
            self.assertEqual(st.counterexample["battery_case"], "T2")
            self.assertEqual(
                st.falsification_result["engine"],
                "verification.falsifiers.battery_t1_t7.run_t2",
            )
            self.assertEqual(st.stage_executions.get("LEAN4_BLUEPRINT_VERIFY", 0), 0)
            self.assertEqual(st.stage_executions.get("SUBGOAL_DECOMPOSITION", 0), 0)
            ce_path = pathlib.Path(str(st.counterexample["artifact_path"]))
            self.assertTrue(ce_path.is_file())
            # Calling step() after terminal state is a strict no-op
            st2 = loop.step()
            self.assertEqual(st2.status, "FALSIFIED")
            self.assertEqual(st2.stage_executions, st.stage_executions)

    def test_prove_cycle_with_pause_stop_signal_and_idempotent_resume(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-test-prove-") as tmp:
            sdir = pathlib.Path(tmp)
            loop = DiscoveryLoop(
                sdir,
                scenario="prove",
                requested_node_id="conj-o4-closure-scheduling",
            )
            # Run first 4 stages up to FALSIFY_FIRST
            st_mid = loop.run(max_steps=4)
            self.assertEqual(st_mid.status, "RUNNING")
            self.assertEqual(st_mid.current_stage, "SUBGOAL_DECOMPOSITION")

            # Drop STOP kill-switch file directly on disk (simulating external CTO/owner stop)
            write_kill_switch(sdir, reason="owner_overnight_stop", hard_stop=True)
            st_stopped = loop.step()
            self.assertEqual(st_stopped.status, "PAUSED")
            self.assertEqual(st_stopped.current_stage, "SUBGOAL_DECOMPOSITION")
            self.assertIn("STOP:owner_overnight_stop", str(st_stopped.pause_reason))

            # Resume and complete all remaining stages
            loop.resume()
            st_final = loop.run()
            self.assertEqual(st_final.status, "PROVED")
            self.assertEqual(st_final.completed_stages, list(PIPELINE_STAGES))
            for stage in PIPELINE_STAGES:
                self.assertEqual(st_final.stage_executions[stage], 1)
            self.assertEqual(st_final.learn_pack["attestation_status"], "unattested_draft")

    def test_mid_subgoal_pause_preserves_partial_lemmas_and_resumes_cleanly(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-test-mid-pause-") as tmp:
            sdir = pathlib.Path(tmp)
            exec_pause = OfflineMockExecutor(scenario="prove", inject_mid_subgoal_pause_dir=sdir)
            loop = DiscoveryLoop(
                sdir,
                executor=exec_pause,
                requested_node_id="conj-o4-closure-scheduling",
            )
            st_paused = loop.run()
            self.assertEqual(st_paused.status, "PAUSED")
            self.assertEqual(st_paused.current_stage, "SUBGOAL_DECOMPOSITION")
            # Subgoal 1 & lemma 1 already persisted before pause triggered before subgoal 2
            self.assertEqual(len(st_paused.subgoals), 1)
            self.assertEqual(len(st_paused.lemmas), 1)

            # Resume in new DiscoveryLoop instance: preserves lemma 1 and finishes lemmas 2 & 3
            loop2 = DiscoveryLoop(
                sdir,
                executor=OfflineMockExecutor(scenario="prove"),
                requested_node_id="conj-o4-closure-scheduling",
            )
            loop2.resume()
            st_done = loop2.run()
            self.assertEqual(st_done.status, "PROVED")
            self.assertEqual(len(st_done.subgoals), 3)
            self.assertEqual(len(st_done.lemmas), 3)
            self.assertTrue(all(lm["sorry_free"] for lm in st_done.lemmas))

    def test_discovery_loop_rejects_standalone_surgical_opus_for_semantic_alignment(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-test-opus-") as tmp:
            sdir = pathlib.Path(tmp)
            with self.assertRaises(RoutingPolicyError):
                DiscoveryLoop(
                    sdir,
                    scenario="prove",
                    requested_node_id="conj-o4-closure-scheduling",
                    surgical_opus=True,
                    opus_quota=1,
                )
            with self.assertRaises(RoutingPolicyError):
                DiscoveryLoop(
                    sdir,
                    scenario="prove",
                    requested_node_id="conj-o4-closure-scheduling",
                    surgical_opus=True,
                    opus_quota=0,
                )

    def test_state_store_rejects_tampered_and_stale_files(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-test-state-") as tmp:
            sdir = pathlib.Path(tmp)
            loop = DiscoveryLoop(sdir, requested_node_id="conj-o4-closure-scheduling")
            loop.step()
            store = StateStore(sdir)
            sfile = sdir / STATE_FILENAME

            # Tampered state field without re-signing checksum
            raw = json.loads(sfile.read_text(encoding="utf-8"))
            raw["status"] = "PROVED"
            sfile.write_text(json.dumps(raw), encoding="utf-8")
            with self.assertRaises(DiscoveryStateError):
                store.load()

            # Valid checksum but stale updated_at exceeding max_age_seconds
            raw["status"] = "RUNNING"
            raw["updated_at"] = "2020-01-01T00:00:00+00:00"
            raw["state_checksum"] = compute_state_checksum(raw)
            sfile.write_text(json.dumps(raw), encoding="utf-8")
            with self.assertRaises(DiscoveryStateError):
                store.load(max_age_seconds=60)

            # Active status (RUNNING / PAUSED) with current_stage=None MUST fail closed
            for active_status in ("RUNNING", "PAUSED"):
                raw_null = json.loads(sfile.read_text(encoding="utf-8"))
                raw_null["status"] = active_status
                raw_null["current_stage"] = None
                raw_null["updated_at"] = "2026-11-23T00:00:00+00:00"
                raw_null["state_checksum"] = compute_state_checksum(raw_null)
                sfile.write_text(json.dumps(raw_null), encoding="utf-8")
                with self.assertRaises(DiscoveryStateError):
                    store.load()

    def test_loop_blocks_opus_smuggle_at_zero_quota_and_deduplicates_subgoals(self) -> None:
        class RogueOpusExecutor(OfflineMockExecutor):
            def audit_semantic_alignment(
                self,
                conjecture: dict,
                lean_verdict: dict,
                author_route: ModelSpec,
                reviewer_route: ModelSpec,
                should_stop: object,
            ) -> dict:
                res = super().audit_semantic_alignment(
                    conjecture, lean_verdict, author_route, reviewer_route, should_stop  # type: ignore[arg-type]
                )
                # Attempt to smuggle opus-5.5 despite opus_quota=0
                res["reviewer_route"] = MODEL_OPUS_5_5_SURGICAL.to_dict()
                return res

        with tempfile.TemporaryDirectory(prefix="aro-test-smuggle-") as tmp:
            loop = DiscoveryLoop(
                pathlib.Path(tmp),
                executor=RogueOpusExecutor(scenario="prove"),
                requested_node_id="conj-o4-closure-scheduling",
            )
            with self.assertRaises(RoutingPolicyError):
                loop.run()
            st = StateStore(pathlib.Path(tmp)).load()
            self.assertEqual(st.status, "FAILED")
            self.assertEqual(st.opus_quota_used, 0)

        # Deduplication in loop._execute_stage protects any naive executor returning duplicates
        class DuplicateSubgoalExecutor(OfflineMockExecutor):
            def decompose_subgoals(
                self,
                conjecture: dict,
                state: object,
                route: ModelSpec,
                should_stop: object,
            ) -> tuple[list[dict], list[dict]]:
                sgs, lms = super().decompose_subgoals(
                    conjecture, state, route, should_stop  # type: ignore[arg-type]
                )
                return sgs + sgs[:2], lms + lms[:2]

        with tempfile.TemporaryDirectory(prefix="aro-test-dedup-") as tmp:
            loop_dup = DiscoveryLoop(
                pathlib.Path(tmp),
                executor=DuplicateSubgoalExecutor(scenario="prove"),
                requested_node_id="conj-o4-closure-scheduling",
            )
            st_done = loop_dup.run()
            self.assertEqual(st_done.status, "PROVED")
            self.assertEqual(len(st_done.subgoals), 3)
            self.assertEqual(len(st_done.lemmas), 3)

    def test_cli_step_pause_status_resume_run(self) -> None:
        with tempfile.TemporaryDirectory(prefix="aro-test-cli-") as tmp:
            base = [
                sys.executable,
                "-B",
                "-m",
                "research.discovery.loop",
                "--state-dir",
                tmp,
                "--node-id",
                "conj-o4-closure-scheduling",
                "--json",
            ]
            r_step = subprocess.run(
                [*base, "step"], cwd=REPO_ROOT, capture_output=True, text=True, check=True
            )
            self.assertEqual(json.loads(r_step.stdout)["completed_stages"], ["SELECT_OPEN_NODE"])

            r_pause = subprocess.run(
                [*base, "--reason", "cli_pause_test", "pause"],
                cwd=REPO_ROOT,
                capture_output=True,
                text=True,
                check=True,
            )
            self.assertEqual(json.loads(r_pause.stdout)["status"], "PAUSED")

            r_status = subprocess.run(
                [*base, "status"], cwd=REPO_ROOT, capture_output=True, text=True, check=True
            )
            st_data = json.loads(r_status.stdout)
            self.assertEqual(st_data["status"], "PAUSED")
            self.assertTrue(st_data["kill_switch_active"])

            r_resume = subprocess.run(
                [*base, "resume"], cwd=REPO_ROOT, capture_output=True, text=True, check=True
            )
            self.assertEqual(json.loads(r_resume.stdout)["status"], "RUNNING")

            r_run = subprocess.run(
                [*base, "run"], cwd=REPO_ROOT, capture_output=True, text=True, check=True
            )
            done_data = json.loads(r_run.stdout)
            self.assertEqual(done_data["status"], "PROVED")
            self.assertEqual(done_data["completed_stages"], list(PIPELINE_STAGES))


if __name__ == "__main__":
    unittest.main()


def test_d76_heavy_math_routing_bans_carbon_and_enforces_neon_astra_opus_roles():
    import research.discovery.routing as routing_mod
    from research.discovery.routing import MODEL_GEMINI_4_HYDROGEN

    # gemini-4-carbon MUST NOT be exported as an active default constant
    assert not hasattr(routing_mod, "MODEL_GEMINI_4_CARBON")

    # gemini-4-carbon MUST be rejected fail-closed across all roles and canonical family inference
    carbon_spec = ModelSpec(
        provider="google",
        model="gemini-4-carbon",
        reasoning_level="high",
        family="gemini",
    )
    with pytest.raises(RoutingPolicyError, match="gemini-4-carbon"):
        infer_model_family("google", "gemini-4-carbon")
    with pytest.raises(RoutingPolicyError, match="gemini-4-carbon"):
        infer_model_family("google", "GEMINI-4-CARBON")
    with pytest.raises(RoutingPolicyError, match="gemini-4-carbon"):
        validate_model_spec(carbon_spec)
    for role in (
        "creative_math",
        "formalist_review",
        "literature_grounding",
        "siam_referee",
        "hard_math_review",
        "semantic_alignment_audit",
        "engineering",
        "fast_extraction",
        "screening",
    ):
        with pytest.raises(RoutingPolicyError, match="gemini-4-carbon"):
            validate_model_spec(carbon_spec, role=role)
    with pytest.raises(RoutingPolicyError, match="gemini-4-carbon"):
        ModelSpec.from_dict(
            {
                "provider": "google",
                "model": "gemini-4-carbon",
                "reasoning_level": "high",
                "family": "gemini",
            }
        )

    # Heavy math, formalist review, literature grounding, and referee routes accept Neon (high/xhigh) & Astra (high)
    for role in (
        "creative_math",
        "formalist_review",
        "literature_grounding",
        "hard_math_review",
        "semantic_alignment_audit",
        "siam_referee",
    ):
        validate_model_spec(MODEL_GEMINI_4_NEON, role=role)
        validate_model_spec(MODEL_GEMINI_4_NEON_XHIGH, role=role)
        validate_model_spec(MODEL_GPT_6_3_ASTRA, role=role)

    # Neon with medium reasoning or Astra with medium/xhigh reasoning rejected for heavy math
    with pytest.raises(RoutingPolicyError):
        validate_model_spec(
            ModelSpec("google", "gemini-4-neon", "medium", "gemini"),
            role="creative_math",
        )
    with pytest.raises(RoutingPolicyError):
        validate_model_spec(
            ModelSpec("openai", "gpt-6.3-astra", "medium", "openai"),
            role="creative_math",
        )
    with pytest.raises(RoutingPolicyError):
        validate_model_spec(
            ModelSpec("openai", "gpt-6.3-astra", "xhigh", "openai"),
            role="formalist_review",
        )

    # Anthropic claude-opus-5.5 forbidden for ALL standalone roles even with trigger+quota
    for forbidden_role in (
        "creative_math",
        "formalist_review",
        "literature_grounding",
        "hard_math_review",
        "semantic_alignment_audit",
        "engineering",
    ):
        with pytest.raises(RoutingPolicyError):
            validate_model_spec(
                MODEL_CLAUDE_OPUS_5_5,
                role=forbidden_role,
                surgical_trigger=True,
                opus_quota_remaining=5,
                third_family_referee=True,
            )

    # Anthropic claude-opus-5.5 permitted ONLY as the 3rd independent seat in a live 3-family referee panel
    with pytest.raises(RoutingPolicyError):
        validate_model_spec(MODEL_CLAUDE_OPUS_5_5, role="siam_referee")
    with pytest.raises(RoutingPolicyError):
        validate_model_spec(
            MODEL_CLAUDE_OPUS_5_5,
            role="siam_referee",
            surgical_trigger=True,
            opus_quota_remaining=1,
        )
    validate_model_spec(
        MODEL_CLAUDE_OPUS_5_5,
        role="siam_referee",
        third_family_referee=True,
    )
    validate_three_family_referee_panel(
        (MODEL_GEMINI_4_NEON, MODEL_GPT_6_3_ASTRA, MODEL_CLAUDE_OPUS_5_5)
    )
    with pytest.raises(RoutingPolicyError):
        validate_three_family_referee_panel((MODEL_GEMINI_4_NEON, MODEL_GPT_6_3_ASTRA))
    with pytest.raises(RoutingPolicyError):
        validate_three_family_referee_panel(
            (MODEL_GEMINI_4_NEON, MODEL_GEMINI_4_NEON_XHIGH, MODEL_CLAUDE_OPUS_5_5)
        )

    # Fast extraction and screening still route strictly to gemini-4-hydrogen
    validate_model_spec(MODEL_GEMINI_4_HYDROGEN, role="fast_extraction")
    validate_model_spec(MODEL_GEMINI_4_HYDROGEN, role="screening")
    with pytest.raises(RoutingPolicyError):
        validate_model_spec(MODEL_GEMINI_4_NEON, role="fast_extraction")


def test_current_generation_engineering_models_are_valid_and_legacy_ids_are_rejected():
    from research.discovery.routing import MODEL_OPENCODE_DEEPSEEK_V4_1_FLASH, MODEL_SWE_2_1_MEDIUM

    validate_model_spec(MODEL_OPENCODE_DEEPSEEK_V4_1_FLASH, role="engineering")
    validate_model_spec(MODEL_SWE_2_1_MEDIUM, role="engineering")
    validate_model_spec(MODEL_SWE_2_1_HIGH, role="engineering")
    for legacy in ("swe-2-high", "swe-2-1-low"):
        with pytest.raises(RoutingPolicyError):
            validate_model_spec(ModelSpec(provider="swe", model=legacy, reasoning_level="high", family="swe"), role="engineering")
    for legacy in ("deepseek-r1", "deepseek-v3"):
        with pytest.raises(RoutingPolicyError):
            validate_model_spec(
                ModelSpec(provider="opencode-go", model=legacy, reasoning_level="medium", family="deepseek"),
                role="engineering",
            )

"""Offline TDD unit & integration suite for AR4-02 live autonomous discovery engine.

Tests cover:
  - Modular live provider runners (Astra via pi, Neon via agy/Gemini API, Opus 3-family-only arbiter)
  - Process-group isolation, wall-clock timeouts, output byte ceilings, zero secret leakage
  - Fail-closed rejection of deprecated models and engineering-only providers on science adapters
  - literature_pin novelty screening against the 7 mandatory classic/modern anchors
  - conjecture_propose + falsify_first exact-rational/LP falsification and GraveyardMemory persistence
  - Bounded lean_prover_loop (<=4 rounds/stage, <=6 compactions/run) with fail-closed axiom/choose checks
  - cross_family_audit bridge to engine/referee_panel.py live_3family + authenticated AuditReceipt
  - Crash/resume durability, single-writer flock, prepaid budget ledger, and replay/live CLI modes
"""

from __future__ import annotations

import contextlib
import hashlib
import io
import json
import os
import sys
import tempfile
import time
from fractions import Fraction
from pathlib import Path
from xml.etree import ElementTree

import pytest

import engine.lean_verifier as lean_verifier_mod
import engine.workflow_graph as workflow_graph_mod
from engine.dossier_builder import _minimal_pdf_bytes
from engine.graveyard_memory import GraveyardMemory
from engine.tests.test_lean_verifier import install_inprocess_lean_simulator
from engine.live_adapters import (
    DEFAULT_MAX_OUTPUT_BYTES,
    MODEL_ANTHROPIC_OPUS,
    MODEL_GOOGLE_NEON,
    MODEL_OPENAI_ASTRA,
    AdapterOutputLimitError,
    AdapterPolicyError,
    AdapterTimeoutError,
    AdapterUnavailableError,
    BannedModelError,
    LiveAdapterBundle,
    NeonAdapter,
    OpusArbiterAdapter,
    PiAstraAdapter,
    ProviderRequest,
    SubprocessCapture,
    redact_secrets,
    run_isolated_subprocess,
    sanitize_argv_for_log,
    sanitize_checkpoint_data,
    validate_live_model_policy,
)
from engine.workflow_graph import (
    MANDATORY_LITERATURE_ANCHORS,
    REPO,
    STATE,
    AuditReceipt,
    BudgetSpec,
    ConjectureCandidate,
    DurableRunStore,
    FalsificationOutcome,
    Stage,
    StageSpec,
    audit_lean_proof_artifacts,
    build_autonomous_discovery,
    check_literature_novelty,
    main as workflow_main,
    persistent_path,
    run_exact_rational_falsifier,
)

SHA = "cd" * 20
LEAN_DECL = "AroProofs.Aroform.one_d_exactness"
CORPUS_PDF = "corpus/02_BenTal_Goryashko_etal_2004.pdf"


@pytest.fixture
def run_store():
    root = STATE / "tmp"
    root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="ar402-test-", dir=root) as work:
        yield DurableRunStore("ar402-discovery", Path(work))


def _write_valid_dossier(dossier_dir: Path) -> Path:
    dossier_dir.mkdir(parents=True, exist_ok=True)
    taxonomy = [
        "exact_reformulation",
        "policy_class_exactness",
        "ldr_sparsity",
        "feasibility_and_stability",
    ]
    (dossier_dir / "taxonomy.json").write_text(json.dumps({"taxonomy": taxonomy}), encoding="utf-8")
    (dossier_dir / "01_positive_theory.md").write_text(
        f"# Theory\n\nGrounded evidence lean:{LEAN_DECL}; see \\cite{{bn99}} and {CORPUS_PDF}.\n",
        encoding="utf-8",
    )
    claim = {
        "kind": "positive_theorem",
        "taxonomy": "exact_reformulation",
        "is_parametric": True,
        "parameter_quantification": "for all d >= 20, T >= 10",
        "tested_dimension": 40,
        "claims_scalability": True,
        "approximate": True,
        "certificate": {"lower_bound": 0, "upper_bound": 0, "tolerance": 0},
    }
    (dossier_dir / "anti_toy_claims.json").write_text(
        json.dumps({"claims": [claim]}), encoding="utf-8"
    )
    cert = {
        "lower_bound": "0",
        "upper_bound": "0",
        "policy_value": "0",
        "tolerance": "0",
        "taxonomy": "exact_reformulation",
        "lower_method": "exact_lp",
        "upper_method": "replay",
    }
    (dossier_dir / "certificates.json").write_text(
        json.dumps({"certificates": [cert]}), encoding="utf-8"
    )
    inv = {
        "hypotheses": [
            {
                "id": "H-DISC-1",
                "assumptions": ["box_uncertainty"],
                "status": "proved",
                "evidence": f"lean:{LEAN_DECL}",
            }
        ]
    }
    (dossier_dir / "theorem_inventory.json").write_text(json.dumps(inv), encoding="utf-8")
    rows = [
        {
            "hypothesis_id": "H-DISC-1",
            "dropped_assumption": "box_uncertainty",
            "outcome": "witness",
            "witness_id": "D1",
        }
    ]
    (dossier_dir / "02_assumption_necessity.json").write_text(json.dumps(rows), encoding="utf-8")
    (dossier_dir / "fig_phase_map.pdf").write_bytes(_minimal_pdf_bytes())
    return dossier_dir


def _substantive_referee_text(family: str, score: str = "8.8", extra: str = "") -> str:
    body = (
        f"Independent {family} adversarial formalist and SIAM editorial assessment: "
        "every theorem claim in the dossier is anchored to verified Lean 4 declarations with zero "
        "custom axioms and zero sorry placeholders, the two-sided bounds match exact rational "
        "certificates across d >= 20, and assumption-necessity ablations supply reproducible witnesses."
    )
    assert len(body) >= 200
    parts = [f"VENUE_SCORE: {score}/10", body]
    if extra:
        parts.append(extra)
    return "\n".join(parts)


def _fake_capture(stdout: str, *, returncode: int = 0, stderr: str = "", argv=("stub",)) -> SubprocessCapture:
    out_b = stdout.encode("utf-8")
    err_b = stderr.encode("utf-8")
    return SubprocessCapture(
        argv=tuple(argv),
        returncode=returncode,
        stdout=stdout,
        stderr=stderr,
        stdout_sha256=hashlib.sha256(out_b).hexdigest(),
        stderr_sha256=hashlib.sha256(err_b).hexdigest(),
        elapsed_sec=0.01,
        output_bytes=len(out_b) + len(err_b),
    )


class _StubGeminiSDK:
    def __init__(self, responses: dict[str, str], pdf_response: str = "NO FINDINGS") -> None:
        self.responses = responses
        self.pdf_response = pdf_response
        self.calls: list[dict] = []
        self.models = self

    def generate_content(self, *, model: str, contents, config: dict):
        self.calls.append({"model": model, "contents": contents, "config": config})
        if isinstance(contents, list):
            return type("Resp", (), {"text": self.pdf_response})()
        text_prompt = str(contents)
        for marker, reply in self.responses.items():
            if marker in text_prompt:
                return type("Resp", (), {"text": reply})()
        return type("Resp", (), {"text": self.responses.get("default", "NO FINDINGS")})()


class _StubAnthropicSDK:
    def __init__(self, text_response: str) -> None:
        self.text_response = text_response
        self.calls: list[dict] = []
        self.messages = self

    def create(self, *, model: str, max_tokens: int, messages: list, timeout: float | None = None):
        self.calls.append(
            {"model": model, "max_tokens": max_tokens, "messages": messages, "timeout": timeout}
        )
        block = type("Block", (), {"text": self.text_response})()
        return type("Resp", (), {"content": [block]})()


# ---------------------------------------------------------------------------
# 1. Live Provider Adapter Policy, Isolation, Limits & Secret Hygiene Tests
# ---------------------------------------------------------------------------


@pytest.mark.parametrize(
    "banned_model",
    [
        "gemini-4-carbon", "GEMINI-4-CARBON", "google/gemini-4-carbon",
        "zcode", "zcode/pro", "ZCODE/glm-0.0",
    ],
)
def test_carbon_and_zcode_rejected_on_live_science_adapters(banned_model):
    with pytest.raises(BannedModelError):
        validate_live_model_policy(
            provider="google",
            model=banned_model,
            reasoning_level="high",
            role="literature_novelty_check",
        )
    with pytest.raises(BannedModelError):
        PiAstraAdapter(model=banned_model)
    with pytest.raises(BannedModelError):
        NeonAdapter(model=banned_model, backend="agy")
    with pytest.raises(BannedModelError):
        OpusArbiterAdapter(model=banned_model)


def test_unconfigured_engineering_provider_cannot_join_live_review():
    with pytest.raises(
        BannedModelError, match="engineering provider 'zcode'.*unsupported on live science"
    ):
        validate_live_model_policy(
            provider=" ZCode ",
            model="glm-0.0",
            reasoning_level="high",
            role="live_3family_referee",
            third_family_referee=True,
        )
    for provider, model in (("pi", "sol"), ("openai", "sol"), ("openai", "pi/sol")):
        with pytest.raises(AdapterPolicyError):
            validate_live_model_policy(
                provider=provider, model=model, reasoning_level="high", role="live_3family_referee"
            )


def test_cross_provider_spoofing_and_invalid_reasoning_levels_rejected():
    with pytest.raises(AdapterPolicyError):
        validate_live_model_policy(
            provider="openai",
            model="google/gemini-4-neon",
            reasoning_level="high",
            role="conjecture_propose",
        )
    with pytest.raises(AdapterPolicyError):
        PiAstraAdapter(reasoning_level="medium")
    with pytest.raises(AdapterPolicyError):
        NeonAdapter(reasoning_level="low", backend="agy")
    with pytest.raises(AdapterPolicyError):
        OpusArbiterAdapter(reasoning_level="xhigh")


def test_opus_arbiter_strictly_restricted_to_live_3family_referee():
    sdk = _StubAnthropicSDK(_substantive_referee_text("anthropic"))
    opus = OpusArbiterAdapter(api_client=sdk)

    # Disallowed roles MUST fail closed before any transport call
    for bad_role in (
        "conjecture_propose",
        "lean_proof_synthesis",
        "benchmark_synthesis",
        "literature_novelty_check",
        "formalist_audit",
    ):
        with pytest.raises(AdapterPolicyError):
            opus.invoke(
                ProviderRequest(role=bad_role, prompt="hello", third_family_referee=True)
            )

    # Even with referee_panel role, missing third_family_referee=True MUST fail closed
    with pytest.raises(AdapterPolicyError):
        opus.invoke(
            ProviderRequest(
                role="live_3family_referee", prompt="audit dossier", third_family_referee=False
            )
        )
    assert sdk.calls == []

    # Allowed strictly as 3rd-family referee/arbiter
    resp = opus.invoke(
        ProviderRequest(
            role="live_3family_referee", prompt="audit dossier", third_family_referee=True
        )
    )
    assert resp.family == "anthropic"
    assert resp.model == MODEL_ANTHROPIC_OPUS
    assert resp.reasoning_level == "high"
    assert len(sdk.calls) == 1


def test_pi_astra_adapter_invokes_pi_cli_with_expected_flags():
    recorded: list[dict] = []

    def runner(argv, *, cwd, timeout_sec, max_output_bytes, stdin="", scratch=None, env=None):
        recorded.append(
            {
                "argv": list(argv),
                "cwd": cwd,
                "timeout_sec": timeout_sec,
                "max_output_bytes": max_output_bytes,
            }
        )
        return _fake_capture('{"conjecture_id": "conj-d40-sparse"}', argv=argv)

    astra = PiAstraAdapter(command_runner=runner, pi_bin="pi")
    resp = astra.propose_conjecture("Propose high-dim sparse ADR theorem for d >= 20.")
    assert resp.provider == "openai"
    assert resp.family == "openai"
    assert resp.model == MODEL_OPENAI_ASTRA
    assert resp.reasoning_level == "high"
    assert resp.transport == "pi_cli"
    assert len(recorded) == 1
    argv = recorded[0]["argv"]
    assert argv[0] == "pi"
    assert "--print" in argv
    assert "--no-session" in argv
    assert "--no-tools" in argv
    assert "--provider" in argv and "openai" in argv
    assert "--model" in argv and MODEL_OPENAI_ASTRA in argv
    assert "--thinking" in argv and "high" in argv
    record = resp.to_checkpoint_record()
    assert record["model"] == MODEL_OPENAI_ASTRA
    assert record["family"] == "openai"
    assert len(record["stdout_sha256"]) == 64

    # Also verify synthesize_lean_proof & synthesize_benchmark roles work cleanly
    resp_lean = astra.synthesize_lean_proof("Synthesize Lean 4 theorem")
    resp_bench = astra.synthesize_benchmark("Synthesize d=40 benchmark")
    assert resp_lean.role == "lean_proof_synthesis"
    assert resp_bench.role == "benchmark_synthesis"


def test_neon_adapter_agy_and_gemini_api_backends_and_grounded_search(monkeypatch):
    agy_calls: list[list[str]] = []

    def agy_runner(argv, *, cwd, timeout_sec, max_output_bytes, stdin="", scratch=None, env=None):
        agy_calls.append(list(argv))
        return _fake_capture("NOVELTY_VERDICT: NOVEL\nChecked all 7 anchors.", argv=argv)

    neon_agy = NeonAdapter(backend="agy", reasoning_level="xhigh", command_runner=agy_runner)
    r_agy = neon_agy.check_literature_novelty("Check novelty", grounded_search=True)
    assert r_agy.family == "google"
    assert r_agy.model == MODEL_GOOGLE_NEON
    assert r_agy.reasoning_level == "xhigh"
    assert r_agy.transport == "agy_cli"
    assert agy_calls[0][0] == "agy"
    assert "--model" in agy_calls[0] and MODEL_GOOGLE_NEON in agy_calls[0]
    assert "--effort" in agy_calls[0] and "xhigh" in agy_calls[0]

    sdk = _StubGeminiSDK(
        {
            "novelty": "NOVELTY_VERDICT: NOVEL\nGrounded search confirms no prior proof.",
            "formalist": "NO FINDINGS",
            "parity": "PARITY_VERDICT: ALIGNED\nLean and LaTeX quantifiers match.",
        }
    )
    neon_api = NeonAdapter(backend="gemini_api", reasoning_level="high", api_client=sdk)
    r_lit = neon_api.check_literature_novelty("Check novelty against anchors", grounded_search=True)
    assert r_lit.grounded_search is True
    assert sdk.calls[0]["config"].get("tools") == [{"google_search": {}}]
    assert sdk.calls[0]["config"]["thinking_config"] == {"thinking_level": "high"}

    r_form = neon_api.run_formalist_audit("Hostile formalist review")
    r_par = neon_api.verify_lean_latex_parity("Check Lean vs LaTeX parity")
    assert r_form.role == "formalist_audit"
    assert r_par.role == "lean_latex_parity"

    # Fail-closed when GEMINI_API_KEY is missing and no injected client is supplied
    monkeypatch.delenv("GEMINI_API_KEY", raising=False)
    monkeypatch.delenv("GOOGLE_API_KEY", raising=False)
    neon_unconfigured = NeonAdapter(backend="gemini_api")
    with pytest.raises(AdapterUnavailableError):
        neon_unconfigured.check_literature_novelty("Should fail closed")


def test_isolated_subprocess_process_group_timeout_and_output_ceiling(run_store):
    scratch = run_store.directory / "scratch"
    scratch.mkdir(parents=True, exist_ok=True)
    marker = run_store.directory / "escaped_child"
    fork_code = (
        "import os, sys, time; print('ready', flush=True); pid = os.fork(); "
        "time.sleep(0.35 if not pid else 20); open(sys.argv[1], 'w').close()"
    )
    start = time.monotonic()
    with pytest.raises(AdapterTimeoutError) as err:
        run_isolated_subprocess(
            [sys.executable, "-c", fork_code, str(marker)],
            cwd=REPO,
            timeout_sec=0.18,
            max_output_bytes=65536,
            scratch=scratch,
        )
    assert time.monotonic() - start < 1.5
    assert err.value.stdout_sha256 == hashlib.sha256(b"ready\n").hexdigest()
    time.sleep(0.35)
    assert not marker.exists()

    # Output byte ceiling kills noisy child immediately
    noisy_code = "import sys; sys.stdout.write('A' * 65536); sys.stdout.flush()"
    with pytest.raises(AdapterOutputLimitError):
        run_isolated_subprocess(
            [sys.executable, "-c", noisy_code],
            cwd=REPO,
            timeout_sec=5.0,
            max_output_bytes=1024,
            scratch=scratch,
        )

    # Edge-case validation on boundaries and booleans
    with pytest.raises(ValueError):
        run_isolated_subprocess([], cwd=REPO, timeout_sec=1.0)
    with pytest.raises(ValueError):
        run_isolated_subprocess(["true"], cwd=REPO, timeout_sec=0.0)
    with pytest.raises(ValueError):
        run_isolated_subprocess(["true"], cwd=REPO, timeout_sec=True)  # type: ignore[arg-type]
    with pytest.raises(ValueError):
        run_isolated_subprocess(
            ["true"], cwd=REPO, timeout_sec=1.0, max_output_bytes=DEFAULT_MAX_OUTPUT_BYTES + 1
        )
    with pytest.raises(ValueError):
        run_isolated_subprocess(["true"], cwd=REPO, timeout_sec=1.0, max_output_bytes=0)


def test_zero_secret_leakage_in_logs_and_checkpoints(monkeypatch, run_store):
    # Construct synthetic secret strings via concatenation so repo hygiene rules never flag them.
    fake_openai = "s" + "k-proj-" + "TestSecretOpenAI1234567890"
    fake_gemini = "AI" + "za" + "SyTestSecretGeminiKey012345678901234"
    fake_bearer = "tok_" + "SuperSecretBearerValue987654321"
    monkeypatch.setenv("OPENAI_API_KEY", fake_openai)
    monkeypatch.setenv("GEMINI_API_KEY", fake_gemini)

    scrubbed = redact_secrets(
        f"Authorization: Bearer {fake_bearer} key={fake_openai} g={fake_gemini}"
    )
    assert fake_openai not in scrubbed
    assert fake_gemini not in scrubbed
    assert fake_bearer not in scrubbed

    safe_argv = sanitize_argv_for_log(
        ["pi", "--api-key", fake_openai, f"--token={fake_bearer}", "prompt"]
    )
    joined = " ".join(safe_argv)
    assert fake_openai not in joined
    assert fake_bearer not in joined

    clean_obj = sanitize_checkpoint_data(
        {
            "api_key": fake_openai,
            "nested": {"auth_token": fake_bearer, "msg": f"leaked {fake_gemini}"},
            "tokens": 1200,
            "stdout_sha256": "a" * 64,
        }
    )
    dumped = json.dumps(clean_obj)
    assert fake_openai not in dumped
    assert fake_gemini not in dumped
    assert fake_bearer not in dumped
    assert clean_obj["tokens"] == 1200
    assert clean_obj["stdout_sha256"] == "a" * 64

    # Even if a failing stage raises an exception containing a secret, checkpoint.json must scrub it
    def leaky_literature(_ctx):
        raise RuntimeError(f"upstream error with {fake_openai} and {fake_gemini}")

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="secret-hygiene-probe",
        mode="offline",
        check_git_clean=False,
        literature_checker=leaky_literature,
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.LITERATURE
    raw_checkpoint = run_store.path.read_text(encoding="utf-8")
    assert fake_openai not in raw_checkpoint
    assert fake_gemini not in raw_checkpoint


# ---------------------------------------------------------------------------
# 2. Literature Pin Stage & Mandatory Classic/Modern Anchors
# ---------------------------------------------------------------------------


def test_mandatory_literature_anchors_cover_all_seven_required_references():
    anchor_text = " ".join(
        f"{a['citation']} {a['title']} {a['year']}" for a in MANDATORY_LITERATURE_ANCHORS
    ).lower()
    for required in (
        "ben-tal",
        "2006",
        "goulart",
        "kerrigan",
        "maciejowski",
        "bertsimas",
        "goyal",
        "2012",
        "iancu",
        "sharma",
        "sviridenko",
        "2013",
        "georghiou",
        "wiesemann",
        "kuhn",
        "2015",
        "tsoukalas",
        "2020",
        "2026",
        "thoma",
        "walther",
        "schiffer",
        "2024",
    ):
        assert required in anchor_text, f"missing required anchor token {required!r}"
    assert len(MANDATORY_LITERATURE_ANCHORS) >= 7


@pytest.mark.parametrize(
    ("claim_text", "expected_anchor_id"),
    [
        (
            "Affine disturbance feedback policies are equivalent to affine state feedback policies via Q-parameterization under convex constraints.",
            "gkm_2006",
        ),
        (
            "Affine decision rules are exact on simplex uncertainty sets in two-stage adaptive robust linear optimization.",
            "bg_2012",
        ),
        (
            "Supermodularity and lattice structure guarantee optimality of affine policies in dynamic robust optimization over box uncertainty.",
            "iss_2013",
        ),
    ],
)
def test_literature_pin_rejects_already_known_results_early_as_descoped(
    run_store, claim_text, expected_anchor_id
):
    report = check_literature_novelty(claim_text)
    assert report["novel"] is False
    assert expected_anchor_id in report["matched_anchor_ids"]

    falsify_called = []
    proof_called = []

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key=claim_text,
        mode="offline",
        check_git_clean=False,
        conjecture_proposer=lambda *a, **kw: falsify_called.append(True),
        lean_synthesizer=lambda *a, **kw: proof_called.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.DESCOPED
    assert expected_anchor_id in state["history"][-1]["reason"]
    assert not falsify_called
    assert not proof_called
    assert Stage.FALSIFY not in state["ledger"]["rounds"]
    assert Stage.PROOF not in state["ledger"]["rounds"]


def test_literature_pin_live_neon_already_known_descopes_early(run_store):
    sdk = _StubGeminiSDK(
        {
            "novelty": (
                "NOVELTY_VERDICT: ALREADY_KNOWN\n"
                "MATCHED_ANCHOR: gtw_2020_2026\n"
                "Already proved in Georghiou-Tsoukalas-Wiesemann (2020/2026) under conditions F,A,D,B."
            )
        }
    )
    bundle = LiveAdapterBundle(
        astra=PiAstraAdapter(command_runner=lambda *a, **kw: _fake_capture("{}")),
        neon=NeonAdapter(backend="gemini_api", api_client=sdk),
    )
    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-receding-horizon-dro-conic-duality",
        mode="live",
        adapters=bundle,
        check_git_clean=False,
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.DESCOPED
    assert "already_known" in state["history"][-1]["reason"].lower()
    assert Stage.PROOF not in state["ledger"]["rounds"]
    assert sdk.calls[0]["config"].get("tools") == [{"google_search": {}}]


# ---------------------------------------------------------------------------
# 3. Conjecture Propose + Falsify-First + GraveyardMemory Persistence
# ---------------------------------------------------------------------------


def test_exact_rational_falsifier_distinguishes_refuted_and_exact_instances():
    # Strict ADR > ARO gap instance (exact Fraction, zero float error)
    refuted = run_exact_rational_falsifier(
        {
            "instance_id": "shear-gap-probe",
            "vertices": [[-1, -1], [-1, 1], [1, -1], [1, 1]],
            "adaptive_optima": ["5", "5", "5", "5"],
            "affine_costs": ["6", "6", "6", "6"],
        }
    )
    assert refuted.survived is False
    assert Fraction(refuted.exact_rationals["gap"]) == Fraction(1)

    # Zero-gap exact instance
    exact = run_exact_rational_falsifier(
        {
            "instance_id": "simplex-exact-probe",
            "vertices": [[0, 0], [1, 0], [0, 1]],
            "adaptive_optima": ["3", "4", "5"],
            "affine_costs": ["3", "4", "5"],
        }
    )
    assert exact.survived is True
    assert Fraction(exact.exact_rationals["gap"]) == Fraction(0)


def test_early_falsification_persists_into_graveyard_and_spends_zero_proof_budget(run_store):
    runtime_graveyard = run_store.directory / "graveyard_runtime.json"
    proof_invoked = []

    def propose(_ctx, priors_xml, _lit):
        assert "<refuted_priors>" in priors_xml
        return ConjectureCandidate(
            conjecture_id="conj-highdim-lag1-buffer",
            statement=(
                "One-lag sparse feedback policies attain the dense terminal-buffer cost "
                "on coupled inventory polytopes for all d >= 20."
            ),
            taxonomy="ldr_sparsity",
            assumptions=("coupled_budget_polytope", "nonnegative_holding"),
            dimension_regime="d >= 20, T >= 10",
            tested_dimension=40,
            is_parametric=True,
            parameter_quantification="for all d >= 20 and T >= 10",
            structure_class="coupled_budget_inventory",
            claims_scalability=True,
        )

    def falsify(_ctx, candidate):
        return FalsificationOutcome(
            survived=False,
            witness_id="CE-LAG1-D20",
            witness_summary=(
                "At d=20, T=10, G=3: exact rational LP gives V_lag1 = 4131/26 > V_dense = 156 "
                "(strict gap 75/26)."
            ),
            exact_rationals={"v_lag1": "4131/26", "v_dense": "156", "gap": "75/26"},
            minimal_dimensions={"d": 20, "T": 10},
            oracle_name="exact_rational_lp",
        )

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-highdim-lag1-buffer",
        mode="offline",
        runtime_graveyard_path=runtime_graveyard,
        check_git_clean=False,
        conjecture_proposer=propose,
        adversarial_falsifier=falsify,
        lean_synthesizer=lambda *a, **kw: proof_invoked.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.REFUTED
    assert not proof_invoked
    assert Stage.REFINE not in state["ledger"]["rounds"]
    assert Stage.PROOF not in state["ledger"]["rounds"]
    assert runtime_graveyard.is_file()

    # Reload fresh GraveyardMemory from persisted file and verify <refuted_priors> contains the witness
    reloaded = GraveyardMemory(REPO, runtime_path=runtime_graveyard)
    record = reloaded.lookup("CE-LAG1-D20")
    assert record is not None
    assert record["status"] == "refuted"
    assert "4131/26" in record["witness"]
    assert reloaded.match_prior(
        "One-lag sparse feedback policies attain the dense terminal-buffer cost "
        "on coupled inventory polytopes for all d >= 20."
    ) is not None
    root_xml = ElementTree.fromstring(reloaded.refuted_priors())
    ids = [el.attrib["id"] for el in root_xml]
    assert "CE-LAG1-D20" in ids

    # Re-running with the same persisted runtime graveyard blocks the candidate before LP falsification
    lp_called = []
    store2 = DurableRunStore("second-run-blocked", run_store.directory.parent)
    graph2 = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-highdim-lag1-buffer",
        mode="offline",
        runtime_graveyard_path=runtime_graveyard,
        check_git_clean=False,
        conjecture_proposer=propose,
        adversarial_falsifier=lambda *a, **kw: lp_called.append(True),
    )
    state2 = graph2.execute(store2, SHA)
    assert state2["stage"] == Stage.REFUTED
    assert not lp_called


def test_graveyard_bank_prescreen_blocks_known_obstruction_before_lp_and_proof(run_store):
    runtime_graveyard = run_store.directory / "graveyard_runtime.json"
    lp_called = []
    proof_called = []

    def propose_known_trap(_ctx, _priors_xml, _lit):
        return ConjectureCandidate(
            conjecture_id="conj-t5-reassertion",
            statement="One-lag affine decision rules are universally exact for d >= 20 coupled budget polytopes.",
            taxonomy="policy_class_exactness",
            assumptions=("coupled_budget_polytope", "fixed_recourse"),
            dimension_regime="d >= 20, T >= 10",
            tested_dimension=40,
            is_parametric=True,
            parameter_quantification="for all d >= 20 and T >= 10",
            claims_scalability=True,
        )

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-t5-reassertion",
        mode="offline",
        runtime_graveyard_path=runtime_graveyard,
        check_git_clean=False,
        conjecture_proposer=propose_known_trap,
        adversarial_falsifier=lambda *a, **kw: lp_called.append(True),
        lean_synthesizer=lambda *a, **kw: proof_called.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.REFUTED
    assert "T5-beg18" in state["history"][-1]["reason"]
    assert not lp_called
    assert not proof_called
    assert Stage.PROOF not in state["ledger"]["rounds"]
    reloaded = GraveyardMemory(REPO, runtime_path=runtime_graveyard)
    assert reloaded.lookup("CE-conj-t5-reassertion") is not None


def test_anti_toy_gate_blocks_low_dim_scalability_claim_before_proof(run_store):
    proof_invoked = []

    def propose_toy(_ctx, _priors_xml, _lit):
        return ConjectureCandidate(
            conjecture_id="conj-toy-d2",
            statement="High-dimensional scalable ADR scheme verified on d=2.",
            taxonomy="policy_class_exactness",
            assumptions=("box_uncertainty",),
            dimension_regime="d = 2",
            tested_dimension=2,
            is_parametric=True,
            parameter_quantification="for all d",
            claims_scalability=True,
        )

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-toy-d2",
        mode="offline",
        check_git_clean=False,
        conjecture_proposer=propose_toy,
        lean_synthesizer=lambda *a, **kw: proof_invoked.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.DESCOPED
    assert "toy_dimension_scaling_claim" in state["history"][-1]["reason"]
    assert not proof_invoked
    assert Stage.PROOF not in state["ledger"]["rounds"]


# ---------------------------------------------------------------------------
# 4. Lean Prover Loop (Bounded Rounds/Compactions & Fail-Closed Axiom Audit)
# ---------------------------------------------------------------------------


@pytest.mark.parametrize(
    ("lean_source", "axiom_stdout", "expected_code"),
    [
        (
            "theorem t : True := by\n  sorry\n",
            "55/55 named theorems: standard axioms only.",
            "sorry_detected",
        ),
        (
            "theorem t : True := by\n  admit\n",
            "55/55 named theorems: standard axioms only.",
            "admit_detected",
        ),
        (
            "axiom cheat_ax : False\ntheorem t : True := trivial\n",
            "55/55 named theorems: standard axioms only.",
            "custom_axiom_declaration",
        ),
        (
            "theorem t : True := trivial\n",
            "'t' depends on axioms: [propext, MyCustomAxiom]\n",
            "disallowed_lean_axiom",
        ),
        (
            "noncomputable def pi (x : Nat) : Nat := Classical.choose (exists_eq' (a := x))\n"
            "theorem t : True := trivial\n",
            "55/55 named theorems: standard axioms only.",
            "non_measurable_classical_choose_gap",
        ),
    ],
)
def test_lean_audit_fails_closed_on_sorry_admit_custom_axiom_and_choose_gap(
    lean_source, axiom_stdout, expected_code
):
    audit = audit_lean_proof_artifacts(
        lean_source,
        build_exit_code=0,
        axiom_stdout=axiom_stdout,
        axiom_exit_code=0,
    )
    assert audit.passed is False
    assert any(expected_code in v for v in audit.violations), audit.violations


def test_lean_audit_ignores_sorry_inside_comments_and_accepts_clean_proof():
    clean_source = (
        "-- comment mentioning sorry and admit and Classical.choose\n"
        "/- nested /- sorry -/ block comment with axiom fake : False -/\n"
        'def note : String := "sorry admit Classical.choose"\n'
        "theorem clean_bound (n : Nat) : n + 0 = n := Nat.add_zero n\n"
    )
    audit = audit_lean_proof_artifacts(
        clean_source,
        build_stdout="Build completed successfully.",
        build_exit_code=0,
        axiom_stdout="55/55 named theorems: 15 public + 6 private envelope, 34 public P6; standard axioms only.",
        axiom_exit_code=0,
    )
    assert audit.passed is True
    assert audit.violations == ()


def test_lean_prover_loop_bounds_rounds_to_4_and_never_advances_with_sorry(run_store):
    attempts = []

    def always_sorry(_ctx, _candidate, round_num, prior_errors):
        attempts.append((round_num, list(prior_errors)))
        return {"lean_source": "theorem bad : True := by sorry\n", "target": "AroProofs.Inventory"}

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-persistent-sorry",
        mode="offline",
        check_git_clean=False,
        conjecture_proposer=lambda _c, _p, _l: ConjectureCandidate(
            conjecture_id="conj-persistent-sorry",
            statement="Parametric prefix-support exactness across all d >= 20.",
            taxonomy="exact_reformulation",
            assumptions=("box_uncertainty",),
            dimension_regime="d >= 20",
            tested_dimension=40,
            is_parametric=True,
            parameter_quantification="for all d >= 20",
            claims_scalability=True,
        ),
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(
            survived=True, oracle_name="exact_rational_lp"
        ),
        lean_synthesizer=always_sorry,
        lean_verifier=lambda _c, _src, _tgt: {
            "build_exit_code": 0,
            "build_stdout": "ok",
            "axiom_exit_code": 0,
            "axiom_stdout": "standard axioms only",
        },
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.STOP
    assert state["ledger"]["rounds"][Stage.PROOF] == 4
    assert state["ledger"]["compactions"] <= 6
    assert Stage.AUDIT not in state["ledger"]["rounds"]
    assert len(attempts) == 4
    # Rounds 2..4 must receive compacted feedback from previous sorry rejection
    assert any("sorry_detected" in err for err in attempts[1][1])


def test_lean_prover_loop_repairs_on_round_2_and_advances_to_audit(run_store):
    dossier = _write_valid_dossier(run_store.directory / "dossier")
    rounds_seen = []

    def repair_on_round_2(_ctx, _candidate, round_num, prior_errors):
        rounds_seen.append((round_num, list(prior_errors)))
        if round_num == 1:
            return {
                "lean_source": "noncomputable def pi (x : Nat) := Classical.choose (exists_eq' (a := x))\n",
                "target": "AroProofs.Inventory",
            }
        return {
            "lean_source": "theorem constructive_policy (n : Nat) : n = n := rfl\n",
            "target": "AroProofs.Inventory",
        }

    def verify_kernel(_ctx, lean_source, _target):
        return {
            "build_exit_code": 0,
            "build_stdout": "Build completed successfully.",
            "axiom_exit_code": 0,
            "axiom_stdout": "55/55 named theorems: standard axioms only.",
        }

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-constructive-repair",
        mode="offline",
        dossier_dir=dossier,
        check_git_clean=False,
        conjecture_proposer=lambda _c, _p, _l: ConjectureCandidate(
            conjecture_id="conj-constructive-repair",
            statement="Constructive causal policy achieves exact bound for all d >= 20.",
            taxonomy="exact_reformulation",
            assumptions=("box_uncertainty",),
            dimension_regime="d >= 20",
            tested_dimension=40,
            is_parametric=True,
            parameter_quantification="for all d >= 20",
            claims_scalability=True,
        ),
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(
            survived=True, oracle_name="exact_rational_lp"
        ),
        lean_synthesizer=repair_on_round_2,
        lean_verifier=verify_kernel,
    )
    state = graph.execute(run_store, SHA)
    # Offline mode without live_3family providers holds at cross_family_audit (fail-closed!)
    assert state["stage"] == Stage.AUDIT
    assert state["ledger"]["rounds"][Stage.PROOF] == 2
    assert len(rounds_seen) == 2
    assert any("non_measurable_classical_choose_gap" in e for e in rounds_seen[1][1])


# ---------------------------------------------------------------------------
# 5. Live 3-Family Cross-Family Audit Bridge & Authenticated AuditReceipt
# ---------------------------------------------------------------------------


def _external_proposal(origin="deterministic"):
    return {
        "conjecture_id": "conj-d40-prefix-exact",
        "statement": "Parametric prefix-closure causal selector is exact for all d >= 20, T >= 10.",
        "taxonomy": "exact_reformulation",
        "assumptions": ["box_uncertainty", "fixed_recourse"],
        "dimension_regime": "d >= 20, T >= 10",
        "tested_dimension": 40,
        "is_parametric": True,
        "parameter_quantification": "for all d >= 20, T >= 10",
        "structure_class": "block_zonotope_inventory",
        "claims_scalability": True,
        "lean_target_decl": "d40_prefix_exact",
        "lean_module": "AroProofs.Inventory",
        "author_family": origin,
        "author_model": origin,
    }


def _external_proof(origin="deterministic"):
    return {
        "lean_source": "theorem d40_prefix_exact (n : Nat) : n + 0 = n := Nat.add_zero n\n",
        "author_family": origin,
        "author_model": origin,
    }


def _make_live_3family_bundle(
    *,
    google_score: str = "9.0",
    openai_score: str = "8.7",
    anthropic_score: str = "8.9",
    anthropic_extra: str = "",
    include_opus: bool = True,
) -> LiveAdapterBundle:
    # A provider must not be able to declare its own proposal human-authored.
    conjecture_json = json.dumps(_external_proposal("human"))

    def pi_runner(argv, *, cwd, timeout_sec, max_output_bytes, stdin="", scratch=None, env=None):
        joined = " ".join(argv) + " " + stdin
        if "3-family adversarial panel" in joined or "VENUE_SCORE" in joined:
            return _fake_capture(_substantive_referee_text("openai", openai_score), argv=argv)
        if "Synthesize Lean 4" in joined or "lean_proof_synthesis" in joined:
            return _fake_capture(
                "theorem d40_prefix_exact (n : Nat) : n + 0 = n := Nat.add_zero n\n", argv=argv
            )
        return _fake_capture(conjecture_json, argv=argv)

    gemini_sdk = _StubGeminiSDK(
        {
            "NOVELTY_VERDICT": "NOVELTY_VERDICT: NOVEL\nChecked all 7 mandatory anchors.",
            "PARITY_VERDICT": "PARITY_VERDICT: ALIGNED\nLean and LaTeX statements match exactly.",
            "VENUE_SCORE": _substantive_referee_text("google", google_score),
            "default": "NO FINDINGS",
        },
        pdf_response="NO FINDINGS",
    )
    anthropic_sdk = _StubAnthropicSDK(
        _substantive_referee_text("anthropic", anthropic_score, extra=anthropic_extra)
    )
    return LiveAdapterBundle(
        astra=PiAstraAdapter(command_runner=pi_runner),
        neon=NeonAdapter(backend="gemini_api", reasoning_level="high", api_client=gemini_sdk),
        opus=OpusArbiterAdapter(api_client=anthropic_sdk) if include_opus else None,
    )


def _assert_independence_hold(state, run_store):
    assert state["stage"] == Stage.AUDIT
    assert "HOLD_INDEPENDENCE" in state["history"][-1]["reason"]
    assert state["artifacts"]["lean_proof"]["passed"] is True
    assert (run_store.directory / "lean-proof-receipt.json").is_file()
    assert Stage.GUIDE not in state["ledger"]["rounds"]
    assert "audit_receipt" not in state and "audit_panel" not in state
    assert not (run_store.directory / "referee-verdict.json").exists()
    assert not (run_store.directory / "study.md").exists()


@pytest.mark.parametrize(("proposal", "proof", "eligible"), [
    (None, None, False),  # full automatic flow, both authored by Astra
    (None, "human", False),
    ("human", None, False),
    ("openai", "openai", False),
    ("google", "google", False),
    ("anthropic", "anthropic", False),
    ("human+openai", "human+openai", False),
    ("unknown", "unknown", False),
    ("human", "deterministic", False),
    ("human", "human", True),
    ("deterministic", "deterministic", True),
])
def test_full_autonomous_live_discovery_and_live_3family_audit_receipt(
    run_store, proposal, proof, eligible
):
    dossier = _write_valid_dossier(run_store.directory / "dossier")
    bundle = _make_live_3family_bundle()
    l1_digest = hashlib.sha256(f"l1-pass:{SHA}".encode()).hexdigest()

    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-d40-prefix-exact",
        mode="live",
        adapters=bundle,
        dossier_dir=dossier,
        runtime_graveyard_path=run_store.directory / "graveyard_runtime.json",
        check_git_clean=False,
        conjecture_proposer=(lambda: _external_proposal(proposal)) if proposal else None,
        lean_synthesizer=(lambda: _external_proof(proof)) if proof else None,
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(
            survived=True,
            exact_rationals={"gap": "0"},
            oracle_name="exact_rational_lp",
        ),
        lean_verifier=lambda _c, _src, _tgt: {
            "build_exit_code": 0,
            "build_stdout": "Build completed successfully.",
            "axiom_exit_code": 0,
            "axiom_stdout": "55/55 named theorems: standard axioms only.",
        },
        l1_verifier=lambda _c, sha: {
            "passed": True,
            "candidate_sha": sha,
            "receipt_sha256": l1_digest,
        },
    )
    state = graph.execute(run_store, SHA)
    assert state["ledger"]["compactions"] == 3
    assert state["ledger"]["tokens"] == 18000
    assert state["ledger"]["rounds"][Stage.PROOF] == 1
    if proposal is None:
        assert state["artifacts"]["conjecture"]["author_family"] == "openai"
        assert state["artifacts"]["conjecture"]["author_model"] == MODEL_OPENAI_ASTRA
    if proof is None:
        assert state["artifacts"]["lean_proof"]["author_family"] == "openai"
        assert state["artifacts"]["lean_proof"]["author_model"] == MODEL_OPENAI_ASTRA
    if not eligible:
        _assert_independence_hold(state, run_store)
        assert all(event["stage"] != Stage.AUDIT for event in state["commands"])
        assert state["ledger"]["calls"] == 4 + (proposal is None) + (proof is None)
        return
    assert state["stage"] == Stage.READY
    assert "audit_receipt" in state
    receipt = AuditReceipt(**state["audit_receipt"])
    assert receipt.matches(SHA)
    assert receipt.l1_candidate_sha == SHA
    assert receipt.l2_candidate_sha == SHA
    assert receipt.l1_receipt_sha256 == l1_digest
    assert receipt.l1_receipt_sha256 != receipt.l2_receipt_sha256
    assert receipt.author_family == proposal
    assert receipt.reviewer_family == "anthropic+google+openai"
    assert set(state["audit_panel"]["families"]) == {"anthropic", "google", "openai"}
    assert state["audit_panel"]["independent_reviewer_families"] == state["audit_panel"]["families"]
    assert state["audit_panel"]["mode"] == "live_3family"
    assert state["audit_panel"]["decision"] == "ACCEPT"
    assert (run_store.directory / "study.md").is_file()
    assert state["ledger"]["compactions"] <= 6


def _independent_discovery_inputs(run_store):
    return dict(
        claim_key="conj-d40-prefix-exact",
        mode="live",
        dossier_dir=_write_valid_dossier(run_store.directory / "dossier"),
        check_git_clean=False,
        conjecture_proposer=lambda: _external_proposal(),
        lean_synthesizer=lambda: _external_proof(),
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(survived=True, oracle_name="exact_lp"),
        lean_verifier=lambda _c, _src, _tgt: {
            "build_exit_code": 0,
            "build_stdout": "ok",
            "axiom_exit_code": 0,
            "axiom_stdout": "standard axioms only",
        },
    )


def test_cross_family_audit_fails_closed_on_missing_opus_reject_and_sha_mismatch(run_store):
    common_kwargs = _independent_discovery_inputs(run_store)
    l1_digest = hashlib.sha256(f"l1-pass:{SHA}".encode()).hexdigest()

    # Case 1: Missing 3rd family (Opus) -> holds at AUDIT
    s1 = DurableRunStore("missing-opus", run_store.directory.parent)
    g1 = build_autonomous_discovery(
        BudgetSpec(),
        adapters=_make_live_3family_bundle(include_opus=False),
        l1_verifier=lambda _c, sha: {"passed": True, "candidate_sha": sha, "receipt_sha256": l1_digest},
        **common_kwargs,
    )
    st1 = g1.execute(s1, SHA)
    assert st1["stage"] == Stage.AUDIT
    assert "requires live_3family adapters" in st1["history"][-1]["reason"]
    assert Stage.GUIDE not in st1["ledger"]["rounds"]

    # Case 2: Anthropic emits P1 blocking finding -> REJECT -> holds at AUDIT
    s2 = DurableRunStore("opus-reject", run_store.directory.parent)
    g2 = build_autonomous_discovery(
        BudgetSpec(),
        adapters=_make_live_3family_bundle(
            anthropic_score="6.5", anthropic_extra="P1 theorem_gap: missing measurability hypothesis"
        ),
        l1_verifier=lambda _c, sha: {"passed": True, "candidate_sha": sha, "receipt_sha256": l1_digest},
        **common_kwargs,
    )
    st2 = g2.execute(s2, SHA)
    assert st2["stage"] == Stage.AUDIT
    assert "reject" in st2["history"][-1]["reason"].lower()
    assert Stage.GUIDE not in st2["ledger"]["rounds"]

    # Case 3: L1 receipt bound to wrong SHA -> holds at AUDIT
    s3 = DurableRunStore("l1-sha-mismatch", run_store.directory.parent)
    g3 = build_autonomous_discovery(
        BudgetSpec(),
        adapters=_make_live_3family_bundle(),
        l1_verifier=lambda _c, _sha: {
            "passed": True,
            "candidate_sha": "ef" * 20,
            "receipt_sha256": l1_digest,
        },
        **common_kwargs,
    )
    st3 = g3.execute(s3, SHA)
    assert st3["stage"] == Stage.AUDIT
    assert "l1_verification_failed_or_sha_mismatch" in st3["history"][-1]["reason"]
    assert Stage.GUIDE not in st3["ledger"]["rounds"]

    # Case 4: AuditReceipt rejects overlapping composite family (self-review prevention)
    bad_overlap = AuditReceipt(SHA, SHA, "a" * 64, "b" * 64, "openai", "google+openai")
    assert not bad_overlap.matches(SHA)


def test_cross_family_audit_rechecks_origin_at_aggregation(monkeypatch, run_store):
    real_review = workflow_graph_mod.RefereePanel.review
    pending = []

    def verify_l1(ctx, sha):
        pending.append(ctx)
        return {"passed": True, "candidate_sha": sha, "receipt_sha256": "a" * 64}

    def review_then_discover_conflict(*args, **kwargs):
        verdict = real_review(*args, **kwargs)
        assert verdict.decision == "ACCEPT"
        pending.pop().state["artifacts"]["lean_proof"]["author_family"] = "google"
        return verdict

    monkeypatch.setattr(workflow_graph_mod.RefereePanel, "review", review_then_discover_conflict)
    graph = build_autonomous_discovery(
        BudgetSpec(), **_independent_discovery_inputs(run_store),
        adapters=_make_live_3family_bundle(), l1_verifier=verify_l1,
    )
    state = graph.execute(run_store, SHA)
    _assert_independence_hold(state, run_store)
    assert state["commands"][-1]["decision"] == "HOLD_INDEPENDENCE"
    assert state["commands"][-1]["status"] == "finished"


@pytest.mark.parametrize("automatic", [True, False])
def test_live_audit_handler_cannot_restore_a_two_family_pass(run_store, automatic):
    kwargs = _independent_discovery_inputs(run_store)
    invoked = []
    if automatic:
        kwargs.pop("conjecture_proposer")
        kwargs.pop("lean_synthesizer")

    def partial_panel(_ctx):
        invoked.append(True)
        receipt = AuditReceipt(SHA, SHA, "a" * 64, "b" * 64, "deterministic", "anthropic+google")
        return workflow_graph_mod.Outcome(workflow_graph_mod.Decision.ADVANCE, "two votes", receipt)

    graph = build_autonomous_discovery(
        BudgetSpec(), **kwargs, adapters=_make_live_3family_bundle(), audit_handler=partial_panel,
    )
    state = graph.execute(run_store, SHA)
    _assert_independence_hold(state, run_store)
    assert invoked == ([] if automatic else [True])


# ---------------------------------------------------------------------------
# 6. Crash/Resume Durability, Flock & CLI Modes (--mode replay | --mode live)
# ---------------------------------------------------------------------------


def test_crash_resume_autonomous_discovery_preserves_budget_and_completed_stages(run_store):
    dossier = _write_valid_dossier(run_store.directory / "dossier")
    l1_digest = hashlib.sha256(f"l1-pass:{SHA}".encode()).hexdigest()
    lit_calls = []

    def count_lit(ctx, claim_key):
        lit_calls.append(claim_key)
        return check_literature_novelty(claim_key)

    def crash_on_proof(_ctx, _cand, _rnd, _errs):
        raise KeyboardInterrupt("simulated host crash mid-proof")

    kwargs = dict(
        claim_key="conj-d40-prefix-exact",
        mode="live",
        adapters=_make_live_3family_bundle(),
        dossier_dir=dossier,
        runtime_graveyard_path=run_store.directory / "graveyard_runtime.json",
        check_git_clean=False,
        literature_checker=count_lit,
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(survived=True, oracle_name="exact_lp"),
        lean_verifier=lambda _c, _src, _tgt: {
            "build_exit_code": 0,
            "build_stdout": "ok",
            "axiom_exit_code": 0,
            "axiom_stdout": "standard axioms only",
        },
        l1_verifier=lambda _c, sha: {"passed": True, "candidate_sha": sha, "receipt_sha256": l1_digest},
    )
    g_crash = build_autonomous_discovery(BudgetSpec(), lean_synthesizer=crash_on_proof, **kwargs)
    with pytest.raises(KeyboardInterrupt):
        g_crash.execute(run_store, SHA)

    mid = run_store.load()
    assert mid["stage"] == Stage.PROOF
    assert mid["inflight"] is True
    tokens_before_resume = mid["ledger"]["tokens"]
    assert tokens_before_resume > 0
    assert len(lit_calls) == 1

    # Resume with working Lean synthesizer: does NOT re-run literature_pin and does NOT refund tokens
    g_resume = build_autonomous_discovery(BudgetSpec(), **kwargs)
    # A pre-fix checkpoint already past the conflicted audit must stay historical.
    legacy = DurableRunStore("old-live-recipe", run_store.directory.parent)
    with legacy.lock():
        legacy.save({**mid, "recipe": "ogu_aro:autonomous-discovery-live:v4",
                     "stage": Stage.GUIDE, "inflight": False})
    with pytest.raises(ValueError, match="recipe"):
        g_resume.execute(legacy, SHA, resume=True)
    assert not (legacy.directory / "study.md").exists()

    final = g_resume.execute(run_store, SHA, resume=True)
    _assert_independence_hold(final, run_store)
    assert all(event["stage"] != Stage.AUDIT for event in final["commands"])
    assert final["ledger"]["tokens"] == tokens_before_resume + 3000 + 6000
    assert len(lit_calls) == 1  # already-completed stage not re-executed
    assert final["ledger"]["rounds"][Stage.PROOF] == 2  # crashed round 1 + resumed round 2
    assert final["ledger"]["tokens"] > tokens_before_resume
    assert final["ledger"]["compactions"] <= 6


def test_cli_preflight_replay_and_live_modes(capsys):
    rc_replay = workflow_main(
        ["--mode", "replay", "--run-id", "cli-preflight-r", "--sha", SHA, "--preflight"]
    )
    assert rc_replay == 0
    est_replay = json.loads(capsys.readouterr().out)
    assert est_replay["compactions"] == 0
    assert est_replay["tokens"] == 0

    rc_live = workflow_main(
        [
            "--mode",
            "live",
            "--run-id",
            "cli-preflight-l",
            "--sha",
            SHA,
            "--claim-key",
            "conj-d40-prefix-exact",
            "--preflight",
        ]
    )
    assert rc_live == 0
    est_live = json.loads(capsys.readouterr().out)
    assert 0 < est_live["compactions"] <= 6
    assert est_live["tokens"] > 0
    assert est_live["calls"] <= BudgetSpec().max_calls
    assert not (STATE / "runs" / "cli-preflight-l").exists()


# ---------------------------------------------------------------------------
# 7. Boundary, Null/Empty, Compaction Cap & Adapter Edge Cases
# ---------------------------------------------------------------------------


@pytest.mark.parametrize(
    ("claim_text", "expected_anchor"),
    [
        ("Comprehensive robust counterpart yields tractable conic reformulation (Ben-Tal 2006).", "bental_2006"),
        ("Generalized decision rule approximations via lifting in stochastic programming (Georghiou-Wiesemann-Kuhn 2015).", "gwk_2015"),
        ("Primal-dual lifting scheme for two-stage robust optimization (Georghiou-Tsoukalas-Wiesemann 2020).", "gtw_2020_2026"),
        ("Multistage robust decision rule approximations from Thoma-Walther-Schiffer 2024.", "tws_2024"),
    ],
)
def test_remaining_mandatory_anchors_trigger_already_known(claim_text, expected_anchor):
    rep = check_literature_novelty(claim_text)
    assert rep["novel"] is False
    assert expected_anchor in rep["matched_anchor_ids"]


def test_edge_cases_empty_null_and_boundaries(monkeypatch):
    for bad_claim in ("", "   ", None):
        with pytest.raises(ValueError):
            check_literature_novelty(bad_claim)  # type: ignore[arg-type]

    for bad_spec in (
        {},
        {"vertices": [], "adaptive_optima": [], "affine_costs": []},
        {"vertices": [[0]], "adaptive_optima": ["1", "2"], "affine_costs": ["1"]},
        "not-a-mapping",
    ):
        with pytest.raises(ValueError):
            run_exact_rational_falsifier(bad_spec)  # type: ignore[arg-type]

    frac_gap = run_exact_rational_falsifier(
        {
            "instance_id": "p6-fraction-check",
            "vertices": [[1], [-1]],
            "adaptive_optima": ["156", "156"],
            "affine_costs": ["4131/26", "156"],
        }
    )
    assert frac_gap.survived is False
    assert Fraction(frac_gap.exact_rationals["gap"]) == Fraction(75, 26)

    # Empty Lean source and comment-spoofed Measurable with Classical.choose MUST fail closed
    assert not audit_lean_proof_artifacts("").passed
    comment_spoof = (
        "-- theorem pi_meas : Measurable pi := by trivial\n"
        "noncomputable def pi (x : Nat) := Classical.choose (exists_eq' (a := x))\n"
    )
    spoof_res = audit_lean_proof_artifacts(comment_spoof)
    assert not spoof_res.passed
    assert "non_measurable_classical_choose_gap" in spoof_res.violations

    # Genuine proved Measurable discharge with Classical.choose is permitted
    proved_meas = (
        "noncomputable def pi (x : Nat) := Classical.choose (exists_eq' (a := x))\n"
        "theorem pi_measurable : Measurable pi := measurable_id\n"
    )
    assert audit_lean_proof_artifacts(proved_meas).passed is True

    # Nonzero lake build / verify_lean_axioms exits and Lean warning "declaration uses 'sorry'" MUST fail closed
    assert not audit_lean_proof_artifacts("theorem t : True := trivial\n", build_exit_code=1).passed
    assert not audit_lean_proof_artifacts("theorem t : True := trivial\n", axiom_exit_code=1).passed
    diag_sorry = audit_lean_proof_artifacts(
        "theorem t : True := trivial\n",
        build_stdout="warning: declaration uses 'sorry'\n",
        build_exit_code=0,
    )
    assert not diag_sorry.passed
    assert "sorry_in_kernel_output" in diag_sorry.violations

    # Missing executable raises AdapterUnavailableError deterministically even with GNU timeout installed
    with pytest.raises(AdapterUnavailableError):
        run_isolated_subprocess(["definitely-missing-binary-ar402"], cwd=REPO, timeout_sec=1.0)

    # ProviderRequest / NeonAdapter / OpusArbiterAdapter boundary checks
    with pytest.raises(ValueError):
        ProviderRequest(role="", prompt="hi")
    with pytest.raises(ValueError):
        ProviderRequest(role="conjecture_propose", prompt="   ")
    with pytest.raises(ValueError):
        ProviderRequest(role="conjecture_propose", prompt="hi", max_tokens=0)
    with pytest.raises(ValueError):
        ProviderRequest(role="conjecture_propose", prompt="hi", max_tokens=True)  # type: ignore[arg-type]
    with pytest.raises(ValueError):
        NeonAdapter(backend="invalid_backend")

    # Output byte ceiling enforced on Gemini API and Anthropic API SDK transports
    huge_neon = NeonAdapter(backend="gemini_api", api_client=_StubGeminiSDK({"default": "Z" * 4096}))
    with pytest.raises(AdapterOutputLimitError):
        huge_neon.check_literature_novelty("check", max_output_bytes=512)

    huge_opus = OpusArbiterAdapter(api_client=_StubAnthropicSDK("Z" * 4096))
    with pytest.raises(AdapterOutputLimitError):
        huge_opus.invoke(
            ProviderRequest(
                role="live_3family_referee",
                prompt="audit",
                max_output_bytes=512,
                third_family_referee=True,
            )
        )

    monkeypatch.delenv("ANTHROPIC_API_KEY", raising=False)
    with pytest.raises(AdapterUnavailableError):
        OpusArbiterAdapter().invoke(
            ProviderRequest(role="live_3family_referee", prompt="audit", third_family_referee=True)
        )

    # CLI rejects unsafe run_id cleanly with SystemExit(2)
    with pytest.raises(SystemExit) as exc:
        workflow_main(["--mode", "live", "--run-id", "../escape", "--sha", SHA, "--preflight"])
    assert exc.value.code == 2


def test_global_compaction_cap_of_six_halts_lean_prover_loop_before_exceeding(run_store):
    rounds_run = []

    def failing_synth(_ctx, _cand, round_num, _errs):
        rounds_run.append(round_num)
        return {"lean_source": "theorem bad : True := by sorry\n", "target": "AroProofs.Inventory"}

    graph = build_autonomous_discovery(
        BudgetSpec(max_compactions=6, max_rounds_per_stage=4),
        claim_key="conj-compaction-cap",
        mode="offline",
        check_git_clean=False,
        stage_overrides={
            # FALSIFY=1 + REFINE=1 + PROOF=2/round -> at most 2 rounds (1+1+4=6); round 3 stops!
            Stage.PROOF: StageSpec(Stage.PROOF, timeout_sec=120, calls=4, tokens=3000, compactions=2, replay_safe=True),
        },
        conjecture_proposer=lambda _c, _p, _l: ConjectureCandidate(
            conjecture_id="conj-compaction-cap",
            statement="Parametric compaction-bound probe for all d >= 20.",
            taxonomy="exact_reformulation",
            assumptions=("box_uncertainty",),
            tested_dimension=25,
            is_parametric=True,
            parameter_quantification="for all d >= 20",
            claims_scalability=True,
        ),
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(survived=True, oracle_name="exact_lp"),
        lean_synthesizer=failing_synth,
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.STOP
    assert state["history"][-1]["reason"] == "compactions"
    assert state["ledger"]["compactions"] == 6
    assert rounds_run == [1, 2]


def test_persistent_path_supports_sandboxed_home_under_tmp_while_rejecting_arbitrary_tmp(
    monkeypatch, tmp_path
):
    sandbox_home = tmp_path / "l1-sandbox-home"
    sandbox_state = sandbox_home / ".local" / "state" / "autoresearcher"
    sandbox_runs = sandbox_state / "runs"
    sandbox_runs.mkdir(parents=True, exist_ok=True)
    monkeypatch.setenv("HOME", str(sandbox_home))

    # Sandboxed ~/.local/state/autoresearcher under tmp_path is accepted cleanly
    store = DurableRunStore("sandbox-run", sandbox_runs)
    assert store.directory == (sandbox_runs / "sandbox-run").resolve()
    assert persistent_path(sandbox_state / "tmp") == (sandbox_state / "tmp").resolve()

    # Arbitrary /tmp paths outside ~/.local/state/autoresearcher and REPO remain rejected fail-closed
    with pytest.raises(ValueError, match="never /tmp"):
        persistent_path(Path("/tmp/forbidden"))
    with pytest.raises(ValueError, match="never /tmp"):
        DurableRunStore("no-write", Path("/tmp/forbidden"))
    with pytest.raises(ValueError, match="never /tmp"):
        persistent_path(sandbox_home / "unrelated")

    # Symlink inside sandboxed state escaping to /tmp/forbidden MUST still be rejected
    escape_link = sandbox_state / "escape_link"
    escape_link.symlink_to("/tmp/forbidden")
    with pytest.raises(ValueError, match="never /tmp"):
        persistent_path(escape_link)


# ---------------------------------------------------------------------------
# 8. Rework Regression Suite: Default Lean Kernel Audit, Exact-LP Falsifier,
#    and Post-Proposal Literature Novelty Screening
# ---------------------------------------------------------------------------


def test_exact_rational_falsifier_worst_case_exact_survives_despite_per_vertex_gap():
    """Positive per-vertex slack at a non-binding vertex is NOT a worst-case refutation."""
    res = run_exact_rational_falsifier(
        {
            "instance_id": "p",
            "vertices": [[0], [1]],
            "adaptive_optima": ["1", "2"],
            "affine_costs": ["2", "2"],
        }
    )
    assert res.survived is True
    assert res.witness_id is None
    assert Fraction(res.exact_rationals["v_aro"]) == Fraction(2)
    assert Fraction(res.exact_rationals["v_adr"]) == Fraction(2)
    assert Fraction(res.exact_rationals["gap"]) == Fraction(0)
    assert Fraction(res.exact_rationals["max_vertex_gap"]) == Fraction(1)


@pytest.mark.parametrize(
    ("adaptive", "affine"),
    [
        (["3"], ["2"]),
        (["1", "3"], ["2", "2"]),
    ],
)
def test_exact_rational_falsifier_rejects_inconsistent_negative_gap_fail_closed(adaptive, affine):
    """V_ADR < V_ARO is mathematically inconsistent and MUST raise ValueError, never report gap 0."""
    with pytest.raises(ValueError, match="inconsistent"):
        run_exact_rational_falsifier(
            {
                "instance_id": "bad-inconsistent",
                "vertices": [[i] for i in range(len(adaptive))],
                "adaptive_optima": adaptive,
                "affine_costs": affine,
            }
        )


def test_exact_rational_falsifier_recomputes_via_exact_lp_solver():
    """Explicit LP instances MUST be solved by exact rational simplex (ignoring any claimed costs)."""
    # 1. Exact 1D chord: min y s.t. y >= (1-z)*(-1) + 3*z, y >= 0 on z in {0, 1}.
    #    V_ARO = max(0, 3) = 3, V_ADR = 3 (exact: y(z) = 3*z or static y = 3).
    exact_lp = run_exact_rational_falsifier(
        {
            "instance_id": "lp-1d-chord",
            "vertices": [[0], [1]],
            "c_y": ["1"],
            # A_y * y <= b + B_v * v:
            #   -y <= 1 - 4*z  (i.e. y >= -1 + 4*z)
            #   -y <= 0        (i.e. y >= 0)
            "A_y": [["-1"], ["-1"]],
            "b": ["1", "0"],
            "B_v": [["-4"], ["0"]],
            # Even if an untrusted LLM attached bogus claimed costs suggesting a refutation,
            # the exact LP solver MUST recompute from matrices and find gap == 0.
            "adaptive_optima": ["1", "1"],
            "affine_costs": ["99", "99"],
        }
    )
    assert exact_lp.survived is True
    assert Fraction(exact_lp.exact_rationals["v_aro"]) == Fraction(3)
    assert Fraction(exact_lp.exact_rationals["v_adr"]) == Fraction(3)
    assert Fraction(exact_lp.exact_rationals["gap"]) == Fraction(0)
    assert exact_lp.exact_rationals.get("lp_recomputed") == "true"

    # 2. Strict-gap 2D cross-polytope (Chen-Zhang T3, N=2):
    #    vertices = {(+/-1, 0), (0, +/-1)}, y = (y1, y2, t_obj), min t_obj
    #    s.t. y1 >= v1, y1 >= -v1, y2 >= v2, y2 >= -v2, t_obj >= y1 + y2.
    #    At each vertex: adaptive optimum is 1 (V_ARO = 1).
    #    Any affine rule y1(v) = a1 + b1*v1 + c1*v2 must satisfy:
    #      y1(1,0) >= 1 and y1(-1,0) >= 1 => a1 >= 1,
    #      y2(0,1) >= 1 and y2(0,-1) >= 1 => a2 >= 1,
    #    so avg cost over vertices is >= 2 => V_ADR = 2 > V_ARO = 1 (gap = 1)!
    gap_lp = run_exact_rational_falsifier(
        {
            "instance_id": "lp-cross-polytope-gap",
            "vertices": [[1, 0], [-1, 0], [0, 1], [0, -1]],
            "c_y": ["0", "0", "1"],
            "A_y": [
                ["-1", "0", "0"],  # -y1 <= -v1
                ["-1", "0", "0"],  # -y1 <=  v1
                ["0", "-1", "0"],  # -y2 <= -v2
                ["0", "-1", "0"],  # -y2 <=  v2
                ["1", "1", "-1"],  # y1 + y2 - t <= 0
            ],
            "b": ["0", "0", "0", "0", "0"],
            "B_v": [
                ["-1", "0"],
                ["1", "0"],
                ["0", "-1"],
                ["0", "1"],
                ["0", "0"],
            ],
            # Bogus LLM-claimed costs saying gap=0 MUST be ignored by the LP solver!
            "adaptive_optima": ["1", "1", "1", "1"],
            "affine_costs": ["1", "1", "1", "1"],
        }
    )
    assert gap_lp.survived is False
    assert Fraction(gap_lp.exact_rationals["v_aro"]) == Fraction(1)
    assert Fraction(gap_lp.exact_rationals["v_adr"]) == Fraction(2)
    assert Fraction(gap_lp.exact_rationals["gap"]) == Fraction(1)
    assert gap_lp.exact_rationals.get("lp_recomputed") == "true"


def test_falsify_first_descopes_already_known_proposed_conjecture_before_falsification(run_store):
    """Proposed conjecture statement matching a mandatory anchor MUST descope before falsification/proof."""
    bg2012_json = json.dumps(
        {
            "conjecture_id": "conj-d40-prefix-exact",
            "statement": (
                "Affine decision rules are exact on simplex uncertainty sets "
                "in two-stage adaptive robust linear optimization."
            ),
            "taxonomy": "policy_class_exactness",
            "assumptions": ["simplex_uncertainty", "fixed_recourse"],
            "dimension_regime": "d >= 20, T >= 10",
            "tested_dimension": 40,
            "is_parametric": True,
            "parameter_quantification": "for all d >= 20, T >= 10",
            "claims_scalability": True,
            "lean_target_decl": "d40_prefix_exact",
            "lean_module": "AroProofs.Inventory",
        }
    )

    def pi_propose_bg2012(argv, *, cwd, timeout_sec, max_output_bytes, stdin="", scratch=None, env=None):
        return _fake_capture(bg2012_json, argv=argv)

    gemini_sdk = _StubGeminiSDK(
        {
            "NOVELTY_VERDICT": "NOVELTY_VERDICT: NOVEL\nOpaque key has no anchor overlap.",
            "default": "NO FINDINGS",
        }
    )
    bundle = LiveAdapterBundle(
        astra=PiAstraAdapter(command_runner=pi_propose_bg2012),
        neon=NeonAdapter(backend="gemini_api", reasoning_level="high", api_client=gemini_sdk),
    )
    falsifier_called = []
    proof_called = []
    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-d40-prefix-exact",
        mode="live",
        adapters=bundle,
        check_git_clean=False,
        adversarial_falsifier=lambda *a, **kw: falsifier_called.append(True),
        lean_synthesizer=lambda *a, **kw: proof_called.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.DESCOPED
    assert "bg_2012" in state["history"][-1]["reason"]
    assert not falsifier_called
    assert not proof_called
    assert Stage.PROOF not in state["ledger"]["rounds"]
    assert (run_store.directory / "candidate-literature-pin.json").is_file()


def test_falsify_first_live_neon_descopes_known_proposed_conjecture_before_falsification(run_store):
    """Even if regex anchors do not trigger, live Neon MUST novelty-screen candidate.statement."""
    paraphrase_json = json.dumps(
        {
            "conjecture_id": "conj-d40-novel-key",
            "statement": (
                "Under monotone dominating recourse cones in high dimension d >= 20, "
                "linear decision policies achieve exact minimax optimality."
            ),
            "taxonomy": "policy_class_exactness",
            "assumptions": ["monotone_recourse", "compact_uncertainty"],
            "dimension_regime": "d >= 20, T >= 10",
            "tested_dimension": 40,
            "is_parametric": True,
            "parameter_quantification": "for all d >= 20, T >= 10",
            "claims_scalability": True,
            "lean_target_decl": "d40_monotone_exact",
            "lean_module": "AroProofs.Inventory",
        }
    )
    gemini_sdk = _StubGeminiSDK(
        {
            "monotone dominating recourse cones": (
                "NOVELTY_VERDICT: ALREADY_KNOWN\n"
                "MATCHED_ANCHOR: gtw_2020_2026\n"
                "Equivalent to Georghiou-Tsoukalas-Wiesemann (2020/2026)."
            ),
            "NOVELTY_VERDICT": "NOVELTY_VERDICT: NOVEL\nOpaque key only.",
            "default": "NO FINDINGS",
        }
    )
    bundle = LiveAdapterBundle(
        astra=PiAstraAdapter(command_runner=lambda *a, **kw: _fake_capture(paraphrase_json)),
        neon=NeonAdapter(backend="gemini_api", reasoning_level="high", api_client=gemini_sdk),
    )
    falsifier_called = []
    proof_called = []
    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-d40-novel-key",
        mode="live",
        adapters=bundle,
        check_git_clean=False,
        adversarial_falsifier=lambda *a, **kw: falsifier_called.append(True),
        lean_synthesizer=lambda *a, **kw: proof_called.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.DESCOPED
    assert "gtw_2020_2026" in state["history"][-1]["reason"]
    assert not falsifier_called
    assert not proof_called
    assert Stage.PROOF not in state["ledger"]["rounds"]
    assert len(gemini_sdk.calls) == 2  # once for claim_key, once for proposed statement


def test_audit_lean_proof_artifacts_requires_target_decl_and_kernel_receipt():
    """Static pass alone is NOT a kernel receipt; target_decl must appear in synthesized axiom stdout."""
    src = "theorem d40_prefix_exact (n : Nat) : n + 0 = n := Nat.add_zero n\n"

    # Missing target declaration in Lean source -> fails static check
    wrong_decl = audit_lean_proof_artifacts(src, target_decl="other_theorem")
    assert wrong_decl.passed is False
    assert any("missing_target_declaration" in v for v in wrong_decl.violations)

    # Spoof attempt: target_decl appears ONLY in build_stdout (from existing Inventory.lean),
    # NOT in synthesized axiom_stdout -> MUST fail when require_kernel_receipt=True!
    spoof = audit_lean_proof_artifacts(
        src,
        build_stdout="'d40_prefix_exact' depends on axioms: [propext]\n",
        build_exit_code=0,
        axiom_stdout="55/55 named theorems: standard axioms only.\n",
        axiom_exit_code=0,
        target_decl="d40_prefix_exact",
        require_kernel_receipt=True,
    )
    assert spoof.passed is False
    assert any("missing_synthesized_compile_receipt" in v for v in spoof.violations)
    assert any("missing_target_axiom_receipt" in v for v in spoof.violations)

    # Genuine kernel receipt with both SYNTHESIZED_COMPILE_OK and synthesized axiom line passes
    genuine = audit_lean_proof_artifacts(
        src,
        build_stdout="SYNTHESIZED_COMPILE_OK: SynthesizedRound1\n",
        build_exit_code=0,
        axiom_stdout=(
            "=== SYNTHESIZED_AXIOM_AUDIT_START ===\n"
            "'d40_prefix_exact' depends on axioms: []\n"
            "SYNTHESIZED_THEOREMS_OK: 1\n"
            "=== SYNTHESIZED_AXIOM_AUDIT_END ===\n"
            "55/55 named theorems: standard axioms only.\n"
        ),
        axiom_exit_code=0,
        target_decl="d40_prefix_exact",
        require_kernel_receipt=True,
    )
    assert genuine.passed is True
    assert genuine.violations == ()

    # Dotted and primed theorem names without explicit `namespace` also pass static + kernel checks
    dotted_src = "theorem AroProofs.Discovery.d40_exact' (n : Nat) : n = n := rfl\n"
    dotted_audit = audit_lean_proof_artifacts(
        dotted_src,
        build_stdout="SYNTHESIZED_COMPILE_OK: SynthesizedRound1\n",
        build_exit_code=0,
        axiom_stdout=(
            "=== SYNTHESIZED_AXIOM_AUDIT_START ===\n"
            "'AroProofs.Discovery.d40_exact'' depends on axioms: []\n"
            "SYNTHESIZED_THEOREMS_OK: 1\n"
            "=== SYNTHESIZED_AXIOM_AUDIT_END ===\n"
        ),
        axiom_exit_code=0,
        target_decl="AroProofs.Discovery.d40_exact'",
        require_kernel_receipt=True,
    )
    assert dotted_audit.passed is True
    assert dotted_audit.violations == ()


def _run_default_lean_verifier_progressive_flow(
    run_store,
    *,
    budget: BudgetSpec | None = None,
    stage_overrides: dict[Stage, StageSpec] | None = None,
):
    """Shared driver exercising lean_prover_loop with lean_verifier=None across 3 rounds."""
    dossier = _write_valid_dossier(run_store.directory / "dossier")
    conjecture_json = json.dumps(
        {
            "conjecture_id": "conj-real-lean-kernel",
            "statement": "Parametric causal prefix identity holds across all d >= 20, T >= 10.",
            "taxonomy": "exact_reformulation",
            "assumptions": ["box_uncertainty", "fixed_recourse"],
            "dimension_regime": "d >= 20, T >= 10",
            "tested_dimension": 40,
            "is_parametric": True,
            "parameter_quantification": "for all d >= 20, T >= 10",
            "claims_scalability": True,
            "lean_target_decl": "AroProofs.Discovery.d40_prefix_exact",
            "lean_module": "AroProofs.Inventory",
        }
    )

    # Round 1: broken theorem `(1:Nat) = 2 := by simp` (no sorry/admit/axiom, passes static scan!)
    # Round 2: `native_decide` theorem (no sorry/admit/axiom, passes static scan & compile, fails kernel collectAxioms!)
    # Round 3: genuinely valid Lean 4 proof of `AroProofs.Discovery.d40_prefix_exact`
    synth_calls = []

    def pi_progressive_proofs(argv, *, cwd, timeout_sec, max_output_bytes, stdin="", scratch=None, env=None):
        joined = " ".join(argv) + " " + stdin
        if "3-family adversarial panel" in joined or "VENUE_SCORE" in joined:
            return _fake_capture(_substantive_referee_text("openai", "8.9"), argv=argv)
        if "Synthesize Lean 4" in joined:
            synth_calls.append(joined)
            rnd = len(synth_calls)
            if rnd == 1:
                return _fake_capture(
                    "namespace AroProofs.Discovery\n"
                    "theorem d40_prefix_exact : (1:Nat) = 2 := by simp\n"
                    "end AroProofs.Discovery\n",
                    argv=argv,
                )
            if rnd == 2:
                return _fake_capture(
                    "namespace AroProofs.Discovery\n"
                    "theorem d40_prefix_exact : (1:Nat) + 1 = 2 := by native_decide\n"
                    "end AroProofs.Discovery\n",
                    argv=argv,
                )
            return _fake_capture(
                "namespace AroProofs.Discovery\n"
                "theorem d40_prefix_exact (n : Nat) : n + 0 = n := Nat.add_zero n\n"
                "end AroProofs.Discovery\n",
                argv=argv,
            )
        return _fake_capture(conjecture_json, argv=argv)

    gemini_sdk = _StubGeminiSDK(
        {
            "NOVELTY_VERDICT": "NOVELTY_VERDICT: NOVEL\nChecked all 7 anchors.",
            "PARITY_VERDICT": "PARITY_VERDICT: ALIGNED\nQuantifiers aligned.",
            "VENUE_SCORE": _substantive_referee_text("google", "9.0"),
            "default": "NO FINDINGS",
        },
        pdf_response="NO FINDINGS",
    )
    bundle = LiveAdapterBundle(
        astra=PiAstraAdapter(command_runner=pi_progressive_proofs),
        neon=NeonAdapter(backend="gemini_api", reasoning_level="high", api_client=gemini_sdk),
        opus=OpusArbiterAdapter(api_client=_StubAnthropicSDK(_substantive_referee_text("anthropic", "8.8"))),
    )
    l1_digest = hashlib.sha256(f"l1-real-lean:{SHA}".encode()).hexdigest()

    # Notice: lean_verifier is NOT injected (None -> exercises real engine.lean_verifier CLI path!)
    graph = build_autonomous_discovery(
        budget or BudgetSpec(),
        claim_key="conj-real-lean-kernel",
        mode="live",
        adapters=bundle,
        dossier_dir=dossier,
        check_git_clean=False,
        stage_overrides=stage_overrides,
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(survived=True, oracle_name="exact_lp"),
        l1_verifier=lambda _c, sha: {"passed": True, "candidate_sha": sha, "receipt_sha256": l1_digest},
    )
    state = graph.execute(run_store, SHA)
    _assert_independence_hold(state, run_store)
    assert all(event["stage"] != Stage.AUDIT for event in state["commands"])
    assert state["ledger"]["rounds"][Stage.PROOF] == 3
    lean_rounds = state["artifacts"]["lean_rounds"]
    assert len(lean_rounds) == 3
    # Round 1 MUST fail with lake_build_failed (broken proof `(1:Nat) = 2 := by simp`)
    assert lean_rounds[0]["passed"] is False
    assert any("lake_build_failed:exit=1" in v for v in lean_rounds[0]["violations"])
    # Round 2 MUST fail with verify_lean_axioms_failed / disallowed_lean_axiom (`native_decide`)
    assert lean_rounds[1]["passed"] is False
    assert any(
        "verify_lean_axioms_failed" in v or "disallowed_lean_axiom" in v
        for v in lean_rounds[1]["violations"]
    )
    # Round 3 MUST pass genuine kernel compilation + target declaration axiom check
    assert lean_rounds[2]["passed"] is True
    assert lean_rounds[2]["target_decl"] == "AroProofs.Discovery.d40_prefix_exact"
    assert (run_store.directory / "lean-proof-receipt.json").is_file()


def test_default_lean_verifier_offline_shim_exercises_production_cli_path(
    monkeypatch, run_store
):
    """Exercise production lean_prover_loop (lean_verifier=None) via noexec-safe in-process engine.lean_verifier."""
    install_inprocess_lean_simulator(monkeypatch)
    real_run_bounded = workflow_graph_mod.run_bounded_command
    verifier_invocations: list[list[str]] = []

    def dispatch_bounded(argv, *, cwd, timeout_sec, scratch=None, stdin=""):
        cmd = [str(a) for a in argv]
        if len(cmd) >= 5 and cmd[1:4] == ["-B", "-m", "engine.lean_verifier"]:
            verifier_invocations.append(cmd)
            out_buf, err_buf = io.StringIO(), io.StringIO()
            with contextlib.redirect_stdout(out_buf), contextlib.redirect_stderr(err_buf):
                rc = lean_verifier_mod.main(cmd[4:])
            return workflow_graph_mod.CommandResult(
                cmd, rc, out_buf.getvalue().encode("utf-8"), err_buf.getvalue().encode("utf-8")
            )
        return real_run_bounded(argv, cwd=cwd, timeout_sec=timeout_sec, scratch=scratch, stdin=stdin)

    monkeypatch.setattr(workflow_graph_mod, "run_bounded_command", dispatch_bounded)
    _run_default_lean_verifier_progressive_flow(run_store)
    assert any(len(c) > 4 and c[4] == "compile" for c in verifier_invocations)
    assert any(
        len(c) > 4 and c[4] == "audit-axioms" and "AroProofs.Discovery.d40_prefix_exact" in c
        for c in verifier_invocations
    )


def test_default_lean_verifier_never_advances_broken_proof_over_all_4_rounds(run_store):
    """Production live path with persistent broken Lean source MUST stop at Stage.STOP, never AUDIT."""
    conjecture_json = json.dumps(
        {
            "conjecture_id": "conj-broken-1eq2",
            "statement": "Parametric broken theorem test for all d >= 20, T >= 10.",
            "taxonomy": "exact_reformulation",
            "assumptions": ["box_uncertainty"],
            "dimension_regime": "d >= 20, T >= 10",
            "tested_dimension": 40,
            "is_parametric": True,
            "parameter_quantification": "for all d >= 20, T >= 10",
            "claims_scalability": True,
            "lean_target_decl": "d40_prefix_exact",
            "lean_module": "AroProofs.Inventory",
        }
    )

    def pi_always_broken(argv, *, cwd, timeout_sec, max_output_bytes, stdin="", scratch=None, env=None):
        joined = " ".join(argv) + " " + stdin
        if "Synthesize Lean 4" in joined:
            return _fake_capture("theorem d40_prefix_exact : (1:Nat) = 2 := by simp\n", argv=argv)
        return _fake_capture(conjecture_json, argv=argv)

    gemini_sdk = _StubGeminiSDK(
        {
            "NOVELTY_VERDICT": "NOVELTY_VERDICT: NOVEL\nChecked.",
            "PARITY_VERDICT": "PARITY_VERDICT: ALIGNED\nAligned.",
            "default": "NO FINDINGS",
        }
    )
    bundle = LiveAdapterBundle(
        astra=PiAstraAdapter(command_runner=pi_always_broken),
        neon=NeonAdapter(backend="gemini_api", reasoning_level="high", api_client=gemini_sdk),
    )
    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-broken-1eq2",
        mode="live",
        adapters=bundle,
        check_git_clean=False,
        adversarial_falsifier=lambda _c, _cand: FalsificationOutcome(survived=True, oracle_name="exact_lp"),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.STOP
    assert state["ledger"]["rounds"][Stage.PROOF] == 4
    assert Stage.AUDIT not in state["ledger"]["rounds"]
    assert all(
        any("lake_build_failed" in v for v in r["violations"])
        for r in state["artifacts"]["lean_rounds"]
    )


def test_falsify_first_recomputes_lp_spec_and_never_poisons_graveyard_from_unverified_llm_costs(run_store):
    """Live falsify_first must recompute LP specs via solve_exact_lp and ignore unverified LLM cost lists."""
    runtime_graveyard = run_store.directory / "graveyard_runtime.json"

    # Case 1: LLM attaches ONLY unverified cost vectors (with a fake refutation claiming V_ADR > V_ARO)
    # and NO LP matrices. falsify_first must NOT poison GraveyardMemory from unverified LLM numbers.
    unverified_spec_json = json.dumps(
        {
            "conjecture_id": "conj-unverified-llm-costs",
            "statement": "Parametric causal recourse bound for all d >= 20, T >= 10.",
            "taxonomy": "exact_reformulation",
            "assumptions": ["box_uncertainty"],
            "dimension_regime": "d >= 20, T >= 10",
            "tested_dimension": 40,
            "is_parametric": True,
            "parameter_quantification": "for all d >= 20, T >= 10",
            "claims_scalability": True,
            "falsification_spec": {
                "instance_id": "unverified-llm-only",
                "vertices": [[0], [1]],
                "adaptive_optima": ["1", "2"],
                "affine_costs": ["2", "2"],
            },
        }
    )

    # Case 2: LLM supplies a real LP-formulated cross-polytope instance (even with bogus optimistic costs).
    # solve_exact_lp independently computes V_ARO=1 < V_ADR=2 (gap=1) -> genuine REFUTED stored in Graveyard!
    lp_refuted_json = json.dumps(
        {
            "conjecture_id": "conj-lp-recomputed-gap",
            "statement": "Parametric cross-polytope ADR claim for all d >= 20, T >= 10.",
            "taxonomy": "policy_class_exactness",
            "assumptions": ["cross_polytope_uncertainty", "fixed_recourse"],
            "dimension_regime": "d >= 20, T >= 10",
            "tested_dimension": 40,
            "is_parametric": True,
            "parameter_quantification": "for all d >= 20, T >= 10",
            "claims_scalability": True,
            "falsification_spec": {
                "instance_id": "cross-polytope-n2",
                "vertices": [[1, 0], [-1, 0], [0, 1], [0, -1]],
                "c_y": ["0", "0", "1"],
                "A_y": [
                    ["-1", "0", "0"],
                    ["-1", "0", "0"],
                    ["0", "-1", "0"],
                    ["0", "-1", "0"],
                    ["1", "1", "-1"],
                ],
                "b": ["0", "0", "0", "0", "0"],
                "B_v": [
                    ["-1", "0"],
                    ["1", "0"],
                    ["0", "-1"],
                    ["0", "1"],
                    ["0", "0"],
                ],
                "adaptive_optima": ["1", "1", "1", "1"],
                "affine_costs": ["1", "1", "1", "1"],
            },
        }
    )
    gemini_sdk = _StubGeminiSDK(
        {
            "NOVELTY_VERDICT": "NOVELTY_VERDICT: NOVEL\nChecked.",
            "default": "NO FINDINGS",
        }
    )

    # Run Case 2 first (fast: refuted in-process by exact LP, zero T1-T7 or proof calls!)
    s_lp = DurableRunStore("lp-recomputed-refute", run_store.directory.parent)
    proof_called = []
    g_lp = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-lp-recomputed-gap",
        mode="live",
        adapters=LiveAdapterBundle(
            astra=PiAstraAdapter(command_runner=lambda *a, **kw: _fake_capture(lp_refuted_json)),
            neon=NeonAdapter(backend="gemini_api", api_client=gemini_sdk),
        ),
        runtime_graveyard_path=runtime_graveyard,
        check_git_clean=False,
        lean_synthesizer=lambda *a, **kw: proof_called.append(True),
    )
    st_lp = g_lp.execute(s_lp, SHA)
    assert st_lp["stage"] == Stage.REFUTED
    assert not proof_called
    assert Stage.PROOF not in st_lp["ledger"]["rounds"]
    ce = st_lp["artifacts"]["counterexample"]
    assert ce["instance"]["lp_recomputed"] == "true"
    assert Fraction(ce["instance"]["v_aro"]) == Fraction(1)
    assert Fraction(ce["instance"]["v_adr"]) == Fraction(2)
    assert Fraction(ce["instance"]["gap"]) == Fraction(1)

    # Run Case 1: unverified LLM cost vectors (with vertices=[[0],[1]], adaptive=['1','2'], affine=['2','2'])
    # must NOT refute or poison GraveyardMemory.
    g_unv = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-unverified-llm-costs",
        mode="live",
        adapters=LiveAdapterBundle(
            astra=PiAstraAdapter(command_runner=lambda *a, **kw: _fake_capture(unverified_spec_json)),
            neon=NeonAdapter(backend="gemini_api", api_client=gemini_sdk),
        ),
        runtime_graveyard_path=run_store.directory / "graveyard_case1.json",
        check_git_clean=False,
        lean_synthesizer=lambda _c, _cand, _r, _e: {
            "lean_source": "theorem bad : True := by sorry\n",
            "target": "AroProofs.Inventory",
        },
    )
    st_unv = g_unv.execute(run_store, SHA)
    # Must survive falsify_first (via T1-T7 controls) and reach PROOF (not falsely REFUTED!)
    assert st_unv["stage"] != Stage.REFUTED
    assert Stage.PROOF in st_unv["ledger"]["rounds"]
    assert not (run_store.directory / "graveyard_case1.json").exists()


def test_exact_rational_falsifier_lp_infeasible_adr_with_feasible_aro_refutes():
    """If adaptive LP is optimal at every vertex while full-matrix ADR LP is infeasible, V_ADR = +inf > V_ARO."""
    # Vertices in 1D: {-1, 0, 1}. Require y = v^2 (exact equality via y <= v^2 and -y <= -v^2).
    # Adaptive: feasible at every vertex (y=1 at +/-1, y=0 at 0), V_ARO = 1.
    # Affine y(v) = a + b*v: a-b=1, a=0, a+b=1 -> impossible (infeasible ADR)!
    res = run_exact_rational_falsifier(
        {
            "instance_id": "nonaffine-equality-infeasible-adr",
            "vertices": [[-1], [0], [1]],
            "c_y": ["1"],
            "constraints_per_vertex": [
                [[["1"], "1"], [["-1"], "-1"]],  # y == 1 at v = -1
                [[["1"], "0"], [["-1"], "0"]],   # y == 0 at v =  0
                [[["1"], "1"], [["-1"], "-1"]],  # y == 1 at v =  1
            ],
        }
    )
    assert res.survived is False
    assert res.exact_rationals["v_aro"] == "1"
    assert res.exact_rationals["v_adr"] == "infeasible"
    assert res.exact_rationals["gap"] == "inf"
    assert res.exact_rationals["lp_recomputed"] == "true"


def test_falsify_first_descopes_already_lean_proved_atlas_statement(run_store):
    """Proposed conjecture duplicating an Atlas lean_proved statement MUST descope before falsification."""
    atlas_stmt = (
        "Linear system x_{t+1} = A x_t + B u_t + E w_t on horizon T = r + q with box controls "
        "u_t in [umin, umax] and box disturbances w_t in [-rho, rho]^p; single exact state "
        "measurement at closure time r."
    )
    falsify_called = []
    proof_called = []
    graph = build_autonomous_discovery(
        BudgetSpec(),
        claim_key="conj-atlas-duplicate-probe",
        mode="offline",
        check_git_clean=False,
        conjecture_proposer=lambda _c, _p, _l: ConjectureCandidate(
            conjecture_id="conj-atlas-duplicate-probe",
            statement=atlas_stmt,
            taxonomy="exact_reformulation",
            assumptions=("box_uncertainty",),
            tested_dimension=40,
            is_parametric=True,
            parameter_quantification="for all d >= 20",
            claims_scalability=True,
        ),
        adversarial_falsifier=lambda *a, **kw: falsify_called.append(True),
        lean_synthesizer=lambda *a, **kw: proof_called.append(True),
    )
    state = graph.execute(run_store, SHA)
    assert state["stage"] == Stage.DESCOPED
    assert "def-ogu-system" in state["history"][-1]["reason"]
    assert not falsify_called
    assert not proof_called
    assert Stage.PROOF not in state["ledger"]["rounds"]




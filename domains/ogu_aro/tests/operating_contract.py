"""Cross-file contracts for the public stage pack; collected by test_domain_adapter."""

import hashlib
import json
import re
from fractions import Fraction
from pathlib import Path

import pytest
import yaml

from domains.ogu_aro import OguAroDomainAdapter
from verification.falsifiers import battery_t1_t7

ROOT = Path(__file__).resolve().parents[3]
STAGES = {
    "lit-cartography",
    "phase-sweep",
    "falsify-gate",
    "proof-gate",
    "adversarial-referee",
    "dossier-synthesis",
    "ar-v3-math",
    "ar-v3-cleanup",
}
SKILLS = {
    "falsify-t1-t7",
    "lakatos-refiner",
    "phase-sweep-colab",
    "lean4-frozen-core",
    "siam-referee",
    "territory-dossier",
}
RUBRICS = {
    "formalist": ["C1-C4", "Semantic Fidelity", "Anti-Toy Gate", "Quot.sound"],
    "siam-editor": ["[L, U]", "ldr_sparsity", "policy_class_exactness", "physical"],
    "falsify-first": ["-B -O", "empty", "Z3", "Fraction"],
    "public-hygiene": ["MIT", "PII", "host paths", "attested"],
}
WITNESSES = {
    "D1",
    "D2",
    "E-rank1",
    "A-S1",
    "O8-sion-gap",
    "O4-supermodular-synergy",
    "O1-fullrank-shear-gap",
    "O2-separable-lifting-gap",
    "T2-xu-burer-soc",
    "T3-chen-zhang",
    "T4-gtw25",
    "T5-beg18",
}
DOSSIER = {
    "theory_and_algorithm",
    "necessity_matrix",
    "phase_diagram_csv_pdf",
    "applicability_verdict",
    "english_manuscript_pdf",
    "frontier_spawns",
}


class TestOperatingContract:
    def test_native_profiles_and_scope(self):
        pack = json.loads((ROOT / "pipeline/profiles.json").read_text())
        schema = json.loads((ROOT / "pipeline" / pack["$schema"]).read_text())
        assert pack["schema_version"] == schema["properties"]["schema_version"]["const"] == 3
        assert set(schema["properties"]["profiles"]["required"]) == set(pack["profiles"]) == STAGES
        policy = pack["policy"]
        assert policy["fail_closed"] is policy["read_only_candidate"] is True
        assert policy["network"] == "none" and policy["cloud_default"] == "disabled"
        assert type(policy["max_cloud_eur_per_day"]) in (int, float)
        assert 0 <= policy["max_cloud_eur_per_day"] <= 3
        assert policy["budget_scope"] == "aggregate_all_jobs"
        assert (
            policy["attestation"] == "human_only"
            and policy["on_missing_budget_or_evidence"] == "hold"
        )
        assert policy["heavy_math_models"] == [
            "google/gemini-4-neon",
            "openai/gpt-6.3-astra",
        ]
        assert policy["referee_panel_families"] == {
            "google": "gemini-4-neon",
            "openai": "gpt-6.3-astra",
            "anthropic": "claude-opus-5.5",
        }
        assert policy["offline_referee_accept_allowed"] is False
        assert "gemini-4-carbon" not in (ROOT / "pipeline/profiles.json").read_text()
        targets = set(re.findall(r"^(verify[-\w]*):", (ROOT / "Makefile").read_text(), re.M))
        skills, rubrics = set(), set()
        for name, profile in pack["profiles"].items():
            assert profile["branch"] == (
                "feat/ar-v3-cleanup" if name == "ar-v3-cleanup" else "feat/ar-v3"
            )
            assert profile["allowTestDeletion"] is False and profile["l1Profile"] == "python-node"
            assert profile["skills"] and profile["rubrics"] and profile["checks"]
            skills.update(profile["skills"])
            rubrics.update(profile["rubrics"])
            for check in profile["checks"]:
                assert set(check) == {"image", "argv", "cwd", "timeoutMs"}
                assert re.fullmatch(r"sha256:[0-9a-f]{64}", check["image"])
                assert (
                    check["cwd"] == "."
                    and type(check["timeoutMs"]) is int
                    and check["timeoutMs"] > 0
                )
                argv = check["argv"]
                if argv[0] == "make":
                    assert argv[1:] and set(argv[1:]) <= targets
                else:
                    frozen_check = (
                        "from verification.gates.verify_claim import ROOT, check_frozen_core; "
                        "errors = check_frozen_core(ROOT); "
                        "raise SystemExit('\\n'.join(errors) if errors else 0)"
                    )
                    assert argv in (
                        ["pytest", "-q", "domains"],
                        ["python3", "-B", "-c", frozen_check],
                        ["python3", "-B", "-m", "pipeline.check_falsification"],
                        ["python3", "-B", "-m", "pipeline.check_snapshot_hygiene"],
                        ["python3", "-B", "-m", "domains.ogu_aro"],
                    )
        assert skills == SKILLS and rubrics == RUBRICS.keys()
        assert pack["profiles"]["proof-gate"]["required_kernel_receipt"] == {
            "bind": "candidate_sha",
            "network": "none",
            "argv": ["python3", "-B", "verification/gates/verify_claim.py", "--gate=g3", "--json"],
        }
        assert any(
            "pipeline.check_falsification" in c["argv"]
            for c in pack["profiles"]["falsify-gate"]["checks"]
        )

    @pytest.mark.parametrize("name", sorted(SKILLS))
    def test_executable_skill_card(self, name):
        text = (ROOT / ".agents/skills" / name / "SKILL.md").read_text()
        _, header, body = text.split("---\n", 2)
        meta = yaml.safe_load(header)
        assert (
            meta["name"] == name
            and isinstance(meta["description"], str)
            and meta["description"].strip()
        )
        assert "```sh\n" in body and "checklist" in body.lower() and "failure modes" in body.lower()
        assert not re.search(r"\b(TODO|TBD)\b", body)

    @pytest.mark.parametrize("name,terms", RUBRICS.items())
    def test_rubric_has_rejection_and_role_criteria(self, name, terms):
        text = (ROOT / "pipeline/review-rubrics" / f"{name}.md").read_text()
        assert "REWORK" in text and all(term in text for term in terms)

    @pytest.mark.parametrize(
        "spec_id,tier,decisive",
        [
            ("tier1_ogu_aro_bridge", "L1", ["F1-F2", "F3", "F4"]),
            ("tier2a_closure_scheduling", "L2A", ["H-O4-2", "H-G1-1", "P2", "P1", "P4"]),
            (
                "tier2b_causal_adr_lifting",
                "L2B",
                ["Dai-Ho", "Lu-Sturt", "H-O8-1", "P4", "P5", "P6", "P7"],
            ),
            ("tier3_frontier_nonrectangular", "L3", ["P3", "K-adaptability"]),
        ],
    )
    def test_campaign_contract_and_physical_pages(self, spec_id, tier, decisive):
        adapter = OguAroDomainAdapter()
        spec = adapter.load_problem_spec(spec_id)
        assert spec["tier"] == tier and spec["domain"] == "ogu_aro"
        assert all(
            spec["model_family"][k].strip()
            for k in ("dynamics", "information", "uncertainty", "cost")
        )
        question = spec["central_question"]
        assert question["question"] and all(
            word in " ".join(question["targets"]) for word in decisive
        )
        assert spec["result_taxonomy"] and set(spec["result_taxonomy"]) <= {
            "exact_reformulation",
            "policy_class_exactness",
            "ldr_sparsity",
            "feasibility_and_stability",
        }
        assert question["boundary_witnesses"] and set(question["boundary_witnesses"]) <= WITNESSES
        assert question["sweep"] and all(question["sweep"].values())
        cert = spec["certificate_requirement"]
        assert cert["lower"] and cert["upper"] and Fraction(cert["epsilon"]) >= 0
        assert cert["direction"] == ("maximize_reward" if tier == "L1" else "minimize_cost")
        literature = spec["seed_literature"]
        assert literature["anchors"] and all(
            literature["queries"][k] for k in ("arxiv", "semantic_scholar")
        )
        source_pins = json.loads((ROOT / "corpus/public-omitted-pdfs.json").read_text())
        catalogue = {
            p["corpus_path"]: p
            for p in json.loads((ROOT / "research/literature/catalog.json").read_text())["papers"]
        }
        for anchor in literature["anchors"]:
            path = anchor["path"]
            assert adapter.check_corpus_anchor(path)
            if (ROOT / path).is_file():
                assert anchor["sha256"] == hashlib.sha256((ROOT / path).read_bytes()).hexdigest()
                assert anchor["sha256"] == catalogue[path]["pdf_sha256"]
                page_count = catalogue[path]["page_count"]
            else:
                assert anchor["sha256"] == source_pins[path]["sha256"]
                page_count = source_pins[path]["page_count"]
            pages = anchor["physical_pages"]
            assert pages and all(type(p) is int and 1 <= p <= page_count for p in pages)
        budget = spec["compute_budget"]
        assert 0 <= budget["max_daily_eur"] <= 3 and budget["max_colab_cu"] >= 0
        assert budget["max_lakatos_iters"] > 0 and budget["max_lean_targets"] > 0
        stop = spec["termination_criteria"]
        assert (
            set(stop["artifacts"]) == DOSSIER
            and stop["referee"] == "ACCEPT"
            and stop["decisive_test"]
        )

    def test_registry_binds_each_minimal_witness_to_executable_inputs(self):
        rows = OguAroDomainAdapter().list_graveyard_witnesses()
        assert {r["id"] for r in rows} >= WITNESSES
        for row in rows:
            dims = row["minimal_dimensions"]
            assert dims and all(type(n) is int and n > 0 for n in dims.values())
            assert row["refuted_hypothesis"].strip() and row["checks"]
            for check in row["checks"]:
                if "module" in check:
                    assert check["module"] == battery_t1_t7.__name__
                    assert check["function"] == "run_" + row["id"].split("-")[0].lower()
                    assert callable(getattr(battery_t1_t7, check["function"]))
                else:
                    script = (ROOT / check["script"]).resolve(strict=True)
                    assert script.is_relative_to(ROOT / "research/counterexamples")
                    assert script.suffix == ".py" and script.parent.name == "checks"
                    for arg in check["args"]:
                        path = (ROOT / arg).resolve(strict=True)
                        assert path.parent == script.parent and path.suffix == ".json"

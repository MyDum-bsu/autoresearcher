"""Tests for the domain-agnostic problem-spec schema."""

import copy
from pathlib import Path

import pytest
import yaml

from engine.spec_schema import (
    CANONICAL_TAXONOMY,
    ComputeBudget,
    ProblemSpec,
    SpecValidationError,
    load_problem_spec,
    validate_problem_spec,
)

REPO_ROOT = Path(__file__).resolve().parents[2]
SPEC_DIR = REPO_ROOT / "domains" / "ogu_aro" / "problem_specs"
REAL_SPECS = {
    "tier1_ogu_aro_bridge": "L1",
    "tier2a_closure_scheduling": "L2A",
    "tier2b_causal_adr_lifting": "L2B",
    "tier3_frontier_nonrectangular": "L3",
}


def valid_spec_dict() -> dict:
    return {
        "spec_id": "valid_spec",
        "tier": "L1",
        "domain": "schema_test_domain",
        "title": "A minimally valid problem specification",
        "model_family": {
            "dynamics": "Deterministic finite dynamics.",
            "information": "The controller observes the state.",
            "uncertainty": "A bounded finite uncertainty set.",
            "cost": "Minimize terminal cost.",
        },
        "central_question": {
            "question": "Does the test policy class attain exactness?",
            "targets": ["Establish a sound bound."],
            "sweep": {
                "horizon": [2, 3],
                "closure": {"first": 1, "last": 2, "step": 1},
                "replicates": 2,
            },
            "boundary_witnesses": ["small-gap-instance"],
        },
        "result_taxonomy": ["exact_reformulation"],
        "certificate_requirement": {
            "direction": "minimize_cost",
            "lower": "Certify a relaxation lower bound.",
            "upper": "Replay a feasible policy upper bound.",
            "epsilon": "0",
            "acceptance": "The interval width is at most epsilon.",
        },
        "seed_literature": {
            "anchors": [
                {
                    "path": "corpus/example.pdf",
                    "sha256": "a" * 64,
                    "physical_pages": [1, 2],
                }
            ],
            "queries": {
                "arxiv": "exact robust optimization",
                "semantic_scholar": "exact robust optimization",
            },
        },
        "compute_budget": {
            "max_colab_cu": 1,
            "max_daily_eur": 2,
            "max_lakatos_iters": 1,
            "max_lean_targets": 1,
        },
        "termination_criteria": {
            "artifacts": [
                "theory_and_algorithm",
                "necessity_matrix",
                "phase_diagram_csv_pdf",
                "applicability_verdict",
                "english_manuscript_pdf",
                "frontier_spawns",
            ],
            "referee": "ACCEPT",
            "decisive_test": "The certified interval closes or a counterexample is produced.",
        },
    }


def mutated_spec(mutator) -> dict:
    spec = copy.deepcopy(valid_spec_dict())
    mutator(spec)
    return spec


@pytest.mark.parametrize("spec_id,tier", sorted(REAL_SPECS.items()))
def test_real_problem_specs_load_cleanly(spec_id, tier):
    path = SPEC_DIR / f"{spec_id}.yaml"
    loaded = load_problem_spec(path)
    revalidated = validate_problem_spec(loaded.raw, spec_id=spec_id)
    assert isinstance(loaded, ProblemSpec)
    assert isinstance(revalidated.compute_budget, ComputeBudget)
    assert loaded.tier == tier
    assert loaded.result_taxonomy
    assert set(loaded.result_taxonomy) <= CANONICAL_TAXONOMY
    assert loaded.raw["spec_id"] == spec_id


def test_valid_fixture_accepted_and_canonical_values_exposed():
    spec = validate_problem_spec(valid_spec_dict())
    assert spec.spec_id == "valid_spec"
    assert spec.result_taxonomy == ("exact_reformulation",)
    assert spec.compute_budget.max_daily_eur == 2
    assert spec.raw["spec_id"] == "valid_spec"


def test_daily_eur_exactly_at_cap_accepted():
    spec = mutated_spec(lambda data: data["compute_budget"].update({"max_daily_eur": 3}))
    assert validate_problem_spec(spec).compute_budget.max_daily_eur == 3


def test_external_anchor_with_arxiv_id_accepted():
    spec = mutated_spec(
        lambda data: data["seed_literature"].update({"anchors": [{"arxiv": "2401.00001"}]})
    )
    assert validate_problem_spec(spec).seed_literature["anchors"] == [{"arxiv": "2401.00001"}]


NEGATIVE_MUTATIONS = [
    pytest.param(
        lambda data: data.update({"tier": "L5"}),
        "invalid_tier",
        id="bad_tier",
    ),
    pytest.param(
        lambda data: data.pop("result_taxonomy"),
        "missing top-level key 'result_taxonomy'",
        id="missing_result_taxonomy",
    ),
    pytest.param(
        lambda data: data.update({"result_taxonomy": ["approximate_optimization"]}),
        "invalid_result_taxonomy",
        id="noncanonical_taxonomy_value",
    ),
    pytest.param(
        lambda data: data.update({"result_taxonomy": []}),
        "invalid_result_taxonomy",
        id="empty_result_taxonomy",
    ),
    pytest.param(
        lambda data: data["compute_budget"].update({"max_daily_eur": 4}),
        "invalid_compute_budget",
        id="daily_eur_cap_violation",
    ),
    pytest.param(
        lambda data: data["compute_budget"].update({"max_colab_cu": 0}),
        "invalid_compute_budget",
        id="zero_colab_cu",
    ),
    pytest.param(
        lambda data: data["compute_budget"].update({"max_colab_cu": True}),
        "invalid_compute_budget",
        id="bool_colab_cu",
    ),
    pytest.param(
        lambda data: data["compute_budget"].update({"max_lakatos_iters": 0}),
        "invalid_compute_budget",
        id="zero_lakatos_iters",
    ),
    pytest.param(
        lambda data: data["compute_budget"].pop("max_colab_cu"),
        "invalid_compute_budget",
        id="missing_compute_budget_key",
    ),
    pytest.param(
        lambda data: data.update({"unexpected_extra": True}),
        "unexpected top-level key",
        id="extra_top_level_key",
    ),
    pytest.param(
        lambda data: data.pop("title"),
        "missing top-level key 'title'",
        id="missing_top_level_key",
    ),
    pytest.param(
        lambda data: data["certificate_requirement"].update({"direction": "maximize_cost"}),
        "invalid_certificate_requirement",
        id="invalid_certificate_direction",
    ),
    pytest.param(
        lambda data: data["certificate_requirement"].update({"epsilon": "-1/2"}),
        "invalid_certificate_requirement",
        id="negative_epsilon",
    ),
    pytest.param(
        lambda data: data["certificate_requirement"].update({"epsilon": "not-a-fraction"}),
        "invalid_certificate_requirement",
        id="unparseable_epsilon",
    ),
    pytest.param(
        lambda data: data["seed_literature"]["anchors"][0].update({"sha256": "z" * 64}),
        "invalid_seed_literature",
        id="bad_anchor_sha256",
    ),
    pytest.param(
        lambda data: data["seed_literature"]["anchors"][0].update({"physical_pages": [1, 1]}),
        "invalid_seed_literature",
        id="duplicate_anchor_pages",
    ),
    pytest.param(
        lambda data: data["seed_literature"]["anchors"][0].update({"path": "corpus/../x.pdf"}),
        "invalid_seed_literature",
        id="escaping_anchor_path",
    ),
    pytest.param(
        lambda data: data["central_question"].update({"taxonomy": ["exact_reformulation"]}),
        "invalid_central_question",
        id="legacy_central_question_taxonomy",
    ),
    pytest.param(
        lambda data: data["central_question"]["sweep"].update(
            {"closure": {"first": 5, "last": 1, "step": 1}}
        ),
        "invalid_central_question",
        id="reversed_sweep_range",
    ),
]


@pytest.mark.parametrize("mutator,match", NEGATIVE_MUTATIONS)
def test_invalid_specs_raise_aggregated_validation_error(mutator, match):
    spec = mutated_spec(mutator)
    with pytest.raises(SpecValidationError, match=match):
        validate_problem_spec(spec)


def test_validation_error_aggregates_multiple_violations():
    spec = mutated_spec(
        lambda data: (
            data.update({"tier": "L5"}),
            data["compute_budget"].update({"max_daily_eur": 4}),
        )
    )
    with pytest.raises(SpecValidationError) as error:
        validate_problem_spec(spec)
    message = str(error.value)
    assert "invalid_tier" in message
    assert "invalid_compute_budget" in message
    assert len(message.splitlines()) >= 2


def test_load_problem_spec_rejects_duplicate_yaml_keys(tmp_path):
    spec = valid_spec_dict()
    text = yaml.safe_dump(spec, sort_keys=False)
    duplicate_text = text.replace(
        "spec_id: valid_spec\n", "spec_id: valid_spec\nspec_id: valid_spec\n", 1
    )
    path = tmp_path / "valid_spec.yaml"
    path.write_text(duplicate_text, encoding="utf-8")
    with pytest.raises(SpecValidationError, match="duplicate key"):
        load_problem_spec(path)


def test_load_problem_spec_rejects_spec_id_filename_mismatch(tmp_path):
    path = tmp_path / "different_name.yaml"
    path.write_text(yaml.safe_dump(valid_spec_dict(), sort_keys=False), encoding="utf-8")
    with pytest.raises(SpecValidationError, match="invalid_spec_id"):
        load_problem_spec(path)


def test_load_problem_spec_accepts_matching_filename(tmp_path):
    path = tmp_path / "valid_spec.yaml"
    path.write_text(yaml.safe_dump(valid_spec_dict(), sort_keys=False), encoding="utf-8")
    loaded = load_problem_spec(path)
    assert loaded.spec_id == "valid_spec"

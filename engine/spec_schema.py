"""Reusable domain-agnostic schema for Autoresearcher v3 problem specs.

The validator in this module checks only the portable scientific contract:
structure, value types, taxonomy membership, certificate shape, literature
reference shape, and compute-budget safety limits. Domain-specific grounding,
such as corpus file existence or witness registries, belongs to a domain
adapter layer.
"""

from __future__ import annotations

import math
import re
from dataclasses import dataclass
from fractions import Fraction
from pathlib import Path
from typing import Any, Iterable

import yaml

CANONICAL_TAXONOMY = frozenset(
    {
        "exact_reformulation",
        "policy_class_exactness",
        "ldr_sparsity",
        "feasibility_and_stability",
    }
)

_SPEC_ID_RE = re.compile(r"^[a-z0-9_]+$")
_SHA256_RE = re.compile(r"^[a-f0-9]{64}$")
_TIERS = frozenset({"L0", "L1", "L2A", "L2B", "L3"})
_TOP_LEVEL_FIELDS = frozenset(
    {
        "spec_id",
        "tier",
        "domain",
        "title",
        "model_family",
        "central_question",
        "result_taxonomy",
        "certificate_requirement",
        "seed_literature",
        "compute_budget",
        "termination_criteria",
    }
)
_MODEL_FIELDS = frozenset({"dynamics", "information", "uncertainty", "cost"})
_QUESTION_FIELDS = frozenset({"question", "targets", "sweep", "boundary_witnesses"})
_CERTIFICATE_FIELDS = frozenset({"direction", "lower", "upper", "epsilon", "acceptance"})
_LITERATURE_FIELDS = frozenset({"anchors", "queries"})
_QUERY_FIELDS = frozenset({"arxiv", "semantic_scholar"})
_CORPUS_ANCHOR_FIELDS = frozenset({"path", "sha256", "physical_pages"})
_EXTERNAL_ANCHOR_FIELDS = frozenset({"arxiv", "doi", "note"})
_COMPUTE_BUDGET_FIELDS = frozenset(
    {"max_colab_cu", "max_daily_eur", "max_lakatos_iters", "max_lean_targets"}
)
_TERMINATION_FIELDS = frozenset({"artifacts", "referee", "decisive_test"})
_DOSSIER_ARTIFACTS = frozenset(
    {
        "theory_and_algorithm",
        "necessity_matrix",
        "phase_diagram_csv_pdf",
        "applicability_verdict",
        "english_manuscript_pdf",
        "frontier_spawns",
    }
)
_CERTIFICATE_DIRECTIONS = frozenset({"maximize_reward", "minimize_cost"})
_DAILY_EUR_CAP = 3.0


class SpecValidationError(ValueError):
    """Aggregated problem-spec validation failure."""


@dataclass(frozen=True)
class ComputeBudget:
    """Validated compute-budget limits for one problem spec."""

    max_colab_cu: int | float
    max_daily_eur: int | float
    max_lakatos_iters: int
    max_lean_targets: int


@dataclass(frozen=True)
class ProblemSpec:
    """Validated immutable view of a problem-spec mapping."""

    spec_id: str
    tier: str
    domain: str
    title: str
    model_family: dict[str, Any]
    central_question: dict[str, Any]
    result_taxonomy: tuple[str, ...]
    certificate_requirement: dict[str, Any]
    seed_literature: dict[str, Any]
    compute_budget: ComputeBudget
    termination_criteria: dict[str, Any]
    raw: dict[str, Any]


class _UniqueKeyLoader(yaml.SafeLoader):
    pass


def _construct_unique_mapping(loader, node, _deep=False):
    if not isinstance(node, yaml.MappingNode):
        raise yaml.constructor.ConstructorError(None, None, "expected a mapping", node.start_mark)
    mapping = {}
    for key_node, value_node in node.value:
        key = loader.construct_object(key_node, deep=True)
        try:
            hash(key)
        except TypeError as error:
            raise yaml.constructor.ConstructorError(
                "while constructing a mapping",
                node.start_mark,
                f"found unhashable key {key!r}",
                key_node.start_mark,
            ) from error
        if key in mapping:
            raise yaml.constructor.ConstructorError(
                "while constructing a mapping",
                node.start_mark,
                f"found duplicate key {key!r}",
                key_node.start_mark,
            )
        mapping[key] = loader.construct_object(value_node, deep=True)
    return mapping


_UniqueKeyLoader.add_constructor(
    yaml.resolver.BaseResolver.DEFAULT_MAPPING_TAG, _construct_unique_mapping
)


def _nonblank(value: Any) -> bool:
    return isinstance(value, str) and bool(value.strip())


def _sorted_keys(values: Iterable[Any]) -> list[Any]:
    return sorted(values, key=repr)


def _single_line(value: Any) -> str:
    return " ".join(str(value).splitlines())


def _canonical_repo_relative(value: Any) -> bool:
    if not isinstance(value, str) or not value or "\\" in value or "\x00" in value:
        return False
    if value.startswith("/") or value.endswith("/"):
        return False
    parts = value.split("/")
    return bool(parts) and all(part not in ("", ".", "..") for part in parts)


def _add_exact_key_violations(
    value: Any,
    expected: frozenset[str],
    code: str,
    label: str,
    violations: list[str],
) -> bool:
    if not isinstance(value, dict):
        violations.append(f"{code}: {label} must be a mapping")
        return False
    keys = set(value)
    valid_shape = True
    for key in _sorted_keys(expected - keys):
        violations.append(f"{code}: {label} missing key {key!r}")
        valid_shape = False
    for key in _sorted_keys(keys - expected):
        violations.append(f"{code}: {label} has unexpected key {key!r}")
        valid_shape = False
    return valid_shape


def _duplicate_strings(values: list[Any]) -> list[str]:
    seen: set[str] = set()
    duplicates: set[str] = set()
    for value in values:
        if not isinstance(value, str):
            continue
        if value in seen:
            duplicates.add(value)
        seen.add(value)
    return sorted(duplicates)


def _validate_string_list(
    value: Any,
    code: str,
    label: str,
    violations: list[str],
) -> None:
    if not isinstance(value, list):
        violations.append(f"{code}: {label} must be a non-empty list")
        return
    if not value:
        violations.append(f"{code}: {label} must be non-empty")
        return
    for index, item in enumerate(value):
        if not _nonblank(item):
            violations.append(f"{code}: {label}[{index}] must be a nonblank string")
    for duplicate in _duplicate_strings(value):
        violations.append(f"{code}: {label} contains duplicate value {duplicate!r}")


def _validate_spec_id(value: Any, violations: list[str]) -> None:
    if not _nonblank(value) or _SPEC_ID_RE.fullmatch(value) is None:
        violations.append("invalid_spec_id: spec_id must match ^[a-z0-9_]+$")


def _validate_model_family(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value, _MODEL_FIELDS, "invalid_model_family", "model_family", violations
    )
    if not isinstance(value, dict):
        return
    for key in sorted(_MODEL_FIELDS & set(value)):
        if not _nonblank(value[key]):
            violations.append(f"invalid_model_family: {key} must be a nonblank string")


def _validate_sweep_value_list(
    axis: Any,
    rule: list[Any],
    violations: list[str],
) -> None:
    if not rule:
        violations.append(f"invalid_central_question: sweep axis {axis!r} has an empty list")
        return
    scalar_values: list[str | int] = []
    all_valid_types = True
    for index, item in enumerate(rule):
        if _nonblank(item) or type(item) is int:
            scalar_values.append(item)
        else:
            violations.append(
                "invalid_central_question: "
                f"sweep axis {axis!r} value {index} must be a nonblank string or int"
            )
            all_valid_types = False
    if all_valid_types and len(set(scalar_values)) != len(scalar_values):
        violations.append(
            f"invalid_central_question: sweep axis {axis!r} contains duplicate values"
        )


def _validate_sweep_range(axis: Any, rule: dict[Any, Any], violations: list[str]) -> None:
    expected = frozenset({"first", "last", "step"})
    keys = set(rule)
    for key in _sorted_keys(expected - keys):
        violations.append(
            f"invalid_central_question: sweep axis {axis!r} range missing key {key!r}"
        )
    for key in _sorted_keys(keys - expected):
        violations.append(
            f"invalid_central_question: sweep axis {axis!r} range has unexpected key {key!r}"
        )
    integer_shape = True
    for key in _sorted_keys(expected & keys):
        if type(rule[key]) is not int:
            violations.append(
                f"invalid_central_question: sweep axis {axis!r} range key {key!r} must be an int"
            )
            integer_shape = False
    if keys == expected and integer_shape:
        if rule["first"] > rule["last"]:
            violations.append(
                f"invalid_central_question: sweep axis {axis!r} range has first > last"
            )
        if rule["step"] <= 0:
            violations.append(
                f"invalid_central_question: sweep axis {axis!r} range step must be positive"
            )


def _validate_sweep(value: Any, violations: list[str]) -> None:
    if not isinstance(value, dict):
        violations.append("invalid_central_question: sweep must be a non-empty mapping")
        return
    if not value:
        violations.append("invalid_central_question: sweep must be non-empty")
        return
    for axis, rule in value.items():
        if not _nonblank(axis):
            violations.append("invalid_central_question: sweep axis must be a nonblank string")
        if isinstance(rule, list):
            _validate_sweep_value_list(axis, rule, violations)
        elif type(rule) is int:
            if rule <= 0:
                violations.append(
                    f"invalid_central_question: sweep axis {axis!r} scalar must be positive"
                )
        elif isinstance(rule, dict):
            _validate_sweep_range(axis, rule, violations)
        else:
            violations.append(
                f"invalid_central_question: sweep axis {axis!r} has an unsupported rule"
            )


def _validate_central_question(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value,
        _QUESTION_FIELDS,
        "invalid_central_question",
        "central_question",
        violations,
    )
    if not isinstance(value, dict):
        return
    if "question" in value and not _nonblank(value["question"]):
        violations.append("invalid_central_question: question must be a nonblank string")
    if "targets" in value:
        _validate_string_list(
            value["targets"], "invalid_central_question", "targets", violations
        )
    if "boundary_witnesses" in value:
        _validate_string_list(
            value["boundary_witnesses"],
            "invalid_central_question",
            "boundary_witnesses",
            violations,
        )
    if "sweep" in value:
        _validate_sweep(value["sweep"], violations)


def _validate_result_taxonomy(value: Any, violations: list[str]) -> None:
    if not isinstance(value, list):
        violations.append("invalid_result_taxonomy: result_taxonomy must be a non-empty list")
        return
    if not value:
        violations.append("invalid_result_taxonomy: result_taxonomy must be non-empty")
        return
    for index, item in enumerate(value):
        if not isinstance(item, str) or item not in CANONICAL_TAXONOMY:
            violations.append(
                f"invalid_result_taxonomy: entry {index} is not a canonical taxonomy class"
            )
    for duplicate in _duplicate_strings(value):
        violations.append(
            f"invalid_result_taxonomy: duplicate taxonomy class {duplicate!r}"
        )


def _validate_certificate(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value,
        _CERTIFICATE_FIELDS,
        "invalid_certificate_requirement",
        "certificate_requirement",
        violations,
    )
    if not isinstance(value, dict):
        return
    if "direction" in value and (
        not isinstance(value["direction"], str)
        or value["direction"] not in _CERTIFICATE_DIRECTIONS
    ):
        violations.append(
            "invalid_certificate_requirement: direction must be maximize_reward or minimize_cost"
        )
    for key in ("lower", "upper", "acceptance"):
        if key in value and not _nonblank(value[key]):
            violations.append(
                f"invalid_certificate_requirement: {key} must be a nonblank string"
            )
    if "epsilon" in value:
        epsilon = value["epsilon"]
        if not isinstance(epsilon, str) or not epsilon.strip():
            violations.append(
                "invalid_certificate_requirement: epsilon must be a nonblank rational string"
            )
        else:
            try:
                epsilon_value = Fraction(epsilon)
            except (TypeError, ValueError, ZeroDivisionError, OverflowError):
                violations.append(
                    "invalid_certificate_requirement: epsilon must parse as a rational number"
                )
            else:
                if epsilon_value < 0:
                    violations.append(
                        "invalid_certificate_requirement: epsilon must be nonnegative"
                    )


def _validate_queries(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value, _QUERY_FIELDS, "invalid_seed_literature", "queries", violations
    )
    if not isinstance(value, dict):
        return
    for key in sorted(_QUERY_FIELDS & set(value)):
        if not _nonblank(value[key]):
            violations.append(
                f"invalid_seed_literature: query {key!r} must be a nonblank string"
            )


def _validate_corpus_anchor(anchor: dict[Any, Any], index: int, violations: list[str]) -> None:
    path = anchor.get("path")
    if (
        not _canonical_repo_relative(path)
        or not path.startswith("corpus/")
        or not path.lower().endswith(".pdf")
    ):
        violations.append(
            f"invalid_seed_literature: anchor {index} path must be a canonical corpus PDF path"
        )
    digest = anchor.get("sha256")
    if not isinstance(digest, str) or _SHA256_RE.fullmatch(digest) is None:
        violations.append(
            f"invalid_seed_literature: anchor {index} sha256 must be 64 lowercase hex characters"
        )
    pages = anchor.get("physical_pages")
    if not isinstance(pages, list) or not pages:
        violations.append(
            f"invalid_seed_literature: anchor {index} physical_pages must be a non-empty list"
        )
    else:
        integer_pages = True
        for page_index, page in enumerate(pages):
            if type(page) is not int or page <= 0:
                violations.append(
                    "invalid_seed_literature: "
                    f"anchor {index} physical_pages[{page_index}] must be a positive int"
                )
                integer_pages = False
        if integer_pages and len(set(pages)) != len(pages):
            violations.append(
                f"invalid_seed_literature: anchor {index} physical_pages contains duplicates"
            )


def _validate_external_anchor(anchor: dict[Any, Any], index: int, violations: list[str]) -> None:
    keys = set(anchor)
    for key in _sorted_keys(keys - _EXTERNAL_ANCHOR_FIELDS):
        violations.append(
            f"invalid_seed_literature: external anchor {index} has unexpected key {key!r}"
        )
    has_identifier = False
    for key in ("arxiv", "doi"):
        if key in anchor:
            if _nonblank(anchor[key]):
                has_identifier = True
            else:
                violations.append(
                    f"invalid_seed_literature: external anchor {index} {key} must be nonblank"
                )
    if not has_identifier:
        violations.append(
            f"invalid_seed_literature: external anchor {index} requires a nonblank arxiv or doi"
        )
    if "note" in anchor and not isinstance(anchor["note"], str):
        violations.append(
            f"invalid_seed_literature: external anchor {index} note must be a string"
        )


def _validate_anchor(anchor: Any, index: int, violations: list[str]) -> None:
    if not isinstance(anchor, dict):
        violations.append(f"invalid_seed_literature: anchor {index} must be a mapping")
        return
    if set(anchor) == _CORPUS_ANCHOR_FIELDS:
        _validate_corpus_anchor(anchor, index, violations)
        return
    if set(anchor) <= _EXTERNAL_ANCHOR_FIELDS:
        _validate_external_anchor(anchor, index, violations)
        return
    violations.append(
        f"invalid_seed_literature: anchor {index} must be a corpus anchor or an external reference"
    )


def _validate_seed_literature(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value,
        _LITERATURE_FIELDS,
        "invalid_seed_literature",
        "seed_literature",
        violations,
    )
    if not isinstance(value, dict):
        return
    if "queries" in value:
        _validate_queries(value["queries"], violations)
    if "anchors" in value:
        anchors = value["anchors"]
        if not isinstance(anchors, list) or not anchors:
            violations.append("invalid_seed_literature: anchors must be a non-empty list")
        else:
            for index, anchor in enumerate(anchors):
                _validate_anchor(anchor, index, violations)


def _is_finite_number(value: Any) -> bool:
    if type(value) is int:
        return True
    return type(value) is float and math.isfinite(value)


def _validate_compute_budget(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value,
        _COMPUTE_BUDGET_FIELDS,
        "invalid_compute_budget",
        "compute_budget",
        violations,
    )
    if not isinstance(value, dict):
        return
    if "max_colab_cu" in value:
        colab = value["max_colab_cu"]
        if not _is_finite_number(colab) or colab <= 0:
            violations.append(
                "invalid_compute_budget: max_colab_cu must be finite and strictly positive"
            )
    if "max_daily_eur" in value:
        daily = value["max_daily_eur"]
        if not _is_finite_number(daily) or not 0 <= daily <= _DAILY_EUR_CAP:
            violations.append(
                "invalid_compute_budget: max_daily_eur must be finite and within [0, 3.0]"
            )
    for key in ("max_lakatos_iters", "max_lean_targets"):
        if key in value and (type(value[key]) is not int or value[key] < 1):
            violations.append(
                f"invalid_compute_budget: {key} must be an integer greater than or equal to 1"
            )


def _validate_termination(value: Any, violations: list[str]) -> None:
    _add_exact_key_violations(
        value,
        _TERMINATION_FIELDS,
        "invalid_termination_criteria",
        "termination_criteria",
        violations,
    )
    if not isinstance(value, dict):
        return
    if "artifacts" in value:
        artifacts = value["artifacts"]
        if not isinstance(artifacts, list):
            violations.append("invalid_termination_criteria: artifacts must be a list")
        else:
            for index, artifact in enumerate(artifacts):
                if not _nonblank(artifact):
                    violations.append(
                        "invalid_termination_criteria: "
                        f"artifacts[{index}] must be a nonblank string"
                    )
            for duplicate in _duplicate_strings(artifacts):
                violations.append(
                    f"invalid_termination_criteria: duplicate artifact {duplicate!r}"
                )
            string_artifacts = {item for item in artifacts if isinstance(item, str)}
            if string_artifacts != _DOSSIER_ARTIFACTS:
                violations.append(
                    "invalid_termination_criteria: artifacts must equal the canonical artifact set"
                )
    if "referee" in value and value["referee"] != "ACCEPT":
        violations.append("invalid_termination_criteria: referee must be ACCEPT")
    if "decisive_test" in value and not _nonblank(value["decisive_test"]):
        violations.append(
            "invalid_termination_criteria: decisive_test must be a nonblank string"
        )


def validate_problem_spec(data: dict, *, spec_id: str | None = None) -> ProblemSpec:
    """Validate a decoded problem-spec mapping and return its immutable view.

    Every violation is collected before raising :class:`SpecValidationError`.
    """

    violations: list[str] = []
    if not isinstance(data, dict):
        raise SpecValidationError("invalid_problem_spec: root value must be a mapping")

    keys = set(data)
    for key in _sorted_keys(_TOP_LEVEL_FIELDS - keys):
        violations.append(f"invalid_problem_spec: missing top-level key {key!r}")
    for key in _sorted_keys(keys - _TOP_LEVEL_FIELDS):
        violations.append(f"invalid_problem_spec: unexpected top-level key {key!r}")

    if spec_id is not None and data.get("spec_id") != spec_id:
        violations.append(
            f"invalid_spec_id: data spec_id must equal expected spec_id {spec_id!r}"
        )

    if "spec_id" in data:
        _validate_spec_id(data["spec_id"], violations)
    if "title" in data and not _nonblank(data["title"]):
        violations.append("invalid_title: title must be a nonblank string")
    if "tier" in data and (
        not isinstance(data["tier"], str) or data["tier"] not in _TIERS
    ):
        violations.append("invalid_tier: tier must be one of L0, L1, L2A, L2B, L3")
    if "domain" in data and not _nonblank(data["domain"]):
        violations.append("invalid_domain: domain must be a nonblank string")
    if "model_family" in data:
        _validate_model_family(data["model_family"], violations)
    if "central_question" in data:
        _validate_central_question(data["central_question"], violations)
    if "result_taxonomy" in data:
        _validate_result_taxonomy(data["result_taxonomy"], violations)
    if "certificate_requirement" in data:
        _validate_certificate(data["certificate_requirement"], violations)
    if "seed_literature" in data:
        _validate_seed_literature(data["seed_literature"], violations)
    if "compute_budget" in data:
        _validate_compute_budget(data["compute_budget"], violations)
    if "termination_criteria" in data:
        _validate_termination(data["termination_criteria"], violations)

    if violations:
        raise SpecValidationError("\n".join(violations))

    budget = data["compute_budget"]
    return ProblemSpec(
        spec_id=data["spec_id"],
        tier=data["tier"],
        domain=data["domain"],
        title=data["title"],
        model_family=data["model_family"],
        central_question=data["central_question"],
        result_taxonomy=tuple(data["result_taxonomy"]),
        certificate_requirement=data["certificate_requirement"],
        seed_literature=data["seed_literature"],
        compute_budget=ComputeBudget(
            max_colab_cu=budget["max_colab_cu"],
            max_daily_eur=budget["max_daily_eur"],
            max_lakatos_iters=budget["max_lakatos_iters"],
            max_lean_targets=budget["max_lean_targets"],
        ),
        termination_criteria=data["termination_criteria"],
        raw=data,
    )


def load_problem_spec(path: str | Path) -> ProblemSpec:
    """Load a YAML problem spec with duplicate-key rejection and validate it."""

    spec_path = Path(path)
    try:
        text = spec_path.read_text(encoding="utf-8")
    except (OSError, UnicodeError) as error:
        raise SpecValidationError(f"invalid_yaml: unable to read {spec_path.name}") from error
    try:
        data = yaml.load(text, Loader=_UniqueKeyLoader)
    except (yaml.YAMLError, ValueError, RecursionError) as error:
        raise SpecValidationError(f"invalid_yaml: {_single_line(error)}") from error
    if not isinstance(data, dict):
        raise SpecValidationError("invalid_problem_spec: root value must be a mapping")
    return validate_problem_spec(data, spec_id=spec_path.stem)

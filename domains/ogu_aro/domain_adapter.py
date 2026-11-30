"""Stateless adapter exposing trusted OGU-ARO evidence and deterministic oracles."""

from __future__ import annotations

import hashlib
import json
import math
import re
from fractions import Fraction
from pathlib import Path
from typing import Any

import yaml
from pypdf import PdfReader

from verification.falsifiers import battery_t1_t7
from verification.gates.verify_lean import strip_lean_comments_and_strings
from verification.oracles.exact_lp import solve_exact_lp
from verification.oracles.m0.pilot.checkers import a4_check, finite_bellman

_ORACLES = {
    "exact_lp": solve_exact_lp,
    "finite_bellman": finite_bellman.solve,
    "a4_check": a4_check.check_certificate,
}

_LEAN_DECL_RE = re.compile(
    r"^[ \t]*#print[ \t]+axioms[ \t]+"
    r"([A-Za-z_][A-Za-z0-9_']*(?:\.[A-Za-z_][A-Za-z0-9_']*)+)[ \t]*$",
    re.MULTILINE,
)
_SPEC_ID_RE = re.compile(r"[a-z0-9_]+")
_MANIFEST_ROW_RE = re.compile(r"^(\S+)  (corpus/.+)$")
_SHA256_RE = re.compile(r"[a-f0-9]{64}")
_REQUIRED_SPEC_FIELDS = {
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
_MODEL_FIELDS = {"dynamics", "information", "uncertainty", "cost"}
_QUESTION_FIELDS = {"question", "targets", "sweep", "boundary_witnesses"}
_CERTIFICATE_FIELDS = {"direction", "lower", "upper", "epsilon", "acceptance"}
_LITERATURE_FIELDS = {"anchors", "queries"}
_QUERY_FIELDS = {"arxiv", "semantic_scholar"}
_ANCHOR_FIELDS = {"path", "sha256", "physical_pages"}
_TIERS = {"L0", "L1", "L2A", "L2B", "L3"}
_TAXONOMY = {
    "exact_reformulation",
    "policy_class_exactness",
    "ldr_sparsity",
    "feasibility_and_stability",
}
_DOSSIER_ARTIFACTS = {
    "theory_and_algorithm",
    "necessity_matrix",
    "phase_diagram_csv_pdf",
    "applicability_verdict",
    "english_manuscript_pdf",
    "frontier_spawns",
}
_BATTERY_MODULE = "verification.falsifiers.battery_t1_t7"
_BATTERY_FUNCTIONS = {"run_t2", "run_t3", "run_t4", "run_t5"}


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


def _json_object_no_duplicates(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key: {key}")
        result[key] = value
    return result


def _load_json(path: Path) -> Any:
    try:
        return json.loads(
            path.read_text(encoding="utf-8"), object_pairs_hook=_json_object_no_duplicates
        )
    except (OSError, UnicodeError, json.JSONDecodeError, ValueError, RecursionError) as error:
        raise ValueError(f"malformed_json_document: {path}") from error


def _load_yaml(path: Path, label: str) -> Any:
    try:
        return yaml.load(path.read_text(encoding="utf-8"), Loader=_UniqueKeyLoader)
    except (OSError, UnicodeError, yaml.YAMLError, ValueError, RecursionError) as error:
        raise ValueError(f"malformed_yaml_document: {label}: {error}") from error


def _sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def _canonical_repo_relative(value: Any) -> bool:
    if not isinstance(value, str) or not value or "\\" in value or "\x00" in value:
        return False
    if value.startswith("/") or value.endswith("/"):
        return False
    parts = value.split("/")
    return bool(parts) and all(part not in ("", ".", "..") for part in parts)


def _nonblank(value: Any) -> bool:
    return isinstance(value, str) and bool(value.strip())


def _unique_nonblank_strings(value: Any) -> bool:
    return (
        isinstance(value, list)
        and bool(value)
        and all(_nonblank(item) for item in value)
        and len(set(value)) == len(value)
    )


class OguAroDomainAdapter:
    """Read-only facade over the trusted operator snapshot for the OGU-ARO domain."""

    def __init__(self, repo_root: Path | None = None):
        self.root = (repo_root or Path(__file__).resolve().parents[2]).resolve()

    def _input(self, rel: str) -> Path:
        if not _canonical_repo_relative(rel):
            raise ValueError("unsafe_input_path")
        path = self.root / rel
        try:
            resolved = path.resolve()
        except (OSError, RuntimeError) as error:
            raise ValueError("unsafe_input_path: " + rel) from error
        current = self.root
        for part in rel.split("/"):
            current = current / part
            if current.is_symlink():
                raise ValueError("unsafe_input_path: " + rel)
        if resolved != path:
            raise ValueError("unsafe_input_path: " + rel)
        return path

    def run_oracle(self, name, *args, **kwargs):
        if name not in _ORACLES:
            raise ValueError(f"unknown_oracle: {name}")
        return _ORACLES[name](*args, **kwargs)

    def run_falsifier_battery(self):
        cases = battery_t1_t7.run_battery()
        if [r.case_id for r in cases] != [f"T{i}" for i in range(1, 8)] or not all(
            r.passed for r in cases
        ):
            raise ValueError("invalid_falsifier_battery")
        return [r.to_dict() for r in cases]

    def list_verified_lean_decls(self) -> list[str]:
        inventory = self._input("verification/lean/AroProofs/Inventory.lean")
        stripped = strip_lean_comments_and_strings(inventory.read_text(encoding="utf-8"))
        declarations = _LEAN_DECL_RE.findall(stripped)
        if not declarations:
            raise ValueError("empty_lean_inventory")
        if len(set(declarations)) != len(declarations):
            raise ValueError("duplicate_lean_declaration")
        return declarations

    def list_problem_specs(self) -> list[str]:
        spec_dir = self._input("domains/ogu_aro/problem_specs")
        if not spec_dir.is_dir():
            return []
        specs = []
        for path in spec_dir.iterdir():
            if path.suffix != ".yaml":
                continue
            rel = f"domains/ogu_aro/problem_specs/{path.name}"
            try:
                checked = self._input(rel)
            except ValueError as error:
                raise ValueError("unsafe_problem_spec_path") from error
            if not checked.is_file():
                raise ValueError("unsafe_problem_spec_path")
            specs.append(path.stem)
        return sorted(specs)

    def load_problem_spec(self, spec_id: str) -> dict[str, Any]:
        if not isinstance(spec_id, str) or _SPEC_ID_RE.fullmatch(spec_id) is None:
            raise ValueError(f"invalid_problem_spec_id: {spec_id!r}")
        if spec_id not in self.list_problem_specs():
            raise ValueError(f"unknown_problem_spec: {spec_id}")
        try:
            path = self._input(f"domains/ogu_aro/problem_specs/{spec_id}.yaml")
        except ValueError as error:
            raise ValueError("unsafe_problem_spec_path") from error
        data = _load_yaml(path, spec_id)
        if not isinstance(data, dict):
            raise ValueError(f"invalid_problem_spec: {spec_id}")
        if data.get("spec_id") != spec_id:
            raise ValueError(f"problem_spec_id_mismatch: {spec_id}")
        if data.get("domain") != "ogu_aro":
            raise ValueError(f"problem_spec_domain_mismatch: {spec_id}")
        if set(data) != _REQUIRED_SPEC_FIELDS:
            raise ValueError(f"invalid_problem_spec_fields: {spec_id}")
        self._validate_compute_budget(data["compute_budget"])
        self._validate_spec_content(data, spec_id)
        return data

    @staticmethod
    def _validate_compute_budget(budget: Any) -> None:
        if not isinstance(budget, dict) or set(budget) != {
            "max_colab_cu",
            "max_daily_eur",
            "max_lakatos_iters",
            "max_lean_targets",
        }:
            raise ValueError("invalid_compute_budget")
        colab_cu = budget["max_colab_cu"]
        daily_eur = budget["max_daily_eur"]
        if (
            type(colab_cu) not in (int, float)
            or (type(colab_cu) is float and not math.isfinite(colab_cu))
            or colab_cu < 0
            or type(daily_eur) not in (int, float)
            or (type(daily_eur) is float and not math.isfinite(daily_eur))
            or not 0 <= daily_eur <= 3
            or type(budget["max_lakatos_iters"]) is not int
            or budget["max_lakatos_iters"] <= 0
            or type(budget["max_lean_targets"]) is not int
            or budget["max_lean_targets"] <= 0
        ):
            raise ValueError("invalid_compute_budget")

    def _validate_spec_content(self, data: dict[str, Any], spec_id: str) -> None:
        if not isinstance(data["tier"], str) or data["tier"] not in _TIERS:
            raise ValueError(f"invalid_problem_spec_tier: {spec_id}")
        if not _nonblank(data["title"]):
            raise ValueError(f"invalid_problem_spec_title: {spec_id}")

        model = data["model_family"]
        if (
            not isinstance(model, dict)
            or set(model) != _MODEL_FIELDS
            or not all(_nonblank(model[key]) for key in _MODEL_FIELDS)
        ):
            raise ValueError(f"invalid_model_family: {spec_id}")

        question = data["central_question"]
        if not isinstance(question, dict) or set(question) != _QUESTION_FIELDS:
            raise ValueError(f"invalid_central_question: {spec_id}")
        if not _nonblank(question["question"]):
            raise ValueError(f"invalid_central_question_text: {spec_id}")
        if not _unique_nonblank_strings(question["targets"]):
            raise ValueError(f"invalid_central_question_targets: {spec_id}")
        if not _unique_nonblank_strings(data["result_taxonomy"]) or not set(
            data["result_taxonomy"]
        ) <= _TAXONOMY:
            raise ValueError(f"invalid_result_taxonomy: {spec_id}")
        if not _unique_nonblank_strings(question["boundary_witnesses"]):
            raise ValueError(f"invalid_boundary_witnesses: {spec_id}")
        known_witnesses = {row["id"] for row in self.list_graveyard_witnesses()}
        if not set(question["boundary_witnesses"]) <= known_witnesses:
            raise ValueError(f"unknown_boundary_witness: {spec_id}")
        self._validate_sweep(question["sweep"], spec_id)

        certificate = data["certificate_requirement"]
        if not isinstance(certificate, dict) or set(certificate) != _CERTIFICATE_FIELDS:
            raise ValueError(f"invalid_certificate_requirement: {spec_id}")
        if not isinstance(certificate["direction"], str) or certificate["direction"] not in {
            "maximize_reward",
            "minimize_cost",
        }:
            raise ValueError(f"invalid_certificate_direction: {spec_id}")
        if not all(_nonblank(certificate[key]) for key in ("lower", "upper", "acceptance")):
            raise ValueError(f"invalid_certificate_text: {spec_id}")
        epsilon = certificate["epsilon"]
        if not _nonblank(epsilon):
            raise ValueError(f"invalid_certificate_epsilon: {spec_id}")
        try:
            epsilon_value = Fraction(epsilon)
        except (ValueError, ZeroDivisionError, OverflowError) as error:
            raise ValueError(f"invalid_certificate_epsilon: {spec_id}") from error
        if epsilon_value < 0:
            raise ValueError(f"invalid_certificate_epsilon: {spec_id}")

        literature = data["seed_literature"]
        if not isinstance(literature, dict) or set(literature) != _LITERATURE_FIELDS:
            raise ValueError(f"invalid_seed_literature: {spec_id}")
        queries = literature["queries"]
        if (
            not isinstance(queries, dict)
            or set(queries) != _QUERY_FIELDS
            or not all(_nonblank(queries[key]) for key in _QUERY_FIELDS)
        ):
            raise ValueError(f"invalid_seed_literature_queries: {spec_id}")
        anchors = literature["anchors"]
        if not isinstance(anchors, list) or not anchors:
            raise ValueError(f"invalid_seed_literature_anchors: {spec_id}")
        for index, anchor in enumerate(anchors):
            self._validate_spec_anchor(anchor, spec_id, index)

        termination = data["termination_criteria"]
        if (
            not isinstance(termination, dict)
            or set(termination) != {"artifacts", "referee", "decisive_test"}
        ):
            raise ValueError(f"invalid_termination_criteria: {spec_id}")
        artifacts = termination["artifacts"]
        if not _unique_nonblank_strings(artifacts) or set(artifacts) != _DOSSIER_ARTIFACTS:
            raise ValueError(f"invalid_termination_artifacts: {spec_id}")
        if termination["referee"] != "ACCEPT" or not _nonblank(termination["decisive_test"]):
            raise ValueError(f"invalid_termination_decision: {spec_id}")

    @staticmethod
    def _validate_sweep(sweep: Any, spec_id: str) -> None:
        if not isinstance(sweep, dict) or not sweep:
            raise ValueError(f"invalid_sweep: {spec_id}")
        for axis, rule in sweep.items():
            if not _nonblank(axis):
                raise ValueError(f"invalid_sweep_axis: {spec_id}")
            if isinstance(rule, list):
                values_valid = all(
                    (_nonblank(value) or type(value) is int) for value in rule
                )
                if not rule or not values_valid or len(set(rule)) != len(rule):
                    raise ValueError(f"invalid_sweep_values: {spec_id}:{axis}")
            elif type(rule) is int:
                if rule <= 0:
                    raise ValueError(f"invalid_sweep_scalar: {spec_id}:{axis}")
            elif isinstance(rule, dict):
                if set(rule) != {"first", "last", "step"} or not all(
                    type(rule[key]) is int for key in ("first", "last", "step")
                ):
                    raise ValueError(f"invalid_sweep_range: {spec_id}:{axis}")
                if rule["first"] > rule["last"] or rule["step"] <= 0:
                    raise ValueError(f"invalid_sweep_range: {spec_id}:{axis}")
            else:
                raise ValueError(f"invalid_sweep_rule: {spec_id}:{axis}")

    def _validate_spec_anchor(self, anchor: Any, spec_id: str, index: int) -> None:
        label = f"{spec_id}:anchor{index}"
        if not isinstance(anchor, dict) or set(anchor) != _ANCHOR_FIELDS:
            raise ValueError(f"invalid_corpus_anchor_fields: {label}")
        rel = anchor["path"]
        digest = anchor["sha256"]
        if (
            not _canonical_repo_relative(rel)
            or not rel.startswith("corpus/")
            or not rel.lower().endswith(".pdf")
        ):
            raise ValueError(f"invalid_corpus_anchor_path: {label}")
        if not isinstance(digest, str) or _SHA256_RE.fullmatch(digest) is None:
            raise ValueError(f"invalid_corpus_anchor_digest: {label}")
        pages = anchor["physical_pages"]
        if (
            not isinstance(pages, list)
            or not pages
            or any(type(page) is not int or page <= 0 for page in pages)
            or len(set(pages)) != len(pages)
        ):
            raise ValueError(f"invalid_corpus_anchor_pages: {label}")
        record = self._anchor_record(rel)
        if record is None:
            raise ValueError(f"untrusted_corpus_anchor: {label}")
        path, trusted_digest, omitted_page_count = record
        if trusted_digest != digest:
            raise ValueError(f"corpus_anchor_digest_mismatch: {label}")
        if path.is_file():
            try:
                page_count = len(PdfReader(str(path)).pages)
            except Exception as error:
                raise ValueError(f"malformed_corpus_pdf: {label}") from error
            if omitted_page_count is not None and omitted_page_count != page_count:
                raise ValueError(f"conflicting_corpus_page_receipt: {label}")
        else:
            if omitted_page_count is None:
                raise ValueError(f"missing_corpus_page_receipt: {label}")
            page_count = omitted_page_count
        if type(page_count) is not int or page_count <= 0 or any(
            page > page_count for page in pages
        ):
            raise ValueError(f"corpus_anchor_page_out_of_bounds: {label}")

    def list_graveyard_witnesses(self) -> list[dict[str, Any]]:
        registry_path = self._input("domains/ogu_aro/graveyard_witnesses/registry.json")
        data = _load_json(registry_path)
        if not isinstance(data, dict):
            raise ValueError("invalid_graveyard_registry")
        if type(data.get("schema_version")) is not int or data["schema_version"] != 1:
            raise ValueError("invalid_graveyard_registry_schema_version")
        witnesses = data.get("witnesses")
        if not isinstance(witnesses, list) or not witnesses:
            raise ValueError("empty_graveyard_registry")
        ids: list[str] = []
        for witness in witnesses:
            self._validate_witness(witness)
            ids.append(witness["id"])
        if len(ids) != len(set(ids)):
            raise ValueError("duplicate_graveyard_witness")
        return witnesses

    def _validate_witness(self, witness: Any) -> None:
        if not isinstance(witness, dict) or set(witness) != {
            "id",
            "refuted_hypothesis",
            "minimal_dimensions",
            "checks",
        }:
            raise ValueError("invalid_graveyard_witness")
        if not _nonblank(witness.get("id")):
            raise ValueError("invalid_graveyard_witness_id")
        if not _nonblank(witness.get("refuted_hypothesis")):
            raise ValueError("invalid_refuted_hypothesis")
        dimensions = witness.get("minimal_dimensions")
        if (
            not isinstance(dimensions, dict)
            or not dimensions
            or any(not _nonblank(name) for name in dimensions)
            or any(type(value) is not int or value <= 0 for value in dimensions.values())
        ):
            raise ValueError("invalid_minimal_dimensions")
        checks = witness.get("checks")
        if not isinstance(checks, list) or not checks:
            raise ValueError("invalid_witness_checks")
        for check in checks:
            self._validate_witness_check(witness["id"], check)

    def _validate_witness_check(self, witness_id: str, check: Any) -> None:
        if not isinstance(check, dict):
            raise ValueError("invalid_witness_check")
        if "module" in check or "function" in check:
            expected = "run_" + witness_id.split("-")[0].lower()
            function = check.get("function")
            if (
                set(check) != {"module", "function"}
                or check.get("module") != _BATTERY_MODULE
                or not isinstance(function, str)
                or function not in _BATTERY_FUNCTIONS
                or function != expected
                or not callable(getattr(battery_t1_t7, function, None))
            ):
                raise ValueError("invalid_module_witness_check")
            return
        if "script" in check or "args" in check:
            if set(check) != {"script", "args"} or not _canonical_repo_relative(
                check.get("script")
            ):
                raise ValueError("invalid_script_witness_check")
            script_rel = check["script"]
            parts = script_rel.split("/")
            if (
                len(parts) != 5
                or parts[:2] != ["research", "counterexamples"]
                or parts[3] != "checks"
                or not parts[4].endswith(".py")
                or parts[4] == ".py"
            ):
                raise ValueError("invalid_script_witness_check")
            script = self._input(script_rel)
            if not script.is_file() or script.is_symlink():
                raise ValueError("missing_witness_checker")
            args = check["args"]
            if not isinstance(args, list) or not all(
                _canonical_repo_relative(arg) for arg in args
            ):
                raise ValueError("invalid_script_witness_args")
            for arg in args:
                arg_path = self._input(arg)
                if (
                    not arg.endswith(".json")
                    or arg_path.parent != script.parent
                    or not arg_path.is_file()
                    or arg_path.is_symlink()
                ):
                    raise ValueError("invalid_script_witness_args")
            return
        raise ValueError("invalid_witness_check")

    def _manifest_pins(self) -> dict[str, str]:
        manifest = self._input("corpus/MANIFEST.md")
        pins: dict[str, str] = {}
        for line in manifest.read_text(encoding="utf-8").splitlines():
            match = _MANIFEST_ROW_RE.fullmatch(line)
            if match is None:
                continue
            digest, target = match.groups()
            if not _SHA256_RE.fullmatch(digest):
                raise ValueError("invalid_manifest_digest")
            if not _canonical_repo_relative(target):
                raise ValueError("invalid_manifest_target")
            if target in pins:
                raise ValueError(f"duplicate_manifest_target: {target}")
            pins[target] = digest
        return pins

    def _omitted_pdfs(self) -> dict[str, Any]:
        omitted_path = self._input("corpus/public-omitted-pdfs.json")
        data = _load_json(omitted_path)
        if not isinstance(data, dict):
            raise ValueError("invalid_omitted_pdf_map")
        for rel, metadata in data.items():
            if not _canonical_repo_relative(rel) or not rel.startswith("corpus/"):
                raise ValueError(f"malformed_omitted_pdf_metadata: {rel}")
            if not self._valid_omitted_metadata(metadata):
                raise ValueError(f"malformed_omitted_pdf_metadata: {rel}")
        return data

    @staticmethod
    def _valid_omitted_metadata(metadata: Any) -> bool:
        return (
            isinstance(metadata, dict)
            and set(metadata) == {"page_count", "sha256"}
            and type(metadata["page_count"]) is int
            and metadata["page_count"] > 0
            and isinstance(metadata["sha256"], str)
            and _SHA256_RE.fullmatch(metadata["sha256"]) is not None
        )

    def _anchor_record(self, rel_path: str) -> tuple[Path, str, int | None] | None:
        if not _canonical_repo_relative(rel_path) or not rel_path.startswith("corpus/"):
            return None

        manifest_pins = self._manifest_pins()
        omitted = self._omitted_pdfs()
        manifest_pin = manifest_pins.get(rel_path)
        omitted_row = omitted.get(rel_path)
        omitted_pin = omitted_row["sha256"] if omitted_row is not None else None

        is_pdf = rel_path.lower().endswith(".pdf")
        in_intake_or_extra = rel_path.startswith(("corpus/extra/", "corpus/intake/"))
        if omitted_row is not None and not is_pdf:
            return None
        if manifest_pin is None and not (in_intake_or_extra and omitted_row is not None):
            return None
        if (
            omitted_pin is not None
            and manifest_pin is not None
            and omitted_pin != manifest_pin
        ):
            return None
        trusted_digest = manifest_pin or omitted_pin
        if trusted_digest is None:
            return None

        try:
            path = self._input(rel_path)
        except ValueError:
            return None
        try:
            if path.is_file():
                if _sha256_file(path) != trusted_digest:
                    return None
            elif path.exists() or path.is_symlink() or omitted_row is None:
                return None
        except (OSError, RuntimeError):
            return None
        return (
            path,
            trusted_digest,
            omitted_row.get("page_count") if omitted_row is not None else None,
        )

    def check_corpus_anchor(self, rel_path: str) -> bool:
        return self._anchor_record(rel_path) is not None

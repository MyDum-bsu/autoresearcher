"""Declarative and verifiable model & reasoning routing matrix (R12 #1275 / D-76).

Enforces strict routing and separation-of-duties invariants:
  - Engineering / scripts / tests / builds use `pi/sol (medium)` with
    `swe-2-1-medium` or `swe-2-1-high` fallbacks. This legacy profile permits
    `opencode-go/deepseek-v4.1-flash` or a versioned GLM model on `zcode`
    only as an explicitly selected engineering primary.
  - Heavy mathematics (Atlas, conjectures, decomposition, proof, formalist critique &
    grounded literature verification): strictly `google/gemini-4-neon (high/xhigh)` or
    `openai/gpt-6.3-astra (high)`. Deprecated `gemini-4-carbon` is rejected fail-closed.
  - Hard math review & Semantic Alignment Audit: independent cross-family reviewer
    (`author_family != reviewer_family`, verified against canonical family inference so
    `family` cannot be spoofed) routed strictly to `google/gemini-4-neon (high/xhigh)` or
    `openai/gpt-6.3-astra (high)`, plus the Lean 4 formal kernel.
  - Live 3-family referee panels (`siam_referee`): `anthropic/claude-opus-5.5 (high)` is
    reserved strictly as the 3rd independent seat (`third_family_referee=True`) alongside
    `google/gemini-4-neon` and `openai/gpt-6.3-astra`; standalone Opus routing is forbidden.
  - Formal kernel verdicts (Lean 4 `0 sorry`, `0 custom axioms`, intact frozen `AroCore/`)
    cannot be bypassed or substituted by LLM approval.
"""

from __future__ import annotations

import dataclasses
import re
from typing import Any

from research.discovery import (
    ALLOWED_LEAN_AXIOMS,
    ALLOWED_REASONING_LEVELS,
    ALLOWED_ROLES,
    PIPELINE_STAGES,
)

_DEEPSEEK_MODEL_RE = re.compile(r"^deepseek-[a-z0-9._-]+$", re.IGNORECASE)
_GLM_MODEL_RE = re.compile(r"glm-[0-9]+(?:\.[0-9]+)*")
_EXPLICIT_ENGINEERING_PROVIDERS = frozenset({"opencode-go", "zcode"})
_BANNED_CARBON_RE = re.compile(r"gemini-4-carbon", re.IGNORECASE)
_HEAVY_MATH_ROLES = frozenset(
    {
        "creative_math",
        "formalist_review",
        "literature_grounding",
        "hard_math_review",
        "semantic_alignment_audit",
    }
)
_THREE_FAMILY_PANEL_ROLES = frozenset({"siam_referee"})


class RoutingPolicyError(RuntimeError):
    """Raised when a model specification, route, or reviewer assignment violates policy."""


class FormalGateViolationError(RuntimeError):
    """Raised when formal Lean 4 / frozen-core / alignment promotion gates are violated."""


def infer_model_family(provider: str, model: str) -> str:
    """Deterministically infer canonical model family to prevent family-spoofing bypasses."""
    prov = provider.strip().lower()
    mod = model.strip().lower()
    combined = f"{prov}/{mod}"

    if _BANNED_CARBON_RE.search(combined):
        raise RoutingPolicyError(
            f"Policy violation (D-76): deprecated/banned model 'gemini-4-carbon' is rejected fail-closed ({combined!r})"
        )

    if prov == "zcode":
        if not _GLM_MODEL_RE.fullmatch(mod):
            raise RoutingPolicyError(f"zcode requires a versioned GLM model, got {combined!r}")
        return "glm"
    if "zcode" in combined or mod.startswith("glm-"):
        raise RoutingPolicyError(f"Invalid zcode provider/model pair {combined!r}")

    # Pi is a transport. Only its OpenAI aliases are recognized in this profile.
    if re.fullmatch(r"pi/(?:openai/)?(?:sol|gpt-[a-z0-9._-]+)", combined):
        return "openai"
    if prov == "pi" or "/" in prov or "/" in mod or mod == "sol":
        raise RoutingPolicyError(f"Unsupported provider/model alias {combined!r}")
    if "deepseek" in mod:
        return "deepseek"
    if "gemini" in mod or prov == "google":
        return "gemini"
    if "opus" in mod or "claude" in mod or "sonnet" in mod or prov == "anthropic":
        return "anthropic"
    if mod.startswith("swe-") or prov == "swe":
        return "swe"
    if prov == "openai" or mod.startswith(("gpt-", "o1", "o3", "o4", "codex")):
        return "openai"
    raise RoutingPolicyError(f"Unable to infer canonical model family for {combined!r}")


@dataclasses.dataclass(frozen=True)
class ModelSpec:
    provider: str
    model: str
    reasoning_level: str
    family: str
    surgical_only: bool = False

    @property
    def canonical_id(self) -> str:
        return f"{self.provider.strip().lower()}/{self.model.strip().lower()}"

    def to_dict(self) -> dict[str, Any]:
        return dataclasses.asdict(self)

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> ModelSpec:
        if not isinstance(data, dict):
            raise RoutingPolicyError("ModelSpec payload must be a JSON object")
        required = ("provider", "model", "reasoning_level", "family")
        for key in required:
            if not isinstance(data.get(key), str) or not str(data[key]).strip():
                raise RoutingPolicyError(f"ModelSpec missing non-empty string field {key!r}")
        spec = cls(
            provider=str(data["provider"]).strip(),
            model=str(data["model"]).strip(),
            reasoning_level=str(data["reasoning_level"]).strip().lower(),
            family=str(data["family"]).strip().lower(),
            surgical_only=bool(data.get("surgical_only", False)),
        )
        validate_model_spec(spec)
        return spec


@dataclasses.dataclass(frozen=True)
class StageRoute:
    stage: str
    role: str
    primary: ModelSpec
    fallbacks: tuple[ModelSpec, ...] = ()
    requires_lean_kernel: bool = False
    requires_cross_family_review: bool = False

    def to_dict(self) -> dict[str, Any]:
        return {
            "stage": self.stage,
            "role": self.role,
            "primary": self.primary.to_dict(),
            "fallbacks": [fb.to_dict() for fb in self.fallbacks],
            "requires_lean_kernel": self.requires_lean_kernel,
            "requires_cross_family_review": self.requires_cross_family_review,
        }


# Canonical approved model specifications
MODEL_PI_SOL = ModelSpec(
    provider="pi",
    model="sol",
    reasoning_level="medium",
    family="openai",
)
MODEL_OPENCODE_DEEPSEEK_V4_1_FLASH = ModelSpec(
    provider="opencode-go",
    model="deepseek-v4.1-flash",
    reasoning_level="medium",
    family="deepseek",
)
MODEL_SWE_2_1_MEDIUM = ModelSpec(
    provider="swe",
    model="swe-2-1-medium",
    reasoning_level="medium",
    family="swe",
)
MODEL_SWE_2_1_HIGH = ModelSpec(
    provider="swe",
    model="swe-2-1-high",
    reasoning_level="high",
    family="swe",
)
MODEL_GEMINI_4_NEON = ModelSpec(
    provider="google",
    model="gemini-4-neon",
    reasoning_level="high",
    family="gemini",
)
MODEL_GEMINI_4_NEON_XHIGH = ModelSpec(
    provider="google",
    model="gemini-4-neon",
    reasoning_level="xhigh",
    family="gemini",
)
MODEL_GPT_6_3_ASTRA = ModelSpec(
    provider="openai",
    model="gpt-6.3-astra",
    reasoning_level="high",
    family="openai",
)
MODEL_GEMINI_4_HYDROGEN = ModelSpec(
    provider="google",
    model="gemini-4-hydrogen",
    reasoning_level="medium",
    family="gemini",
)
MODEL_CLAUDE_OPUS_5_5 = ModelSpec(
    provider="anthropic",
    model="claude-opus-5.5",
    reasoning_level="high",
    family="anthropic",
    surgical_only=True,
)
MODEL_OPUS_5_5_SURGICAL = MODEL_CLAUDE_OPUS_5_5


STAGE_ROUTING_MATRIX: dict[str, StageRoute] = {
    "SELECT_OPEN_NODE": StageRoute(
        stage="SELECT_OPEN_NODE",
        role="creative_math",
        primary=MODEL_GEMINI_4_NEON,
        fallbacks=(MODEL_GPT_6_3_ASTRA,),
    ),
    "NOVELTY_CHECK": StageRoute(
        stage="NOVELTY_CHECK",
        role="creative_math",
        primary=MODEL_GEMINI_4_NEON,
        fallbacks=(MODEL_GPT_6_3_ASTRA,),
    ),
    "CONJECTURE_PROPOSAL": StageRoute(
        stage="CONJECTURE_PROPOSAL",
        role="creative_math",
        primary=MODEL_GEMINI_4_NEON,
        fallbacks=(MODEL_GPT_6_3_ASTRA,),
    ),
    "FALSIFY_FIRST": StageRoute(
        stage="FALSIFY_FIRST",
        role="engineering",
        primary=MODEL_PI_SOL,
        fallbacks=(MODEL_SWE_2_1_MEDIUM, MODEL_SWE_2_1_HIGH),
    ),
    "SUBGOAL_DECOMPOSITION": StageRoute(
        stage="SUBGOAL_DECOMPOSITION",
        role="creative_math",
        primary=MODEL_GEMINI_4_NEON,
        fallbacks=(MODEL_GPT_6_3_ASTRA,),
    ),
    "LEAN4_BLUEPRINT_VERIFY": StageRoute(
        stage="LEAN4_BLUEPRINT_VERIFY",
        role="engineering",
        primary=MODEL_PI_SOL,
        fallbacks=(MODEL_SWE_2_1_HIGH,),
        requires_lean_kernel=True,
    ),
    "SEMANTIC_ALIGNMENT_AUDIT": StageRoute(
        stage="SEMANTIC_ALIGNMENT_AUDIT",
        role="semantic_alignment_audit",
        primary=MODEL_GPT_6_3_ASTRA,
        fallbacks=(MODEL_GEMINI_4_NEON,),
        requires_lean_kernel=True,
        requires_cross_family_review=True,
    ),
    "PACK_FOR_LEARNHARNESS": StageRoute(
        stage="PACK_FOR_LEARNHARNESS",
        role="engineering",
        primary=MODEL_PI_SOL,
        fallbacks=(MODEL_SWE_2_1_HIGH,),
    ),
}
# A caller may supply or modify routes, but cannot reclassify a science stage.
_STAGE_ROLES = {stage: route.role for stage, route in STAGE_ROUTING_MATRIX.items()}


def _is_heavy_neon_or_astra(canonical_id: str, reasoning: str) -> bool:
    return (
        (canonical_id == "google/gemini-4-neon" and reasoning in {"high", "xhigh"})
        or (canonical_id == "openai/gpt-6.3-astra" and reasoning == "high")
    )


def validate_model_spec(
    spec: ModelSpec,
    *,
    role: str | None = None,
    surgical_trigger: bool = False,
    opus_quota_remaining: int = 0,
    third_family_referee: bool = False,
) -> None:
    """Validate a single ModelSpec against hard R12/D-76 routing policies (zero `assert`)."""
    if not isinstance(spec, ModelSpec):
        raise RoutingPolicyError(f"Expected ModelSpec, got {type(spec).__name__}")

    prov = spec.provider.strip().lower()
    mod = spec.model.strip().lower()
    fam = spec.family.strip().lower()
    reasoning = spec.reasoning_level.strip().lower()

    if not prov or not mod or not fam:
        raise RoutingPolicyError(f"ModelSpec fields must be non-empty: {spec!r}")

    if (
        _BANNED_CARBON_RE.search(prov)
        or _BANNED_CARBON_RE.search(mod)
        or _BANNED_CARBON_RE.search(fam)
    ):
        raise RoutingPolicyError(
            f"Policy violation (D-76): deprecated/banned model 'gemini-4-carbon' is rejected fail-closed ({spec.canonical_id})"
        )

    if prov == "opencode-go" and not _DEEPSEEK_MODEL_RE.match(mod):
        raise RoutingPolicyError(
            f"Policy violation: provider 'opencode-go' is strictly DeepSeek-only; "
            f"rejected {spec.canonical_id!r}"
        )

    if reasoning not in ALLOWED_REASONING_LEVELS:
        raise RoutingPolicyError(
            f"Invalid reasoning_level {spec.reasoning_level!r}; "
            f"allowed: {sorted(ALLOWED_REASONING_LEVELS)}"
        )

    inferred = infer_model_family(prov, mod)
    if fam != inferred:
        raise RoutingPolicyError(
            f"Model family mismatch for {spec.canonical_id!r}: "
            f"declared {fam!r}, canonical {inferred!r}"
        )
    if prov == "zcode" and role != "engineering":
        raise RoutingPolicyError("zcode requires explicit selection for engineering")

    is_opus = "opus" in mod or fam == "anthropic"
    if is_opus and not spec.surgical_only:
        raise RoutingPolicyError(
            f"Model {spec.canonical_id!r} must be flagged surgical_only=True"
        )

    if role is not None:
        if role not in ALLOWED_ROLES:
            raise RoutingPolicyError(f"Unknown routing role {role!r}")
        if role in _HEAVY_MATH_ROLES:
            if not _is_heavy_neon_or_astra(spec.canonical_id, reasoning):
                raise RoutingPolicyError(
                    f"Role {role!r} strictly requires google/gemini-4-neon (high/xhigh) or "
                    f"openai/gpt-6.3-astra (high) under D-76; got {spec!r}"
                )
        if role in {"fast_extraction", "screening"} and spec.canonical_id != "google/gemini-4-hydrogen":
            raise RoutingPolicyError(
                f"Role {role!r} requires google/gemini-4-hydrogen; got {spec!r}"
            )
        if role == "engineering":
            allowed_eng = (
                (spec.canonical_id == "pi/sol" and reasoning in {"medium", "high"})
                or (prov == "opencode-go" and mod == "deepseek-v4.1-flash")
                or (prov == "zcode" and inferred == "glm")
                or (spec.canonical_id == "swe/swe-2-1-medium" and reasoning in {"medium", "high"})
                or (spec.canonical_id == "swe/swe-2-1-high" and reasoning == "high")
            )
            if not allowed_eng:
                raise RoutingPolicyError(
                    f"Model {spec.canonical_id!r} (reasoning={reasoning!r}) "
                    "is not permitted for role 'engineering'"
                )
        if role in _THREE_FAMILY_PANEL_ROLES:
            allowed_review = _is_heavy_neon_or_astra(spec.canonical_id, reasoning) or (
                spec.canonical_id == "anthropic/claude-opus-5.5" and reasoning == "high"
            )
            if not allowed_review:
                raise RoutingPolicyError(
                    f"Model {spec.canonical_id!r} (reasoning={reasoning!r}) "
                    f"is not permitted for role {role!r}"
                )
        if is_opus:
            if role not in _THREE_FAMILY_PANEL_ROLES:
                raise RoutingPolicyError(
                    f"Anthropic {spec.canonical_id!r} is reserved strictly as the 3rd independent "
                    f"seat in a live 3-family referee panel, not standalone role {role!r}"
                )
            if not third_family_referee:
                raise RoutingPolicyError(
                    f"Anthropic {spec.canonical_id!r} requires third_family_referee=True inside "
                    f"a live 3-family referee panel (standalone surgical routing is forbidden under D-76)"
                )


def validate_review_separation(
    author: ModelSpec,
    reviewer: ModelSpec,
    *,
    surgical_trigger: bool = False,
    opus_quota_remaining: int = 0,
) -> None:
    """Enforce strict cross-family review invariant: author_family != reviewer_family."""
    validate_model_spec(author)
    validate_model_spec(
        reviewer,
        role="semantic_alignment_audit",
        surgical_trigger=surgical_trigger,
        opus_quota_remaining=opus_quota_remaining,
    )
    author_fam = infer_model_family(author.provider, author.model)
    reviewer_fam = infer_model_family(reviewer.provider, reviewer.model)
    if author_fam == reviewer_fam:
        raise RoutingPolicyError(
            f"Self-acceptance forbidden: author ({author.canonical_id}, family={author_fam!r}) "
            f"and reviewer ({reviewer.canonical_id}, family={reviewer_fam!r}) share the same family"
        )


def validate_three_family_referee_panel(specs: tuple[ModelSpec, ...] | list[ModelSpec]) -> None:
    """Validate that a live 3-family referee panel uses Neon, Astra, and Opus in distinct seats."""
    if not isinstance(specs, (list, tuple)) or len(specs) != 3:
        raise RoutingPolicyError("A live 3-family referee panel requires exactly 3 model specs")
    seen_families: set[str] = set()
    seen_ids: set[str] = set()
    for spec in specs:
        is_third_seat = isinstance(spec, ModelSpec) and spec.family.strip().lower() == "anthropic"
        validate_model_spec(
            spec,
            role="siam_referee",
            third_family_referee=is_third_seat,
        )
        fam = infer_model_family(spec.provider, spec.model)
        if fam in seen_families:
            raise RoutingPolicyError(f"Duplicate family {fam!r} in 3-family referee panel")
        seen_families.add(fam)
        seen_ids.add(spec.canonical_id)
    required = {"google/gemini-4-neon", "openai/gpt-6.3-astra", "anthropic/claude-opus-5.5"}
    if seen_ids != required:
        raise RoutingPolicyError(
            f"3-family referee panel must contain {sorted(required)}, got {sorted(seen_ids)}"
        )


def select_reviewer_route(
    author: ModelSpec,
    *,
    surgical_trigger: bool = False,
    opus_quota_remaining: int = 0,
    prefer_surgical_opus: bool = False,
) -> ModelSpec:
    """Select a policy-compliant independent cross-family reviewer for `author` under D-76."""
    validate_model_spec(author)
    author_fam = infer_model_family(author.provider, author.model)

    if prefer_surgical_opus or surgical_trigger:
        raise RoutingPolicyError(
            "Standalone surgical Anthropic claude-opus-5.5 routing is forbidden under D-76; "
            "claude-opus-5.5 is reserved strictly as the 3rd independent seat in a live 3-family referee panel"
        )

    if author_fam != "gemini":
        validate_review_separation(author, MODEL_GEMINI_4_NEON)
        return MODEL_GEMINI_4_NEON

    validate_review_separation(author, MODEL_GPT_6_3_ASTRA)
    return MODEL_GPT_6_3_ASTRA


def validate_formal_kernel_verdict(verdict: dict[str, Any] | None) -> None:
    """Enforce that Lean 4 kernel checks passed with zero sorry/custom axioms & intact core.

    LLM approval alone can NEVER satisfy or bypass this check.
    """
    if not isinstance(verdict, dict):
        raise FormalGateViolationError(
            "Missing Lean 4 kernel verdict; LLM approval cannot substitute for formal verification"
        )
    if verdict.get("lean_verified") is not True:
        raise FormalGateViolationError(
            "Lean 4 kernel verification did not pass: "
            f"lean_verified={verdict.get('lean_verified')!r}"
        )
    sorry_count = verdict.get("sorry_count")
    if not isinstance(sorry_count, int) or isinstance(sorry_count, bool) or sorry_count != 0:
        raise FormalGateViolationError(
            f"Formal gate violation: sorry_count must be 0, got {sorry_count!r}"
        )
    if verdict.get("frozen_core_intact") is not True:
        raise FormalGateViolationError(
            "Formal gate violation: frozen AroCore/BridgeFormalV2 integrity check failed"
        )
    custom_axioms = verdict.get("custom_axioms")
    if not isinstance(custom_axioms, list) or len(custom_axioms) > 0:
        raise FormalGateViolationError(
            f"Formal gate violation: custom axioms forbidden, got {custom_axioms!r}"
        )
    used_axioms = verdict.get("used_axioms", [])
    if not isinstance(used_axioms, list):
        raise FormalGateViolationError("Formal gate violation: 'used_axioms' must be a list")
    disallowed = sorted({str(ax) for ax in used_axioms} - ALLOWED_LEAN_AXIOMS)
    if disallowed:
        raise FormalGateViolationError(
            f"Formal gate violation: disallowed Lean axioms detected: {disallowed}"
        )
    verified_decls = verdict.get("verified_decls")
    if (
        not isinstance(verified_decls, list)
        or not verified_decls
        or not all(isinstance(d, str) and d.strip() for d in verified_decls)
    ):
        raise FormalGateViolationError(
            "Formal gate violation: 'verified_decls' must be a non-empty list of declarations"
        )


def validate_routing_matrix(matrix: dict[str, StageRoute] = STAGE_ROUTING_MATRIX) -> dict[str, Any]:
    """Audit the entire stage routing matrix for completeness and policy compliance."""
    missing = [s for s in PIPELINE_STAGES if s not in matrix]
    extra = [s for s in matrix if s not in PIPELINE_STAGES]
    if missing or extra:
        raise RoutingPolicyError(
            f"Routing matrix stage mismatch: missing={missing}, extra={extra}"
        )

    for stage in PIPELINE_STAGES:
        route = matrix[stage]
        if route.stage != stage:
            raise RoutingPolicyError(f"Route key {stage!r} != route.stage {route.stage!r}")
        if route.role != _STAGE_ROLES[stage]:
            raise RoutingPolicyError(f"Stage {stage!r} has invalid role {route.role!r}")
        validate_model_spec(route.primary, role=route.role)
        for fb in route.fallbacks:
            validate_model_spec(fb, role=route.role)
            if fb.provider.strip().lower() in _EXPLICIT_ENGINEERING_PROVIDERS:
                raise RoutingPolicyError(
                    f"{fb.provider} requires explicit selection as engineering primary"
                )

    # Verify Lean 4 kernel mandatory stages
    if not matrix["LEAN4_BLUEPRINT_VERIFY"].requires_lean_kernel:
        raise RoutingPolicyError("LEAN4_BLUEPRINT_VERIFY must require Lean 4 kernel")
    if not matrix["SEMANTIC_ALIGNMENT_AUDIT"].requires_lean_kernel:
        raise RoutingPolicyError("SEMANTIC_ALIGNMENT_AUDIT must require Lean 4 kernel")
    if not matrix["SEMANTIC_ALIGNMENT_AUDIT"].requires_cross_family_review:
        raise RoutingPolicyError("SEMANTIC_ALIGNMENT_AUDIT must require cross-family review")

    # Verify default author vs default reviewer are strictly cross-family
    validate_review_separation(
        matrix["CONJECTURE_PROPOSAL"].primary,
        matrix["SEMANTIC_ALIGNMENT_AUDIT"].primary,
    )
    return {
        "stages": len(matrix),
        "creative_math_primary": matrix["CONJECTURE_PROPOSAL"].primary.canonical_id,
        "engineering_primary": matrix["FALSIFY_FIRST"].primary.canonical_id,
        "alignment_primary": matrix["SEMANTIC_ALIGNMENT_AUDIT"].primary.canonical_id,
    }

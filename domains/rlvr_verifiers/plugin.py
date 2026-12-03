"""External OPR-01 verifier specification; no solver or model is launched here."""

from engine.domain_spec import ContractOnlyPlugin


class RlvrVerifiersPlugin(ContractOnlyPlugin):
    name = "rlvr_verifiers"
    problem_families = ("binary_milp_optimality", "z3_intensional_equivalence")
    contract = (
        "OPR-01: docs/OPR01_DESIGN_AND_VERIFICATION.md. In verifiers/milp_primal_dual.py "
        "check exact binary feasibility and rule out strict objective improvement; "
        "a feasible assignment alone is not an optimality certificate. In "
        "verifiers/z3_intensional.py check UNSAT of domain-restricted disagreement "
        "and non-vacuity separately. Replay SAT inputs; unknown is inconclusive. "
        "Neither test-suite agreement nor reward is a proof of equivalence."
    )

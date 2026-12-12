"""Keep the scratch G3 build in sync with the local imports of the Lake roots."""

import re

from verification.gates import verify_claim as gate
from verification.gates.verify_lean import strip_lean_comments_and_strings


def _source(module):
    return module.replace(".", "/") + ".lean"


def _project_imports(rel):
    source = (gate.LEAN_ROOT / rel).read_text(encoding="utf-8")
    cleaned = strip_lean_comments_and_strings(source)
    headers = re.findall(r"(?m)^[ \t]*(?:(?:public|meta)[ \t]+)*import[ \t]+(.+)$", cleaned)
    return {
        _source(module)
        for header in headers
        for module in header.split()
        if module.partition(".")[0] not in {"Mathlib", "Init", "Std", "Lean"}
    }


def test_fresh_claim_compile_order_matches_local_imports():
    plan = gate.UNIFIED_COMPILE_ORDER + gate.POSITIVE_CONTROLS
    assert len(plan) == len(set(plan))
    assert gate.UNIFIED_COMPILE_ORDER[-1] == "AroProofs/Inventory.lean"
    built = set()
    imports = {}
    for rel in (*plan, *gate.NEGATIVE_CONTROLS):
        imports[rel] = _project_imports(rel)
        assert imports[rel] <= built, (rel, "missing or late dependencies", imports[rel] - built)
        # The live inventory reader and negative controls emit no scratch .olean.
        if rel != "AroProofs/Inventory.lean" and rel not in gate.NEGATIVE_CONTROLS:
            built.add(rel)

    required = {_source(root) for root in gate.LAKE_BUILD_TARGETS}
    for rel in reversed(plan):
        if rel in required:
            required.update(imports[rel])
    assert set(plan) == required
    proofs = (gate.LEAN_ROOT / "AroProofs").glob("*.lean")
    assert {path.relative_to(gate.LEAN_ROOT).as_posix() for path in proofs} <= required

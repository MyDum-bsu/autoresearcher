"""P5 inventory contract and exact independent block-zonotope oracle."""

from collections import Counter
from fractions import Fraction as Q
from itertools import product
from pathlib import Path
import re

import pytest


PROOFS = Path(__file__).resolve().parents[3] / "verification/lean/AroProofs"
MODULE = "P5ZonotopeExactness"


def test_p5_audited_theorems():
    source = PROOFS / (MODULE + ".lean")
    assert source.is_file(), "Missing general-dimensional P5 proof module"
    text = source.read_text(encoding="utf-8")
    assert not re.search(r"\b(sorry|admit|sorryAx|axiom)\b", text)
    names = Counter(re.findall(r"^(?:private )?(?:theorem|lemma)\s+(\w+)", text, re.M))
    assert {"adr_exact_of_generator_alignment", "adr_additive_gap", "adr_relative_gap",
            "corner_markov_selection"} <= names.keys()
    entries = re.findall(r"^#print axioms AroProofs\.P5ZonotopeExactness\.(\w+)$",
                         (PROOFS / "Inventory.lean").read_text(), re.M)
    assert names == Counter(entries)
    assert set(names.values()) == {1}


@pytest.mark.parametrize("d", [2, 10, 20, 50])
@pytest.mark.parametrize("scale,rho", [(Q(1, 3), Q(5, 2)), (Q(3), Q(1, 5))])
def test_recourse_gap(d, scale, rho):
    # Min sum(y) subject to scale*y_i >= +/- x_i. Each independent
    # 2x2 generator block is a scaled diamond; only four corners per block.
    # Reflection averaging makes every feasible ADR's constant term feasible
    # with no larger worst cost. ARO instead uses y_i = abs(x_i)/scale.
    adaptive = affine = Q(0)
    row_defects = []
    for j in range(d // 2):
        a, b = Q(j + 2, j + 1), Q(j + 1, j + 3)
        corners = [(a * (u + v), b * (u - v))
                   for u, v in product((-rho, rho), repeat=2)]
        adaptive += max(abs(x) + abs(y) for x, y in corners) / scale
        affine += sum(max(abs(x[i]) for x in corners) for i in range(2)) / scale
        # Reference x=0, Y=0: each signed residual row sees two columns.
        row_defects.extend((rho * (a + a), rho * (b + b)))
    geometry = max(row_defects)
    conditioning = Q(d) / scale  # cost of v_i = 1/scale, Bv = -1
    assert 0 < affine - adaptive <= geometry * conditioning
    assert 1 < affine / adaptive <= 1 + geometry * conditioning / adaptive

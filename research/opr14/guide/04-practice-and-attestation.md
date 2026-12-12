# Five checks for a reader

1. **Observation.** If two attacks differ only on zero widths, can a
   valid price-based rule return different completions?
2. **Reduction.** In the anchor gadget use three denominators two,
   flags $(2,1,1)$ and $W=\Gamma=1$. Which single purchase attains
   the threshold?
3. **Relaxation.** Derive the three-item gap in the previous note using
   an explicit scenario and a fractional certificate.
4. **Approximation.** For items $(16,0,7),(5,0,7),(12,0,13)$, quota
   three, budget $7/3$ and $\epsilon=1$, compare waiting with buying
   items 1 and 2 early, using indices starting at zero.
5. **Verification.** Which claims would still need a paper argument even
   after replay of every Lean declaration?

## Solutions

1. Equal prices require identical replies. Sort by price and break ties by
   the observed item index. Lean checks `OPR14.Buckets.observation_policy`.
2. Either optional purchase works. The first price is 17, the attack
   scale is 12 and the threshold is 44. A unit mass on the anchor and
   half on each remaining ordinary item cost $17+12+7+8=44$.
   Buying the forced item gives 45.
3. If any item is late, attacking the one with greatest remaining width
   brings the total to at least nine. Buying all early costs nine.
   At uniform deviation $1/3$ the three cheaper prices sum to
   $4/3+2+3=19/3$. The same relaxed cost is attained with price four,
   late masses $(1,2/3,4/9)$ and complementary early masses.
4. Waiting costs $13+7+7/3=67/3$. Buying items 1 and 2 early costs
   $5+12+7=24$. The second policy uses $5/3$ of the allowed $67/3$
   excess. This is `random-0330` in [the bounds table](../receipts/bounds.csv).
5. See [§8.3](../OPR14_TECHNICAL_REPORT.md) for the boundary. Examples
   include polynomial bit cost, the deque implementation, the exceptional
   item algorithm and correspondence to executable Python.

Run this from the repository root with Python 3.12.

```python
from fractions import Fraction as Q
from research.opr14.algorithms import exact, fptas
from research.opr14.game import Group, Instance, complete
from research.opr14.oracle import attack
from research.opr14.reductions import anchors
from research.opr14.relaxation import fast_fptas, relax

x = Instance((Group(((2, 0, 1),) * 2, 1),), 1)
assert exact(x).upper == Q(1, 2)
assert complete(x, ((),), ((1, 0),)) == (((1,),), 0)

x, b = anchors(((2, 2), (2, 1), (2, 1)), 1, Q(1))
assert b == attack(x, ((1,),)).value == 44
assert attack(x, ((0,),)).value == 45

x = Instance((Group(((4, 0, 4), (2, 0, 6), (3, 0, 9)), 3),), 1)
assert exact(x).upper == 9 and relax(x).value == Q(19, 3)

x = Instance((Group(((16, 0, 7), (5, 0, 7), (12, 0, 13)), 3),), Q(7, 3))
assert exact(x).upper == Q(67, 3)
for plan in (fptas(x, 1), fast_fptas(x, 1)):
    assert plan.early == ((1, 2),)
    assert attack(x, plan.early).value == 24 <= plan.upper <= Q(134, 3)
```

## Reproduce the two boundary examples

The six-item instance of Appendix A.1 misses the next grid by one
bucket. In Appendix A.2, reversing the pair changes the accelerator's
certificate. These two checks use exact arithmetic.

```python
from fractions import Fraction as Q
from research.opr14.sharpness import basic, paired

row = basic(6, Q(1), 2)
assert (row["L"], row["J"], row["cap_residual"]) == ("40", "52", -1)
assert paired(2, Q(1, 3))["J/V"] == "4/3"
assert paired(2, Q(1, 3), reverse=True)["J/V"] == "1"
```

## Review status

This is a local reading pack. A reader can reconstruct the decision
order, replay the two bounds, inspect the singleton control and seven
rejected mutations, and compare the paper statements to the Lean
inventory. The independent review covered `881203e`. The revised
candidate still requires independent review and owner attestation.

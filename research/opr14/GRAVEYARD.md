# OPR-14 · Attempts at refutation

The parents H, P and A in [the frozen specification](PROBLEM_SPEC.md) survived
the declared finite tests. No parent was silently replaced. The claims below
are deliberately stronger shortcuts or changes to the game. Reported
counterexamples to those shortcuts do not refute H, P or A.

## Exact rejected variants

Use item triples $(C,c,D)$ and zero-based indices. The first three controls
use the same smallest possible comparison with two interchangeable choices.
With one item there is no choice of completion and the endpoints suffice
at budget one.

| ID | Claim rejected | Witness, lower and upper checks |
|---|---|---|
| O14-C1 | Binary attacks suffice for integral budget. | Two copies of $(2,0,1)$, one group, $p=\Gamma=1$. A binary attack always leaves one free. Equal splitting gives $1/2$ and the smaller price cannot exceed the average $1/2$. Buying early costs 2. |
| O14-C2 | Committing to a binary completion has the adaptive value. | Same data. Every committed late item suffers price 1, attained by spending all on it. Adaptive value $1/2$. This also rejects executing the fractional vector as a fixed binary choice. |
| O14-C3 | P may scan just zero and the widths. | Same data. At $\theta=0,1$ the best certificate costs 1. The prefix crossing at $\theta=1/2$ attains $1/2$. |
| O14-C4 | Resetting the budget per group is harmless. | Split the two copies into singleton groups, both quotas 1. Under one shared budget, buying both late costs exactly 1 in the worst case. Two separate attacks cost 2. This needs two groups. |
| O14-C5 | H2 may label an item forced without charging its premium. | Ordinary denominators $(2,2,2)$, $W=g=1$. Item 0 must remain. Set all flags to 1, including in $B$. Buying 0 attains $45=B$ with the wrong residual set. The actual construction uses $(2,1,1)$ and $B=44$, rejecting that purchase. |
| O14-C6 | Integer input forces integer objective or an inverse-polynomial separation from an integer. | C1 already defeats integrality. The CRT family in the report has optimum $B+6/Q$. At 105 items the exact gap $2/50708377254535$ rounds away in binary64. |

Replay via the functions `controls`, `near_threshold` and `test_knot_ablation_and_information`.
The stress driver evaluates all legal early sets for the small H2 grid,
including cases where the ordinary residual quota would be negative. It also
tests a uniform anchor attack even when some anchors are already bought.

## Numerical discrepancies, retained separately

The default HiGHS MIP relative objective gap was set to zero. This does not
force exact feasibility. Two discrepancies at absolute threshold $10^{-7}$
were resolved by rational completion LPs for **every** early set and a
diagnostic second solve with presolve disabled.

| Label | Default objective | Exact value | Observed defect |
|---|---:|---:|---|
| random-0132 | 6.021824396825397 | $3035/504$ | A deviation-price row fell short by about $10^{-6}$. |
| random-0431 | 28.999999809523807 | $29$ | An early binary variable had value about $4.76\cdot10^{-8}$. |

See [the receipt](receipts/falsification.json) for both raw and replay values.
One run of a floating solver cannot certify the threshold in H. The exact
comparison uses a feasible adverse scenario per early set for the global lower
bound and a feasible dual-price certificate for the matching upper bound.

## Repository controls

The repository Graveyard and T1–T7 were replayed before proof. D1, D2,
P1 and P5 motivate the explicit observation check. T2–T5 are warnings about
restricting recourse. The present game uses scenario-wise binary recourse
without an affine restriction. The other geometric, scheduling and lifting
examples have different assumptions. See [mode digests](receipts/modes.json).

## Follow-up to P · 12 December, after the original test series

**O14-C7.** A proposed additional search by distinct widths would restrict
each remaining item to a late mass of $0$, $u_i=\min(1,\theta/D_i)$ or $1$.
This restriction is false. It is absent from the original P.

Take three items of first price 9 and nominal zero, widths $(1,3,3)$,
quota 2 and budget $5/2$. Any early purchase costs at least 9. For the
empty early set the greedy optimum at price $\theta$ including the price
charge equals
$$
  5\theta/2+[1-\theta]_+ + [3-2\theta]_+ .
$$
This follows by filling the free segments, then the unit-cost segment
and finally the two cost-three segments. The unique minimizing price is
1, of cost $7/2$. The attack $(1/2,1,1)$ gives prices $(1/2,3,3)$
and the same lower bound. At price one the free endpoints are $1,1/3,1/3$.
A restricted allocation of mass two must use at least one of the last
two items in full, costing at least 2 plus the shared charge $5/2$.
The vector $(1,2/3,1/3)$ costs just $7/2$ including that charge.

This uses the minimum number of items. With two items and a nontrivial
choice the residual quota is one. After ordering segments, either the
two low segments suffice or they are followed by a high segment. At
a prefix crossing each mass is an endpoint. At an isolated width where
one low segment becomes length one, an interior marginal segment could
only be part of that just-saturated low segment or of the other item.
In the former case its length is slack on both sides, giving an affine
interval through that price. In the latter case the unit-length low
segment is unused and does not affect the optimum locally. In either
case a neighboring event also attains the minimum. Full and empty
residual quotas need only endpoints.

The repaired candidate enumerates one possible exceptional late item per
group, keeping exact mass on the others. Before proof, test the fixed-price
recurrence and the candidate prices on the original 613 labeled cases,
the example above, all unordered three-item multisets with common first
price 3, nominal in {0,1} and width in {0,1,3}, quotas 1–3 and budgets
0, 1/2, 1, 3/2, 5/2, 3. This gives 1,008 grid cases. Check the charged
certificate and the cost against the adverse-scenario oracle. Also test
a mixed choice of local algorithm at each common price. A single exact
mismatch rejects the extension.

## Follow-up to A · relaxation and separation of the two scales

The supplementary construction in §1 of the starting matrix already
suggests different step sizes for the common charge and the individual
charges, and the sliding maximum. Test an additional way to remove the
search over initial scales. Keep Theorem A and its original experiment
unchanged.

Relax early purchases to $x_i\ge0$ with $x_i+y_i\le1$ and
$\sum_{i\in G_j}(x_i+y_i)=p_j$, keeping the same charge (3) in the report
and replacing the early cost by $\sum_i C_i x_i$. Call the minimum $L_*$
and the binary optimum $V$. The related single-group relaxation is in
[GKZ, Theorems 12–14, physical pp. 18–20](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=18).
Before testing, predict the following.

* Clip both marginal prices to the first price, keeping the original
  width in every segment length. The resulting scan should match a
  separate rational LP. A direct replacement of the width by the
  difference of the clipped prices is suspect.
* Refill early mass by increasing first price, respecting the fixed late
  mass. For each common threshold $0\le r<1$, buy early where $x_i>r$.
  In the remaining slots the capped late vector $y/(1-r)$ should reach
  every residual quota. Try to remove the refill step.
* Put $a_n=1-(1-1/n)^n$. Predict $a_n V\le L_*\le V$ and a rounded
  feasible certificate of cost at most $L_*/a_n$. Try to beat this
  bound with equal items, split groups, quota endpoints and tiny charges.
  Also test a proposed matching family at $\Gamma=1$, one full group,
  nominal zero, geometric widths of ratio $n/(n-1)$ and first prices
  equal to successive differences starting from zero. Test the stronger
  guess $V\le4L_*/3$ on the same family.
* With $L_*>0$ and positive budget, try a single scale
  $\tau=\epsilon L_*/(2n)$, cap $\lceil4n/\epsilon\rceil+2n$, and only
  common charges in multiples of $n\tau$. Demand the original A guarantee
  for the returned binary policy and charged bound, including at zero.

Replay the 613 labeled instances, checking the new lower value by exact
LP, every distinct rounded policy at its threshold, and the binary
objective by the scenario oracle. Require exact comparisons with all
six larger reference values, a grid including ties and fractional
budgets, and the geometric family through at least $n=32$. Test the
continuous threshold argument on feasible fractional vectors with
nonintegral early totals. Any exact disagreement blocks the affected
claim. Treat the finite search and the claim about all $n$ separately.

### Results of the relaxation checks

**O14-C8.** Without refilling early masses, thresholding can violate the
quota even on an optimal relaxed solution. Take two copies of $(1,2,0)$,
quota and budget one. The relaxed optimum one is attained at early
masses $(1/2,1/2)$ and late masses zero. With strict threshold $r=1/2$
both items are omitted. At $r<1/2$ both are bought. Under one item,
$x+y=1$ makes the threshold rule safe. With refill the example buys a
single item.

**O14-C9.** The lower example $4/3$ in GKZ Theorem 14 is not an upper
bound. At quota three and budget one take $(4,0,4),(2,0,6),(3,0,9)$.
If any item remains, the largest remaining width plus all first costs
of the larger items is nine. Buying all early also costs nine. The
uniform attack forces at least $19/3$ even if the buyer sees it before
choosing the stage. At price four, late masses $(1,2/3,4/9)$ and
complementary early masses attain this relaxed value. Thus $V/L_*=27/19$.
The bound for $n\le2$ in the report proves minimality in item count.

**O14-C10.** A single item $(1,0,2)$ at quota one and budget one half
has relaxed optimum one. Replacing its width by one, the difference
of the clipped prices, gives one half. The corrected scan clips only
the two marginal prices.

All three controls are in the function controls in check_relaxation.py.
The repaired predictions survived the recorded checks in
[relaxation.json](receipts/relaxation.json), including the forced DP
path even when the rounded incumbent already meets the target.

### Transfer test for the LP comparison

The bound on the early fraction has a possible extension to the specific
relaxation (29)–(34) in GKZ, physical p. 18. In a single group replace
the late charge by a variable $t\ge0$ subject to $f^\top y\le t$ at
every nonnegative price vector in a set. Test the same factor $a_n$
between the LP and the program with binary early purchases before using
this observation in the priority comparison. Use 240 seeded sets of
vertices of price polytopes, at most six items, and small geometric
instances including GKZ's two-item example. For each comparison solve
the LP, and independently enumerate every early set and maximize the
value of its cheapest response over the **convex hull** by exact LP.
Test every distinct rounded policy. Treat any inequality failure as a
refutation. This changes only the scope of the LP comparison. H, P and A
still refer to the frozen game.

The convexity requirement for identifying the LP with a relaxation of
the original adaptive problem matters. In O14-C1 the two attack vertices
alone give adaptive value zero. Their convex hull gives one half. A
fractional late comparator required to work simultaneously against both
vertices costs at least one half even without taking the convex hull.

## Follow-up on the tight policy examples

**O14-C11.** In the S2 family with a positive premium, one attack
that is tight against waiting need not prove the same lower bound
for all early decisions. The first failed check was the smallest S2
member, $k=2$, $\epsilon=1$, premium $1/4$, with costs multiplied by
four. At budget one take two groups of quota one. Their item triples
are $((4,0,4))$ and $((16,5,4),(4,0,8))$. The proposal to use the
late attack $(3/8,0,5/8)$ for all decisions gives $13/2$ for waiting
but only $11/2$ for an early purchase of item 1 in the second group.
That purchase actually costs eight in the worst case.

The six early choices in order $(\varnothing,\varnothing)$,
$(\varnothing,0)$, $(\varnothing,1)$, $(0,\varnothing)$, $(0,0)$,
$(0,1)$ have worst costs $13/2,20,8,10,20,8$. The fractional LP costs
six, so even the best scenario revealed before both stages cannot
certify $13/2$. The predicted optimum was correct. The failed shortcut
was its single lower witness. The corrected check uses a separate
attack conditional on one group of early purchase. See
`test_single_attack_control` in [test_sharpness.py](test_sharpness.py).

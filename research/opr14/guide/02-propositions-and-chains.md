# How the selection proofs fit together

## An upper certificate

For one early set $S$, let $y$ be a late vector in the unit box, zero
on $S$, with the prescribed residual sum in each group. For $\theta\ge0$,
$$
(c_i+D_i\delta_i)y_i\le c_i y_i+[D_i y_i-\theta]_+ +\theta\delta_i.
$$
Summing pays $\Gamma\theta$ only once. The cheapest disjoint binary
completion costs no more than the admissible vector in any one scenario.
Minimax and sorted exposure give equality after minimizing the bound
over $y,\theta$. See `OPR14.Buckets.game_iff_price` in
[Game.lean](../lean/OPR14/Game.lean).

## H and P

**H.** Modular projection counts the selected triples incident to an
element. The count is one modulo a prime larger than the number of
triples. All independent correction copies vanish in this projection.
Thus the count is exactly one. Two attacks then test opposite signs of
the residual error. Any error, early anchor or early forced item raises
the cost above the threshold. The witness in the reverse direction uses
one over each remaining denominator as a late mass. The assembled
equivalence is `OPR14.Encoding.integer_reduction` in
[Flat.lean](../lean/OPR14/Flat.lean). Construction time and membership
in NP are proved in §§3–4 of the [report](../OPR14_TECHNICAL_REPORT.md).

**P.** For fixed early decisions the late part has two segments per item.
The cheaper length is $\min(1,\theta/D_i)$, or one at zero width. Sort
by price once. Every prefix length is affine between widths. A strict
crossing of the residual quota changes the last filled position.
Between events some endpoint does at least as well as the starting
price for the frozen decisions. Reoptimize all groups at that endpoint.
This proves sufficiency of the union of local events. See
`OPR14.Scan.game_exact` in [Exact.lean](../lean/OPR14/Exact.lean).
With few width types, [P′](../widths.py) enumerates reciprocal sums and
allows one exceptional late item in each group.

## R and A

**R.** Relax early choices to fractions. Refill the available early
capacities by ascending cost while preserving late masses. At threshold
$r$, buy whenever $x_i>r$. Remaining late capacities are at most one
and can grow to $y_i/(1-r)$ before capping. The refill ensures they
reach the quota. If the old late charge is $T$, the new bill is at most
$\sum_{x_i>r} C_i+T/(1-r)$. Sorting thresholds and applying AM–GM as
in §5.4 bounds $a_nV$ by the LP optimum $L_*$, with
$a_n=1-(1-1/n)^n$. See [the comparison](../lean/OPR14/Relaxed.lean)
and [attainment at every size](../lean/OPR14/Geometric.lean).

**A.** A bucket pays for either an early item or the maximum affordable
late mass. Keep exact masses, maximize their sum, then remove surplus.
For positive budget and optimum, R gives $0<L_*\le V\le2L_*$.
Take $\tau=\epsilon L_*/(2n)$. Round the shared price charge up in
steps of $n\tau$ and each item charge up in steps of $\tau$. Increasing
the price only reduces late excess. The total extra allowance is at most
$2n\tau=\epsilon L_*\le\epsilon V$. Thus a feasible cost $J$ lies
between the true optimum $V$ and a charged bound $U\le(1+\epsilon)V$.
The zero cases return exact plans. See `OPR14.Fast.accelerated` in
[Accelerated.lean](../lean/OPR14/Accelerated.lean) and
[the Python search](../relaxation.py).

## Why H and A coexist

Even integer inputs can produce very close fractional policy costs.
Proposition 8 gives differences $3/Q$ with $Q$ a product of distinct
odd primes. The input has polynomial unary length in the number of
primes. Reciprocal-polynomial tolerance can leave two decisions in the
allowed band. See [Separation.lean](../lean/OPR14/Separation.lean)
and the [exact policy checks](../receipts/policy_gap.json).

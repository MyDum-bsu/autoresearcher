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

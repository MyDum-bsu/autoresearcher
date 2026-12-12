# How close can a returned policy get to the FPTAS bound?

## Additional test registered after the main study

The fixed predictions in [the original plan](PROBLEM_SPEC.md) concern
the upper guarantee. These tests address its sharpness for the code.
They use no modifications to the solvers. The 613 original cases remain
a separate sample. Use the exact choice conventions in
[algorithms.py](algorithms.py) and [relaxation.py](relaxation.py).

**S1.** Take any rational $0<\epsilon\le1$, an integer $n\ge6$ with
$(n+1)/\epsilon$ integral, $H=(n+1)/\epsilon+2$ and $m=n-2$.
One group must take all $n$ items at budget one. In $(C,c,D)$ order
use
$$
 (m(H-6),0,mH),\qquad(2mH,0,mH),\qquad
 m\text{ copies of }(m,1,1).
$$
The predicted optimum is $m(H+1)$. The predicted basic scheme buys only
the $m$ small items early, with a worst cost $m(H+m)$. This would make
its worst-case ratio approach $1+\epsilon$ even on integer data.
Test the maximum of remaining widths directly, compare the price and
the early set, and run the independent exact all-subsets oracle on small
members. Include integral and nonintegral reciprocals of $\epsilon$.
Challenge the conjecture at the smallest size, the two cap boundaries,
and both ends of the tolerance range. Check the actual accelerated policy
as well, without extrapolating S1 to its different grid.

Any exact disagreement with these predictions rejects the relevant
formula. Record the case before changing a conjecture. The question here
concerns these implementations. A lower bound on a particular returned
policy gives no general hardness of approximation.

**S2.** Test the accelerated scheme at the early stopping boundary.
For $k\ge2$, take the $k$ geometric widths $D_i$ and early costs
$C_i$ of (17) in the [report](OPR14_TECHNICAL_REPORT.md). Use $k$
groups of quota one with one primary item $(C_i,0,D_i)$ per group.
For every $i>1$ add a second item $(2D_k,C_i,D_1)$ after the primary.
At budget one, predict a binary optimum equal to the relaxed value
$a_kD_k$. The primary and secondary segment order and inclusive stopping
test should make the accelerated scheme return the all-early static
solution of cost $D_k$ whenever $\epsilon\ge1/a_k-1$.
If $\epsilon<1/a_k-1$, increase both the early and nominal costs of
the first group by $z=(D_k-a_k D_k)/\epsilon-a_k D_k$, clearing all
cost denominators together. Predict equality in the requested factor
$1+\epsilon$ for the actual policy. Over all input sizes, the predicted
supremum for this implementation is $\min(1+\epsilon,e/(e-1))$.

Check every breakpoint certificate, the uniform primary attack, a
matching binary-policy upper bound, and the reported early set and cost.
Verify all early choices at small sizes. Test rational tolerances below,
at and above the unshifted transition. Reverse the within-pair order to
expose dependence on ties. Also measure cases just below the stopping
boundary where the DP must run. The formula concerns the public solver
with its original order of arguments and tie rules.

## Two controls registered after the initial S1 and S2 runs

* **S1, adjacent cap.** Replace $H$ by $(n+1)/\epsilon+1$ and
  $H-6$ in the first price by $H-4$ at this new $H$. Predict the
  half-sized bucket grid now fits with one bucket to spare. All items
  should be deferred, giving exact policy cost.
* **S2, strict segment order.** Add $\eta=1/(2k)$ to each secondary
  nominal price before integer scaling and put the secondary item
  first. Predict the same returned cost $D_k+z$ before scaling, with
  optimum increased by $\eta\sum_{i=2}^k(1-D_1/D_i)$. Check the
  matching attack and binary upper certificate. This tests whether
  strict order of the critical marginal costs preserves the limiting
  ratio. Run separately from the exact tie and reversed tie.

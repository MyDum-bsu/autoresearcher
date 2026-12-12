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

# What breaks if a step is simplified?

Try to predict the answer to each variation before reading the next column.

| Temptation | Small witness | What goes wrong |
|---|---|---|
| Check only width endpoints | Two copies of $(2,0,1)$, quota and budget one | Prices zero and one both yield a best bound of one. The prefix reaches the quota at price $1/2$. |
| Reset the budget between groups | The same two items in singleton groups | Both must be bought. One shared attack costs one. Separate budgets cost two. |
| Permit only endpoints of late masses | First prices nine, nominal zero, widths $1,3,3$, quota two, budget $5/2$ | The optimum $7/2$ uses masses $(1,2/3,1/3)$ at price one. One exception is necessary. |
| Threshold before refill | Two copies of $(1,2,0)$, quota one, early masses $(1/2,1/2)$, late masses zero | A strict threshold of $1/2$ buys nothing and leaves zero late capacity. Refill first. |
| Clip widths along with prices | $(1,0,2)$, quota one, budget $1/2$ | Replacing width two by one changes the value from one to $1/2$. |
| Use $4/3$ as an upper bound on the LP gap | $(4,0,4),(2,0,6),(3,0,9)$, quota three, budget one | $V=9$ and $L_*=19/3$, giving $27/19>4/3$. |

The [Graveyard](../GRAVEYARD.md) records the parent statements, failed
variants and repairs. The [replay](../replay.py) includes
[the T1–T7 battery](../../../verification/falsifiers/battery_t1_t7.py).
The exact game checks also use the [rational simplex implementation](../../../verification/oracles/exact_lp.py).

## A failed numerical shortcut

A zero requested MIP gap does not imply exact feasibility. In
`random-0431`, the default solver returned $28.999999809523807$
with an early binary variable close to $4.76\cdot10^{-8}$. The exact
value is 29. The [original output](../receipts/falsification.json)
retains both solves. The [independent reader](../verify_certificates.py)
instead evaluates a rational attack for every legal early set and checks
matching certificates for all returned policies.

## A zero LP gap can still lead to a nonoptimal policy

Take budget one, a singleton $(1,0,1)$ and a group of two items
$(1,0,2),(4,1,1)$. Both quotas are one. Splitting the budget equally
between the first two items forces a total of $3/2$. Waiting achieves it.
The LP agrees. At $\epsilon=1/3$ the accelerated algorithm can already
return cost two because its static and threshold certificates all cost
two. Reversing the tied pair lets the LP fill the alternative and the
algorithm returns the exact value. This uses the actual tie order in
[relaxation.py](../relaxation.py).

The [proof in Appendix A](../paper/main.pdf#page=22) gives the worst
ratios over all input sizes. At fixed tolerance the basic scheme can
approach $1+\epsilon$. The accelerated one has supremum
$\min(1+\epsilon,e/(e-1))$. Its worse examples can have only unit quotas,
where an exact algorithm would also be available. O14-C11 in the
[Graveyard](../GRAVEYARD.md) shows why the lower attack needs to depend
on the early purchases when the tie is broken by a price increase.

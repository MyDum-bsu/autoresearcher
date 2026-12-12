# What does the buyer know when choosing the last item?

Each item has three numbers. Pay $C_i$ now or wait for the price
$c_i+D_i\delta_i$. Nature has $\sum_i\delta_i\le\Gamma$ with
$0\le\delta_i\le1$ and sees the early purchases. Complete each quota
after observing the entire price vector. Every purchase is binary and
irrevocable. The [specification](../PROBLEM_SPEC.md) fixes the information
available at each move.

```mermaid
flowchart LR
    A["Buyer chooses early items"] --> B["Nature sees the choice"]
    B --> C["One budget sets all late prices"]
    C --> D["Buyer sees prices and completes each quota"]
    D --> E["Add both bills"]
```

## Solve the smallest informative game

Use two items $(2,0,1)$, one group, quota one and budget one. Waiting
costs the smaller of two prices whose sum is at most one. Nature can
make both prices $1/2$, so the answer is exactly $1/2$. Choosing a late
item before seeing prices lets Nature spend one on that item. Allowing
only binary attacks leaves a free late choice. The three values are
different on the very same price data.

A late vector with two halves certifies the bound because the minimum
is at most the average. On observing $(1,0)$, buy the second item. On
observing $(0,1)$, buy the first. The executable action never buys
half of either. See the [price proof](../paper/main.pdf#page=3)
and [policy implementation](../game.py).

## Results to keep separate

| Result | What it supplies | Limit |
|---|---|---|
| H | Strong NP-completeness with a common first price for each fixed positive rational budget | Quotas may grow |
| P | Exact optimization at bounded quotas with a shared budget | The polynomial degree depends on the quota cap |
| P′ | Each group can instead have few positive width types | The proof is in §4.1 of the [report](../OPR14_TECHNICAL_REPORT.md) |
| A | A policy and bound within a factor $1+\epsilon$ | Accuracy may need to be exponentially fine for exact decisions |
| R | A sharp bound on relaxing early choices | The gap is specific to the relaxation |

## Connection to the control reading

[Dmitruk, physical p. 1](../../../corpus/our_papers/A4_Дмитрук_2022.pdf#page=1)
describes correcting a control after exact observations at specified
times. The common question is which observations can change the next
action. Here there is one observation, the late prices. Disturbances
yielding identical prices must induce the same purchase. This is a
comparison of information patterns only. The selection theorems use
finite binary actions. Source SHA-256
`4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420`.

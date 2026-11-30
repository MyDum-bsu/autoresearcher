# P1: a current observation is not an information state

One scalar unknown is constant, `theta' = theta`, with two possible values
`{-1, 1}`. At date 0 the sensor reads `theta`; the only subsequent reading,
at date 1, is zero. There is no intermediate control (hence no signaling).
A terminal action in `[-1,1]` incurs `|theta-u|`. Equivalently use the two
linear epigraph rows `theta-u <= eta`, `u-theta <= eta`. Additive noise is
the degenerate box `[0,0]`. The *observed*, not the hidden, states coincide.

For any common action, the two errors have sum at least 2 by the triangle
inequality; zero attains worst error 1. A one-bit controller stores the first
sign and returns it, attaining zero, the nonnegativity lower bound. One
possible history cannot exhibit a merge. A single action taken immediately
after the informative reading cannot exhibit forgetting: the reset and the
subsequent decision are essential.

Replay from the repository root:
`python3 -B -m domains.ogu_aro.graveyard_witnesses.replay P1-memory-merge-loss`.
The checker solves the common-action LP and substitutes both targets in the
original terminal rows. The two-sign restriction is important: one bit is not
enough for zero loss on a nondegenerate continuous interval.

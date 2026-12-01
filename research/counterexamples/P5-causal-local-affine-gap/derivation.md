# P5: Simple 3-Stage Support Does Not Imply Causal Local Affine Feasibility

## Refuted Hypothesis
> Simplicity of the full 3-stage support polytope $\mathcal{U}$ (every vertex has degree equal to $\dim(\mathcal{U})$) together with global causal feasibility implies the existence of a causal (non-anticipative) locally affine feasible policy.

In two-stage fixed-recourse problems, Dai & Ho (2026, arXiv:2608.22999, Thm. 2, physical pp. 1, 6) show that polyhedral simplicity of the support guarantees local affine feasibility around every vertex. When a third decision stage is introduced with non-anticipativity ($y_1$ depends only on $\xi_1$, while $y_2$ observes $(\xi_1, \xi_2)$), simplicity of the full joint support $\mathcal{U}$ is **strictly insufficient**.

## Minimal Exact Counterexample ($\mathcal{U} \subset \mathbb{R}^2$)
Take the 2D $\ell_1$-diamond
$$\mathcal{U} = \{(\xi_1, \xi_2) \in \mathbb{R}^2 : |\xi_1| + |\xi_2| \le 1\},$$
with 4 vertices $v_T = (0, 1)$, $v_B = (0, -1)$, $v_R = (1, 0)$, and $v_L = (-1, 0)$. Every vertex has degree $2 = \dim(\mathcal{U})$, so $\mathcal{U}$ is **simple**.

Consider the 3-stage fixed-recourse feasibility system with $y_1(\xi_1) \in \mathbb{R}$ (stage 1, non-anticipative) and $y_2(\xi_1, \xi_2) \in \mathbb{R}$ (stage 2):
1. $-y_1 \le 1 - 2\xi_1 - \xi_2$  ($y_1 \ge 2\xi_1 + \xi_2 - 1$),
2. $-y_1 \le 1 + 2\xi_1 + \xi_2$  ($y_1 \ge -2\xi_1 - \xi_2 - 1$),
3. $-y_2 \le -\xi_2$              ($y_2 \ge \xi_2$),
4. $-y_2 \le \xi_2$               ($y_2 \ge -\xi_2$),
5. $y_1 + y_2 \le 1$              (shared stage-1/stage-2 capacity coupling).

## Proof of Separation
1. **Global 3-stage causal feasibility:** $(y_1^\star(\xi_1), y_2^\star(\xi_1, \xi_2)) = (|\xi_1|, |\xi_2|)$ depends causally on the observed prefix and satisfies (1)-(5) everywhere on $\mathcal{U}$.
2. **Per-vertex local affine feasibility (both 2-stage Dai-Ho and per-vertex causal):**
   - On $\mathcal{U} \cap \{\xi_2 \ge \tfrac{1}{2}\}$ around $v_T = (0, 1)$: $(y_1^T, y_2^T) = (+\xi_1, \xi_2)$.
   - On $\mathcal{U} \cap \{\xi_2 \le -\tfrac{1}{2}\}$ around $v_B = (0, -1)$: $(y_1^B, y_2^B) = (-\xi_1, -\xi_2)$.
   - On $\mathcal{U} \cap \{\xi_1 \ge 0\}$ around $v_R = (1, 0)$: $(y_1^R, y_2^R) = (\xi_1, 1 - \xi_1)$.
   - On $\mathcal{U} \cap \{\xi_1 \le 0\}$ around $v_L = (-1, 0)$: $(y_1^L, y_2^L) = (-\xi_1, 1 + \xi_1)$.
3. **Failure of causal local affine gluing at the shared stage-1 history $\xi_1 = 0$:**
   Suppose for any $\varepsilon > 0$ there is a single affine stage-1 rule $y_1(\xi_1) = a + b\xi_1$ admitting *any* (even nonlinear) feasible stage-2 recourse $y_2(\xi_1, \xi_2)$ on $\mathcal{U} \cap (B_\varepsilon(v_T) \cup B_\varepsilon(v_B))$. Let $\delta = \min(\varepsilon/2, 1/2) > 0$.
   - At $v_T = (0, 1)$: (1) gives $a \ge 0$, while (3) and (5) give $a \le 1 - y_2 \le 1 - 1 = 0$, so $a = 0$.
   - At $p_T(\delta) = (\delta, 1 - \delta) \in \mathcal{U} \cap B_\varepsilon(v_T)$: (1) gives $b\delta \ge \delta$, while (3) and (5) give $b\delta \le 1 - (1 - \delta) = \delta$, pinning **$b = +1$**.
   - At $p_B(\delta) = (-\delta, -1 + \delta) \in \mathcal{U} \cap B_\varepsilon(v_B)$: (2) gives $-b\delta \ge \delta$, while (4) and (5) give $-b\delta \le 1 - (1 - \delta) = \delta$, pinning **$b = -1$**.
   - Contradiction: $+1 = b = -1$.

## Geometric Diagnosis and Sufficient Escape
The obstruction arises because $v_T$ and $v_B$ project to $\xi_1 = 0$, an interior point of $\pi_1(\mathcal{U}) = [-1, 1]$, rather than factoring through a shared local stage-1 simplex. In `verification/lean/AroProofs/BridgeP5CausalLocalAffine.lean`, `causal_local_affine_feasible_of_product_or_simplex_projection` proves that whenever fibers above a stage-1 point admit compatible simplex-product charts (or a fiber-preserving affine retraction over a simplex projection), global causal feasibility guarantees causal local affine feasibility with a single shared affine stage-1 glue.

## Replay
```sh
python3 -B research/counterexamples/P5-causal-local-affine-gap/checks/check_p5_causal_gluing.py
python3 -B -O research/counterexamples/P5-causal-local-affine-gap/checks/check_p5_causal_gluing.py
python3 -B -m domains.ogu_aro.graveyard_witnesses.replay P5-causal-local-affine-gap
```

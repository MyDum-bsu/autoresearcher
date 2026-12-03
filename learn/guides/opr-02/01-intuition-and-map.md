# OPR-02: What must a causal decision remember? — Intuition and model map

Two questions sound alike: can we eliminate a decision variable, and can we delete a past observation from a decision rule? Follow the information available when the action is chosen. The first question concerns feasibility at a cost level. The second concerns the cost of restricting a policy class.

**One exact state observation.** In a linear terminal control problem, commit a prefix before disturbances, observe the state once, then commit the entire suffix before future noise. Both controls and disturbances range over boxes; prefix and future noise blocks vary over their Cartesian product. The observed state and committed prefix determine the propagated prefix disturbance. There is no need to recover its entire history. At each prefix and candidate cost level, ask whether a common action at each observation can meet *all* terminal rows.

**Scalar durable inventory (P6).** Order before the current demand, carry unused stock forward, and never backlog or dispose. Start empty. Normalized demands satisfy 0 ≤ zⱼ ≤ 1 and Σ zⱼ ≤ G, one shared integer budget, 1 ≤ G ≤ T. With cumulative production Xⱼ and demand Dⱼ, pay cX_T + hΣ(Xⱼ − Dⱼ). Count strictly past demand coefficients in affine **order increments**, not intercepts or coefficients in cumulative orders. A budget of s coefficients permits *any* mask of size at most s, not just the last s dates.

**Outside both models.** The d = 20…200 scale grid uses perishable stock, routed signed revisions and two grades. A lag-minus-dense gap there compares different information windows. A dense-minus-lifted gap compares features. Neither is an interval width for scalar P6; neither follows from the two Lean targets in this brief.

# Mathematical Foundations of the OGU--ARO Bridge

This note fixes the notation, source lineage, and logical boundaries used by the Tier-1 OGU--ARO bridge paper. It is a foundations document, not a new numerical experiment and not a claim of independent review.

## 1. Source lineage and the model actually bridged

### 1.1 A1--A5 are a lineage, not one identical problem

The labels A1--A5 denote a **source lineage**. They must not be compressed into the false statement that all five sources solve the same mathematical model.

- **A1 (2004)** is retained as provenance for the Dmitruk-school line of guaranteed control. The local PDF is hash-pinned in the [corpus manifest](../corpus/MANIFEST.md) as `corpus/our_papers/A1_Балашевич_2004.pdf` with SHA-256 `4569a9d9dca6bacb4a2927a1c8c39689e5a3b73dced51ba1d08a290a28d5c9a1`. No additional mathematical transfer is asserted from it here.
- **A2 (2018)** concerns **one closure in linear nonstationary systems**. It is a nonstationary single-measurement ancestor, not the stationary multi-closure theorem target. The pinned file is `corpus/our_papers/A2_Дмитрук_2018.pdf`, SHA-256 `fca596196bdfe1f8740a767427fe1fd761a8c0712f6b3b314bf0832fe9d29dc9`.
- **A3 (2021)** concerns **one exact observation**. The extraction record in [bridge-transfer-v1/sources.json](../research/claims/bridge-transfer-v1/sources.json) is anchored at physical pages 2--5; in particular physical page 4 records exact measurement of the current state and selection of a new whole control input, and physical page 5 records convex polyhedral epigraph level sets. The pinned file is `corpus/our_papers/A3_Костюкевич_Дмитрук_2021.pdf`, SHA-256 `2330f4ac22dd57b924b17f130a7937769ea6f6f56f825f1779102a038a347288`.
- **A4 (2022)** is the direct stationary bridge source. The extraction record covers physical pages 2--6: stationary matrices, control and disturbance boxes, a signed terminal linear worst cost, exact measurement of the **current state**, and selection of the **whole next control block**. Physical page 6 records closure containment, Bellman cost, and the `+∞` infeasibility convention. Physical page 12 contains Example 1. The pinned file is `corpus/our_papers/A4_Дмитрук_2022.pdf`, SHA-256 `4f26e650ec6c86e7058e9a2228d8b12bd20fbcd1f8a4ba0c45a3cae8135ec420`.
- **A5 (2022 dissertation), Chapter 2**, supplies multi-closure context. The [literature catalogue](../research/literature/catalog.json) anchors the multi-closure polyhedral framework at physical pages 17 and 19. This context does not turn every result in the present paper into a theorem of A5.

The complete per-source SHA-256 list is in [corpus/MANIFEST.md](../corpus/MANIFEST.md); extraction anchors are in [research/claims/bridge-transfer-v1/sources.json](../research/claims/bridge-transfer-v1/sources.json), and catalogue metadata are in [research/literature/catalog.json](../research/literature/catalog.json). This note does **not** claim inspection of omitted PDFs or omitted pages.

### 1.2 Time-varying notation versus the stationary frozen Lean model

For exposition, use the finite-horizon time-varying recurrence
\[
  x_{t+1}=A_t x_t+B_t u_t+E_t w_t,\qquad t=0,\ldots,N-1,
\]
with initial state \(x_0\) given and horizon \(N\). At time \(t\), the control and disturbance satisfy the componentwise nonempty box constraints
\[
  u_t\in U_t=[u_t^{-},u_t^{+}],\qquad w_t\in W_t=[w_t^{-},w_t^{+}],
\]
and the joint disturbance is rectangular in time:
\[
  W^{N}=W_0\times\cdots\times W_{N-1}.
\]
The terminal constraint set is the polyhedron
\[
  X_N=\{x:\ell\le Hx\le h\},
\]
read componentwise, and the terminal objective is the **signed** linear cost \(c^{\top}x_N\). A schedule is written explicitly as
\[
  R=\{r_1<\cdots<r_k\}\subseteq\{1,\ldots,N-1\}
\]
and is known ex ante.

At a closure \(r\in R\), the controller exactly observes the current state \(x_r\) and then chooses the entire next control block before the future disturbance is revealed. The first control block is fixed before the first closure; the next block is chosen once at the closure, not re-optimized after future noise. In the source language this is a block policy on the observed state or history. In the ARO language the suffix decision depends on the information available at that decision time. These two measurability classes are the objects translated by the bridge. Borel regularity is our formal implementation convention, not source wording.

The symbols \(A_t,B_t,E_t\) in this section are deliberately time-varying. The frozen Lean core used for the Tier-1 formalization is the stationary special case \(A_t=A\), \(B_t=B\), \(E_t=E\), with one closure split into a prefix of length \(r\) and a suffix of length \(q\). Nothing in the formal development should be read backwards as a theorem about arbitrary time-varying systems unless those assumptions are separately stated.

For a minimization problem define
\[
  V(R)=\inf_{\text{causal feasible }\pi}\;
         \sup_{w\in W^N} c^{\top}x_N(\pi,w),
\]
where \(V(R)=+\infty\) if no feasible causal policy exists. When both values are finite, the value of the schedule is the finite difference
\[
  G(R)=V(\varnothing)-V(R).
\]
If \(R_1\subseteq R_2\), a history-dependent controller can simply ignore the extra observations in \(R_2\setminus R_1\), so the corresponding infimum cannot increase. This is only nested-schedule monotonicity. It is not a monotone-in-date rule for a single closure, and it is not submodularity or supermodularity of \(G\).

## 2. Deviation geometry, finite reduction, and certificates

### 2.1 Prefix deviation and indistinguishable fibres

Let \(\Phi(t,k)\) denote the state-transition product from time \(k\) to time \(t\), with the convention
\[
  \Phi(t,k)=A_{t-1}A_{t-2}\cdots A_k\quad (t>k),\qquad \Phi(t,t)=I.
\]
For a fixed prefix control block \(a\), write \(s_0\) for the nominal state at the closure \(r\) obtained with zero disturbance. The disturbance-induced deviation is
\[
  \xi=\sum_{t=0}^{r-1}\Phi(r,t+1)E_t w_t.
\]
Equivalently, with
\[
  L=\bigl[\Phi(r,t+1)E_t\bigr]_{t<r},
\qquad
  \Xi=L(W^r),
\]
the observed exact state is \(s=s_0+\xi\) for some \(\xi\in\Xi\). If the source suffix rule is \(\pi(s)\), the deviation rule is
\[
  b(\xi)=\pi(s_0+\xi).
\]
Conversely, when \(s\) lies in the reachable cell, the inverse translation is
\[
  \pi(s)=b(s-s_0).
\]
No injectivity of \(L\) is assumed. All disturbance prefixes in the fibre
\[
  L^{-1}(\xi)=\{w^-\in W^r:Lw^-=\xi\}
\]
produce the same measurement and are indistinguishable at the closure. A causal suffix policy may depend on \(\xi\), but it cannot use which representative of the fibre generated \(\xi\).

### 2.2 Terminal expansion and exact support tightening

After the closure, write the terminal state as
\[
  x_N=P(s_0+\xi)+F b+D w^+,
\]
where \(P\) propagates the measured state to the terminal time, \(F\) is the fixed-recourse suffix-control matrix, \(b\) is the whole suffix control block selected at the closure, and \(D w^+\) is the future-disturbance response. Put
\[
  z=P(s_0+\xi)+F b,
\qquad x_N=z+D w^+.
\]
For a row functional \(v\), the robust inequality
\[
  v^{\top}x_N\le\beta
  \quad\forall w^+\in W^q
\]
is exactly
\[
  v^{\top}z+h_{W^q}(D^{\top}v)\le\beta,
\]
where \(h\) is the support function. This tightening is applied to:

1. the upper terminal rows \(+H_i x_N\le h_i\);
2. the lower terminal rows rewritten as \(-H_i x_N\le-\ell_i\);
3. the signed cost row \(c^{\top}x_N\le\eta\).

For a rectangular product of stagewise boxes, the support function is exact and separates into the sum of the stage support functions. In the stationary hypercube normalization this is a weighted sum of absolute values. For general nonempty compact stagewise disturbance sets, the same rowwise statement uses the Minkowski support function; polyhedral finite-vertex reduction is available only when the relevant geometry has finitely many vertices.

The future cannot be replaced by an independent marginal support when conditioning on the observation changes the distribution or feasible set of future disturbances. For coupled or nonrectangular uncertainty, the support tightening must use the conditional future uncertainty set, not a product of marginal supports.

### 2.3 Fixed recourse, vertices, and measurable interpolation

Fixed recourse means that \(F\) does not depend on the uncertain disturbance. Once the measured deviation \(\xi\) is known, the whole suffix block \(b(\xi)\) is chosen before \(w^+\). On a polyhedral \(\Xi\), the finite reduction assigns a candidate suffix block \(b_j\) to each relevant vertex \(\xi_j\). A point
\[
  \xi=\sum_j\lambda_j(\xi)\xi_j,
  \qquad \lambda_j(\xi)\ge0,\quad \sum_j\lambda_j(\xi)=1,
\]
inside a fixed triangulation receives the barycentric control
\[
  b(\xi)=\sum_j\lambda_j(\xi)b_j.
\]
The triangulation is fixed in advance and must respect faces and lower-dimensional relative interiors; then the barycentric selection is continuous on each simplex and continuous across shared faces. Since control boxes are convex, interpolation preserves control feasibility. Because all tightened rows are linear in \(b\), feasibility at the vertices implies feasibility throughout the polytope.

There are two distinct constructions. When using the corner-indexed LP on the original disturbance box, the kernel selects a measurable right inverse of \(L\) and interpolates on that original box. This resolves indistinguishable fibres without pretending that two distinct prefixes are distinguishable. Interpolation directly on a triangulation of the observed image \(\Xi\) needs no right inverse: the barycentric coordinate of the observed point itself determines the suffix block.

### 2.4 Two-sided minimization certificates

For a minimization value \(V^\star\), a lower number \(L\) must come from a valid relaxation of the information constraints, a dual witness, or another adversarial bound valid for the unrestricted causal problem. A feasible causal policy supplies a worst-case cost \(J\), and numerical verification may record it as the upper number \(U\). The required chain is
\[
  L\le V^\star\le J\le U.
\]
The exact value is certified only when \(L=U\). A positive residual no larger than the prescribed tolerance certifies an approximation, never exact equality. A feasible policy by itself proves only an upper bound. For a reward-maximization presentation of the same minimization certificate, the corresponding reward interval is
\[
  [-U,-L].
\]

A restricted class certificate requires special care. If the restricted class is smaller than the unrestricted causal class, its optimal cost \(V_{\rm restricted}\) satisfies \(V^\star\le V_{\rm restricted}\). A feasible restricted policy is therefore an upper bound for the restricted problem and also for the unrestricted problem, but it is not a lower bound and not a proof of unrestricted optimality. To certify strict loss from a restriction, one needs separated intervals, for example a restricted lower bound strictly above an unrestricted upper bound.

### 2.5 Multistage translation

With several closures, the same construction is applied recursively. At each closure, past decisions are already fixed data, the current observation is translated into its deviation coordinate, and the next block is selected before the next uncertain block. History-dependent policies and current-state/Markov policies must remain distinct: the latter are a restriction of the former and can be strictly weaker at two or more closures.

### 2.6 Frozen Lean inventory map

The exact declaration names audited in [verification/lean/AroProofs/Inventory.lean](../verification/lean/AroProofs/Inventory.lean) are the formal evidence tokens. The principal mapping used in the paper is:

| Track | Formal content represented | Inventory token examples |
|---|---|---|
| F1/F2 | Nonempty blocks, chronological expansion, observation fibres, forward/reverse policy translation, epigraph equality | `lean:BridgeFormalV2.Proofs.nonempty_blocks`, `lean:BridgeFormalV2.Proofs.expansion`, `lean:BridgeFormalV2.Proofs.observation_fibre`, `lean:BridgeFormalV2.Proofs.forward_policy`, `lean:BridgeFormalV2.Proofs.reverse_policy`, `lean:BridgeFormalV2.Proofs.epigraph_equality` |
| F3 | Future expansion, attained box support, exact row tightening | `lean:BridgeFormalV3.Proofs.future_expansion`, `lean:BridgeFormalV3.Proofs.attained_support`, `lean:BridgeFormalV3.Proofs.robust_row`, `lean:BridgeFormalV3.Proofs.exact_tightening` |
| F4 | Measurable fibre selector, finite vertex-LP reduction, exact source/ARO epigraphs | `lean:AroProofs.BridgeF4VertexLP.borel_right_inverse_exists`, `lean:AroProofs.BridgeF4VertexLP.vertex_lp_epigraph_eq_aro`, `lean:AroProofs.BridgeF4VertexLP.extreme_vertex_lp_epigraph_eq_source` |
| G1 | Recursive multi-closure translation and Markov-versus-history separation | `lean:AroProofs.BridgeG1Multistage.multistage_history_epigraph_eq_aro`, `lean:AroProofs.BridgeG1Multistage.exists_markov_strictly_weaker_than_history_k2` |
| G2 | Compact/conic support tightening and non-box boundaries | `lean:AroProofs.BridgeG2ConicSupport.general_exact_tightening`, `lean:AroProofs.BridgeG2ConicSupport.l2_ball_not_finset_conv_2d` |
| O1 | Simplex exactness, shear failure, diagonal exactness boundary | `lean:AroProofs.BridgeO1ADRExactness.adr_exact_on_simplex`, `lean:AroProofs.BridgeO1FullRankRecourse.exists_bridge_2d_fullrank_invertible_strict_adr_gap`, `lean:AroProofs.BridgeO1FullRankRecourse.bridge_adr_exact_diagonal` |
| O2 | Lifted and piecewise-affine rules, separable failure, diagonal-hinge restoration | `lean:AroProofs.BridgeO2LiftedADR.exists_bridge_2d_separable_strict_gap`, `lean:AroProofs.BridgeO2LiftedADR.diagonal_lifted_adr_exact_on_box2d` |
| O4 | Closure value and scheduling non-submodularity boundaries | `lean:AroProofs.BridgeO4ClosureValue.strict_gain_iff_corner_separation`, `lean:AroProofs.BridgeO4Scheduling.exists_strict_supermodular_synergy` |
| O8 | Prefix versus full clairvoyance quantifier gap | `lean:AroProofs.BridgeO8QuantifierGap.prefixMaximin_subset_fullMaximin`, `lean:AroProofs.BridgeO8QuantifierGap.exists_prefix_zero_full_strict_gap_witness` |
| Illustrative P1--P3 | Elementary information monotonicity, one-dimensional exactness, and two-path scalar identities | `lean:AroProofs.Aroform.info_value_monotone`, `lean:AroProofs.Aroform.one_d_exactness`, `lean:AroProofs.Aroform.l2a_diff_two_path`, `lean:AroProofs.Aroform.l2a_sum_two_path` |

### 2.7 ADR, LDR, lifted rules, and epigraph-versus-value claims

In deviation coordinates an affine decision rule (ADR) has the form
\[
  b(\xi)=b_0+K\xi,
\]
with the intercept \(b_0\) explicit. A linear decision rule (LDR) statement must likewise specify whether the constant/intercept term is present and how it is counted in sparsity. A lifted ADR first maps the observation to causal features \(\psi(\xi)\), for example
\[
  \widetilde\xi=(\xi,|\xi_1-\xi_2|),
\]
and then uses
\[
  b(\xi)=b_0+K\psi(\xi).
\]
A piecewise-affine rule is affine on each cell of a fixed polyhedral partition; the interpolants used here are continuous. It is not the same object as an unrestricted measurable causal policy.

Two levels of claim must never be merged:

- **whole-epigraph equality** means every achievable bound level is preserved between two policy/model classes;
- **value equality** means only the two infima coincide.

Value equality does not imply equality of all epigraph levels, and epigraph equality is stronger than a numerical agreement at one optimal value.

## 3. Common shear example and policy-class boundary

The paper uses the following single running example. It is also the exact continuous-box model certified by [check_o1_shear_gap.py](../research/counterexamples/O1-fullrank-shear-gap/checks/check_o1_shear_gap.py), whose lifting counterpart is [check_o2_lifting_gap.py](../research/counterexamples/O2-separable-lifting-gap/checks/check_o2_lifting_gap.py).

### 3.1 Data and tightened rows

Take two steps, \(x_0=0\), and
\[
  A=E=H=I_2,\qquad
  U=\left[-\frac12,\frac12\right]^2,\qquad
  W=[-1,1]^2,
\]
\[
  B=\begin{pmatrix}1&1\\0&1\end{pmatrix},\qquad
  g_{\min}=\begin{pmatrix}0\\-1\end{pmatrix},\quad
  g_{\max}=\begin{pmatrix}4\\3\end{pmatrix},\quad
  c=\begin{pmatrix}1\\1\end{pmatrix}.
\]
Let \(a\) be the fixed first control and let \(v=w_0\) be the first disturbance. The first state is
\[
  s=Ba+w_0.
\]
For fixed \(a\), exact observation of \(s\) determines the singleton fibre
\[
  w_0=v=s-Ba;
\]
all second-step disturbances \(w_1\in[-1,1]^2\) remain compatible. Write \(b(v)\) for the second control block and
\[
  z=B(a+b(v))+v,\qquad x_2=z+w_1.
\]
Because \(w_1\in[-1,1]^2\), the robust terminal inequalities tighten exactly to
\[
  1\le z_1\le3,\qquad 0\le z_2\le2,
\]
and the worst terminal cost row is
\[
  z_1+z_2+2\le\eta.
\]
The finite vertex LP uses one common first control \(a\), independent vertex controls \(b(v)\) at the four corners \(v\in\{-1,1\}^2\), the control box constraints, and these tightened rows.

### 3.2 Adjustable lower bound and feasible upper witness

At \(v=(-1,-1)\), the row \(z_1\ge1\) is
\[
  a_1+a_2+b_1+b_2-1\ge1.
\]
Every control component is at most \(1/2\), so equality is forced:
\[
  a_1=a_2=b_1(-1,-1)=b_2(-1,-1)=\frac12.
\]
At \(v=(-1,+1)\), the first coordinate of \(v\) is still \(-1\), so the same row again forces
\[
  b(-1,+1)=\left(\frac12,\frac12\right).
\]
Then
\[
  z_1=1,\qquad z_2=\frac12+\frac12+1=2,
\]
and the worst cost at this corner is at least
\[
  z_1+z_2+2=5.
\]
Thus every causal adjustable policy has worst-case cost at least \(5\).

The piecewise causal rule
\[
  b_1(v)=-\frac{v_1}{2},\qquad
  b_2(v)=\max\left(0,-\frac{v_1}{2},-\frac{v_2}{2}\right)
\]
satisfies the control box and has worst tightened cost \(5\) on the continuous square. Consequently
\[
  V_{\mathrm{ARO}}=5
\]
for this model. The exact checker certifies the continuous-box verification rather than only the four corners.

### 3.3 Affine-rule lower and upper bounds

Now restrict the second control to an affine decision rule
\[
  b(v)=b_0+Kv.
\]
The two corners \((-1,-1)\) and \((-1,+1)\) both force \(b_2=1/2\). Since they have the same first coordinate and opposite second coordinates, the \(v_2\)-coefficient of affine \(b_2\) is zero. At \(v=(+1,-1)\), the lower row \(z_2\ge0\) gives
\[
  \frac12+b_2-1\ge0,
\]
hence \(b_2\ge1/2\), while the control box gives \(b_2\le1/2\). Therefore affine \(b_2\) is identically \(1/2\) on the square.

At \(v=(+1,+1)\),
\[
  z_2=\frac12+\frac12+1=2,
\]
and the control lower bound \(b_1\ge-1/2\) gives
\[
  z_1=1+b_1+\frac12+1\ge2.
\]
Therefore the worst-cost row satisfies
\[
  z_1+z_2+2\ge2+2+2=6.
\]
The affine rule
\[
  b(v)=\left(-\frac{v_1}{2},\frac12\right)
\]
has worst cost at most \(6\), with cost exactly \(6\) at \((+1,+1)\). Hence
\[
  V_{\mathrm{ADR}}=6>5=V_{\mathrm{ARO}}.
\]
This is the full-rank shear failure: \(B\) is invertible and unimodular, yet affine exactness fails.

### 3.4 What the diagonal contrast does not show

Replacing \(B\) by \(I_2\) while keeping **all** other data unchanged does not produce a feasible positive contrast. With \(B=I_2\),
\[
  z_1=a_1+b_1+v_1.
\]
At any state with \(v_1=-1\), the largest possible value is
\[
  z_1\le\frac12+\frac12-1=0,
\]
so the required row \(1\le z_1\) is impossible. The positive diagonal contrast in the exact checker is therefore a different instance: it uses a different diagonal recourse matrix (`diag(2,1)`), hence different effective control reachability/bounds, and it must not be cited as success on the same data.

For a success statement on the **same** shear data, restrict the observation set to the diagonal segment
\[
  v=(t,t),\qquad -1\le t\le1,
\]
while the suffix disturbance remains the full box. For any feasible level of the segment problem, interpolate its two endpoint blocks with the same first action. Since the tightened constraints and cost are linear in the block, this gives an affine witness at that level, irrespective of whether the displayed square witness is optimal on the segment. For example, interpolating
\[
  b(-1,-1)=\left(\frac12,\frac12\right),\qquad
  b(+1,+1)=\left(-\frac12,0\right)
\]
gives the affine segment rule
\[
  b_1(t)=-\frac t2,\qquad b_2(t)=\frac{1-t}{4}.
\]
The structural point is affinity on a one-dimensional segment, not a new numerical optimum for that restricted problem.

Returning to the original square, a piecewise-affine lift can reproduce the finite vertex interpolation by splitting the square along \(v_1=v_2\). The missing interaction is supplied by the single feature
\[
  \phi_{\mathrm{diag}}(v)=|v_1-v_2|.
\]
On each triangle of the fixed diagonal triangulation, affine interpolation of the vertex controls is exact; globally this is a continuous piecewise-affine rule representable with the diagonal hinge. This is the positive counterpart to the separable-lifting failure documented in the O2 checker.

### 3.5 Literal four-taxonomy table

| Taxonomy term | Definition used in this project | Typical example | Non-implication |
|---|---|---|---|
| `exact_reformulation` | At each objective level, translate feasible policies in both directions while preserving the observations available at each decision. | Finite vertex-LP epigraph equality for fixed recourse. | A finite LP reformulation does not imply that its solution is an affine policy. |
| `policy_class_exactness` | Under stated assumptions, restricting the policy class preserves the optimal value or the full epigraph. Specify which equality is proved. | ADR exactness on a simplex, or diagonal-hinge exactness on the square. | Agreement on a sample or existence of a feasible affine policy does not prove optimality. |
| `ldr_sparsity` | Within the specified class of linear decision rules (LDR), an optimizer exists with a stated bound on the number of nonzero coefficients. | A support bound for an optimal LDR under a stated uncertainty geometry. | A sparse optimal LDR need not be optimal among all causal policies. |
| `feasibility_and_stability` | Establish causal feasibility and specify the perturbations, neighbourhood and margin over which it persists. | A causal affine gluing certificate with explicit margins. | Local feasibility is neither global feasibility nor equality of optimal values. |

These are labels for claim types, not a hierarchy of strength. An `exact_reformulation` theorem does not imply `policy_class_exactness` for ADR; a `policy_class_exactness` result on a simplex does not imply it on a square; an `ldr_sparsity` theorem is internal to the LDR class; and a `feasibility_and_stability` theorem is not a stability theorem for the optimal value unless those additional terms are proved.

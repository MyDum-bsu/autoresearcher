# D-56: projecting the suffix before robustifying the prefix

## Problem and predictions

One exact closure at time `r`. A prefix block is committed before any disturbance. Only the state is read; one suffix block is then committed for all future noises. Minimize a signed terminal linear cost subject to hard terminal linear inequalities. Controls and noises belong to nonempty bounded boxes, with independent prefix/suffix noises. Matrices can be singular, rectangular, and different for control and noise. No stability or affine-policy hypothesis. Prediction: the circuit-envelope LP below agrees **at every level**, including infeasible levels, with the corner LP. Dropping its hard-domain rows need not agree. Checking only unit multipliers need not agree even when every single row is feasible. Check these predictions with `domains/ogu_aro/tests/test_zonotope_envelope.py`, not just T1–T7.

## The finite circuit-envelope theorem (real data)

Write `N=r+q`. Propagate **all** columns to terminal time: column block `t` of the chronological map is `A^(N-1-t) B` or `A^(N-1-t) E`, times the corresponding box half-width. In particular the closure-time image `D_r W^r` must be multiplied by `A^q` before it can be combined with suffix images. Translate box centers into `p0`. The terminal state is

```
p(a) + k + G u + f,   p(a)=p0+P a,
a ∈ [-1,1]^h,   k ∈ K,   u ∈ [-1,1]^g,   f ∈ F.
```

Here `h=rm, g=qm`, `K,F` are centered zonotopes, and `S=G[-1,1]^g`. The observed state determines `p(a)+k` (including known offsets). Receiving that propagated statistic rather than the entire closure state loses nothing **for this terminal problem**: the feasible suffix fiber depends only on this statistic. No inverse of `A`, `B`, `E`, or of the observation map is used.

Stack the two signs of each hard row and the cost row in `R` (`l=2 rows(H)+1`). Let `b=(gmax,-gmin,0)` with matching row order and `e` be one on the cost row and zero elsewhere. Define `v_i=h_F(R_i)` with `h_Z(y)=Σ_j |y·Z_j|` for a centered generator matrix. For normalized nonnegative multipliers `λ` (sum one), put

```
t = Rᵀλ,       s = e·λ,
β(λ) = λ·(v-b) + h_K(t) - h_S(t).
```

Cut the probability simplex by the `g` hyperplanes `(RG_j)·λ=0`. Let `Λ` comprise vertices of **all** closed sign cells, with duplicates removed. Zero columns make no cut. Then for each `(a,η)` with `a` in its box,

> A causal Borel suffix policy feasible at cost level `η` exists **iff**
> `t·p(a)+β(λ) ≤ s η` for every `λ∈Λ`.

Thus `s=0` cuts out the exact admissible domain of the prefix, not a cost slope. On that domain the pointwise optimum is the maximum of the affines `(t·p+β)/s` with `s>0`. There is at least the cost-row unit multiplier. Minimize this envelope over the prefix box. This is epigraph equality, not an optimal-affine-policy claim. For the planar slab/reward case take hard rows `±e₁`, cost `−e₂`: a mixed positive-cost normal balances a slab multiplier against the cost multiplier where it annihilates a suffix generator; the cost unit is the horizontal cap. These give the slopes in `eq:projection` in reward units. Opposite hard rows can also generate a pure compatibility cut (e.g. the tightened slab must not be empty).

**Proof.** At a known propagated state `x=p+k`, eliminate the still unknown `f` separately from each row. Simultaneous feasibility means `Rx+v-b-eη ∈ -RG[-1,1]^g - ℝ⁺ˡ`. This is a closed convex polyhedron (compact summand plus a closed cone). If the inclusion fails, strict separation gives a normal with finite upper support, necessarily nonnegative because of the negative orthant. Conversely all its support inequalities imply inclusion. Normalizing the normal gives precisely `λ·(Rx+v-b-eη) ≤ h_S(Rᵀλ)`. This separation acts on the **joint** recourse rows; individual supports on the control side are not sufficient. The right side is linear on each closed sign cell. Thus testing cell vertices suffices at each `x`. Universal quantifiers over `k` and these vertices commute; maximizing the linear form in `k` gives `h_K(t)` **after**, not before, aggregating the rows. This proves both directions. Alternatively, after maximizing in `k` the left minus right is convex on each sign cell, so its maximum occurs at a vertex. No partition by prefix or future sign patterns is needed.

**Constructive causal recovery.** Store `a,η`, the fixed coefficient matrix `[RG; I; -I]`, and an ordering of its nonsingular `g`-row bases. At closure compute the right-hand side `[b+eη-v-Rx;1;1]`, and return the solution of the **first feasible** basis, in chronological control coordinates. A nonempty bounded polytope has a vertex, including in lower affine dimension; its active normals span `ℝ^g` because otherwise one can move both ways a little. Basis feasibility is a polyhedral test and tie-breaking yields a finite Borel partition. Scale the coordinates back to physical controls. Equivalently solve the same small bounded feasibility LP online with a fixed lexicographic selector. This construction requires neither the realizing prefix noise nor future noise. The basis method is constructive, not a claim of cheap basis enumeration.

**Two-sided certificate.** Encode the envelope and prefix box as `M z ≤ d` for free `z=(a,η)`, with objective `c₀·z=η`. Supply a primal point and `y≥0` with `Mᵀy=−c₀`. Then `L=−d·y ≤ V* ≤ J(a,policy) ≤ η=U`. All are rational checks on rational data: the upper side must check the *complete* generated family; the lower needs only its nonzero rows. Exact equality requires `U−L=0`. If the hard domain is empty report infeasibility, not a finite interval. If nonempty the bounded prefix box and finite envelope ensure attainment; LP duality gives a matching multiplier. See `domains/ogu_aro/program_b/zonotope_envelope.py` for independent exact primal/dual solves and a closure-time action, and the dimensional tests for comparison against an explicitly nonanticipative vertex LP.

**Count.** Let `ρ=rank(RG)`. A cell vertex with exactly `j` positive entries lies in the relative interior of a `(j−1)`-dimensional simplex face. Its zero cut forms restricted to the face tangent must span the tangent dual, so `j−1≤ρ`; choose `j−1` linearly independent such cuts there. Together with normalization they specify at most one vertex. Conversely any positive solution from an invertible subsystem of this form is a vertex of the induced subdivision (choose the signs by evaluation). Thus the number of candidate square systems, before singularity/positivity checks, is at most

```
C = Σ_{j=1}^{min(l,ρ+1)} binom(l,j) binom(g,j−1).
```

`ρ≤min(l,n,g)`; `|Λ|≤C`. Small normal systems suffice: arithmetic cost at most `O(C(l+n+g)^3 + |Λ| n (h+rp+qp+g+l))` using dense elimination/dots, plus constructing the propagated maps and solving one LP with `h+1` variables and `2h+|Λ|` rows. This is an arithmetic count, not bit or strongly-polynomial complexity; redundant slopes need not define facets. It is polynomial in `g,l` for fixed `ρ`, and the **number** of envelope rows does not depend on the number of prefix disturbance columns. The support-evaluation cost does. F4 instead uses one `g`-vector of recourse per prefix corner (`2^(rp)`) or true image vertex. True image vertices are not always exponential: in fixed positive dimension `n`, a zonotope with `b` generators has polynomially many for fixed `n` (its normal fan refines by `b` central hyperplanes). The cube with independent columns has `2^b` true vertices when `n=b`. A few coupled terminal rows in a growing-dimensional problem can therefore favor this envelope; a large `ρ` may make it worse than F4. This is not output-sensitive in the number of *irredundant* facets and does not claim universal speedup over vertex reduction or prior polyhedral projection algorithms.

**Limits.** Shared budgets across the closure require conditional future sets; marginal support tightening then need not be exact (correlated scalar cancellation versus two independent marginals). A coarse observation that merges distinct propagated states requires intersection over the whole fiber. With nonconvex suffix controls separation generally returns only a convex-hull relaxation. With nonpolyhedral action sets finite slopes need not exist (the unit disk needs infinitely many supporting directions). The theorem is sufficient under its stated structural class; it is not a necessary characterization of all uncertainty models admitting any finite envelope. Within the class the displayed inequalities are necessary and sufficient.

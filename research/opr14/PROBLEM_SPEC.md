# OPR-14 · Frozen question and falsification plan

Version 1, 12 December 2026. Local candidate. Scope follows Goerigk, Henke and
Wulf (GHW), [arXiv:2602.16465v1](https://arxiv.org/pdf/2602.16465v1),
physical pp. 2–5, 12–14 and 24. PDF SHA-256
3711684a3c303b1d00e860ecaf6715a80b60f7aa8888c1190f0f1eb93328283f.
The starting conjectures are H, P and A in §1 of the 12 December thinktank
feasibility matrix. The earlier tests there are pilots.

## Game and encoding

There are $n\ge1$ indexed items partitioned into nonempty groups
$G_1,\ldots,G_m$. Group $j$ has integral quota $1\le p_j\le |G_j|$.
Items may have identical data. Costs $C_i,c_i,D_i$ and budget $\Gamma$ are
nonnegative rationals encoded in binary. The budget can be capped at $n$.
Define
\[
 \mathcal D=\{\delta\in[0,1]^n:\textstyle\sum_i\delta_i\le\Gamma\},\quad
 \mathcal X=\{S\subseteq[n]: |S\cap G_j|\le p_j\ \forall j\},\quad
 \mathcal Y(S)=\{T\subseteq[n]\setminus S:
        |T\cap G_j|=p_j-|S\cap G_j|\ \forall j\}.
\]
Choose a deterministic early set $S$. Nature observes $S$ and sets **one
continuous relative** deviation vector across all groups. After observing the
entire realized price vector $c+D\delta$, choose the binary completion $T$.
Equal observations admit the same tie-breaking by index. The minimization
objective and rational decision threshold are
\[
 J(S)=\sum_{i\in S} C_i+
       \max_{\delta\in\mathcal D}\min_{T\in\mathcal Y(S)}
                      \sum_{i\in T}(c_i+D_i\delta_i),
 \qquad V=\min_{S\in\mathcal X}J(S),\qquad V\le B .
\]
No swaps, first-stage surcharges, precommitted completion, per-group budgets,
absolute deviation budget or discrete attacks. Fractional late vectors are
comparison certificates only. The equivalent optimization in GHW p. 5
(2MRS-C) has the same $S$, one price $\theta\ge0$ and
$y_i\in[0,1]$ vanishing on $S$ with group sums $p_j-|S\cap G_j|$. Its cost is
\[
 F=\sum_{i\in S} C_i+\Gamma\theta+
    \sum_i[c_i y_i+\max(0,D_i y_i-\theta)] .
\]
The required inequalities are $V\le J(S)\le F$. Exact algorithms must attain
$V$. Approximation must produce a feasible policy with $J(S)\le(1+\epsilon)V$
for rational $0<\epsilon\le1$, including equality at $V=0$.

## Predictions before new runs

* **H.** For every fixed rational $g>0$ at $\Gamma=g$, one group, variable
  quota and a single common integer $C_i=C$, the decision problem is strongly
  NP-complete even for integer $c_i,B\ge0$ and integer $D_i>0$. At $g=0$ the
  nominal problem is easy. Test the X3C modular encoding (H1) with independent
  correction multiplicities. For the anchor construction (H2), test **all**
  legal early choices for equality at $B$ exactly when no anchor or forced
  item is early and the ordinary residual weight is $W$. Predict strict
  excess for all other choices, including negative residual ordinary quota.
* **P.** With $P=\max_j p_j$ fixed, polynomial time in binary input length
  suffices for (2MRS-C), with unbounded group count and shared input budget.
  Predict that segment endpoints and prefix crossings suffice without
  intersections between different early sets. This is an XP claim.
* **A.** Arbitrary quotas admit an FPTAS. Predict $V\le U\le nV$ for the
  cheapest static per-item upper bound in the matrix. Round the common price
  charge and individual costs up, retain exact masses, then reconstruct the
  policy. The bucket upper bound itself should meet the ratio. Seek gaps to an
  integer threshold smaller than inverse-polynomial accuracy. A is additional
  to the three issues in GHW §7. H addresses both fixed budgets and
  pseudopolynomial time.

## Stress floors and kill conditions

1. Replay the repository Graveyard and T1–T7 in normal and optimized Python.
   They calibrate the checks on chronology and exact arithmetic.
2. H1 covers at least 60 families including repetitions, isolated elements,
   empty triple lists, prime conflicts and explicit YES fillings. H2 includes
   every multiset of lengths 1 through 3 over $d\in\{2,3,6\}$ and
   $h\in\{1,2\}$, $W=0,\ldots,m'$ ($m'$ ordinary items), at budgets
   $1/17,1,18/17,3/2,2$. This gives
   $5(6\cdot2+21\cdot3+56\cdot4)=1495$ instances before extra cases.
3. P and A face an independent exact game oracle on at least 512 seeded
   random and adversarial instances combined, including fractional budgets,
   ties, zero costs, zero optima, extreme scales, full quotas and multiple
   groups. Check every returned early set, the realized cheapest completion,
   and the fractional cost certificate. Use independent completion LP or
   MILP diagnostics on moderate coefficients. No floating tolerance decides
   an equality claim. Require zero exact residual for P and a nonnegative
   residual at most $\epsilon V$ for A.
4. A single exact mismatch freezes its parent. Preserve the smallest found
   witness and its checker in GRAVEYARD.md. Report numerical disagreements
   separately. A proof also fails on a changed information pattern, a
   nonpolynomial unary output in H, or nonpolynomial bit growth in P or A.
   An earlier matching theorem defeats priority independently of correctness.

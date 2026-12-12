# Two-stage selection under a continuous relative budget

**Fixed-budget hardness, exact optimization for bounded quotas and a fully polynomial approximation scheme**

OPR-14 · Technical note · 12 December 2026 · Local research draft

## Abstract

A buyer chooses some items at known prices, observes all perturbed second
prices, and completes each group quota with distinct items. Nature can spend
one continuous budget on relative price increases across all groups. For
every fixed positive rational budget, even one group and a common first
price give a strongly NP-complete threshold problem with integer data. We
encode exact cover by independent unit fractions, then enforce equality by
two feasible adverse price vectors. For bounded group quotas, a union of
local prefix events gives an exact polynomial algorithm. For unrestricted
quotas, a cost-indexed dynamic program preserves fractional masses exactly
and gives a fully polynomial approximation scheme (FPTAS) for binary
adaptive policies. We prove that the worst possible ratio between the
binary optimum and the fractional first-stage LP at size $n$ equals
$1/[1-(1-1/n)^n]$. The LP supplies a single scale for an FPTAS using
$O(n^2/\epsilon^2)$ unit-cost operations on exact rationals. The operation
count is independent of the bit lengths of the costs and budget.
We derive sharp worst-case ratios for both
implemented schemes as functions of the tolerance. Two families of integer
instances exhibit superpolynomially small gaps, including a gap between distinct
first decisions. Lean 4 proofs cover the explicit reduction for every
valid code, finite search, the threshold policy bound, integer attainment
of the LP gap and approximation inequalities. The complexity analysis
and the correspondence with Python are paper arguments.

## 1. Model and results

Let $G_1,\ldots,G_m$ partition $n\ge1$ indexed items, $n_j=|G_j|$ and
$1\le p_j\le n_j$ be integers. Delete zero-quota groups if present. Such
items can always receive zero deviation. Identical items retain different
indices. First prices $C_i$, second nominal prices $c_i$, widths $D_i$ and
budget $\Gamma$ are nonnegative binary-encoded rationals. Write

$$
\begin{aligned}
 {\cal X}&=\{S: |S\cap G_j|\le p_j\ \text{for every }j\},\\
 {\cal D}&=\{\delta\in[0,1]^n:\ \textstyle\sum_i\delta_i\le\Gamma\},\\
 {\cal Y}(S)&=\{T\subseteq[n]\setminus S:
                 |T\cap G_j|=p_j-|S\cap G_j|\ \text{for every }j\}.
\end{aligned}
$$

An early set $S\in{\cal X}$ is irrevocable. Nature sees $S$ and selects
$\delta\in{\cal D}$. The buyer observes the entire price vector
$f=c+D\delta$ (coordinatewise multiplication) before choosing $T$.
Ties can be broken by index. Define

$$
 J(S)=\sum_{i\in S} C_i+
       \max_{\delta\in{\cal D}}\min_{T\in{\cal Y}(S)}
              \sum_{i\in T}(c_i+D_i\delta_i),\qquad
 V=\min_{S\in{\cal X}}J(S).                                      \tag{1}
$$

The decision question is $V\le B$ for a rational threshold $B$. Nature
can waste budget on purchased items. Wasting budget never helps but is
allowed. The game uses one shared **relative** budget, with
$\Gamma$ replaceable by $\min(\Gamma,n)$. There are no exchanges or
first-stage surcharges. The model is the continuous case of Goerigk,
Henke and Wulf [GHW, pp. 2–5](https://arxiv.org/pdf/2602.16465v1#page=2).
Throughout, page references count PDF pages from one. Source identities,
page ranges and full digests are in the source ledger.

**Theorem H.** Fix any rational $g>0$ and set $\Gamma=g$. Deciding (1) is
strongly NP-complete even with one group whose quota $p$ is part of the
input, one common positive integer first price, nonnegative integer nominal prices, strictly positive integer
widths and a nonnegative integer threshold. Consequently a pseudopolynomial
exact algorithm on this subfamily would imply $\mathrm P=\mathrm{NP}$.

**Theorem P.** Put $P=\max_j p_j$. For each fixed $P$, an optimal early
set and a rule for optimal completion can be computed in polynomial time.
The number of groups and the common budget may be part of the input. The
bound is of the form $n^{O(P)}$ times a polynomial in encoding length (XP).

Corollary P′ in §4 also permits large quotas in groups with few distinct
positive widths. Write $d_j$ for their number in group $j$.

**Theorem A.** For arbitrary quotas and rational $0<\epsilon\le1$ there
is an algorithm polynomial in the input length and $1/\epsilon$ that
returns an early set, its binary completion rule and a number $U_A$ with

$$
                  V\le J(S_A)\le U_A\le(1+\epsilon)V.              \tag{2}
$$

The accelerated scheme uses $O(n^2/\epsilon^2)$ arithmetic operations
and $O(n^2/\epsilon)$ working entries. It uses the sharp LP comparison
of Theorem R in §5.4. The basic scheme of §§5.1–5.3 needs no auxiliary
LP and takes $O(nK^2\log(2n))$ operations and $O(nK)$ entries, for
$K=\lceil 2(n+1)/\epsilon\rceil+n+1$.

**Cost model.** We count each exact rational addition, subtraction,
multiplication, division and comparison at unit cost, as well as integer
rounding, gcd, lcm and index operations. Space counts entries. Let $\ell$
bound the bit length of each input cost or budget numerator and denominator,
and let $\ell_\epsilon$ count the bits of both parts of the rational tolerance.
The LP scan and rounding use $O(n\ell)$-bit numbers. For both schemes in A
the bit length per entry or operand is
$O(n\ell+\ell_\epsilon+\log(2n/\epsilon))$. The arithmetic counts at fixed
$\epsilon$ are independent of numerical precision. Sections 4 and 5 give
the separate bit analysis.

**Scope.** [GHW, §7, p. 24](https://arxiv.org/pdf/2602.16465v1#page=24)
asks about pseudopolynomial time, conjectures polynomial solvability for
bounded quotas, and points out the unresolved case of specified budgets
such as one. H addresses the first and third issues. P addresses the second.
A is a further result. The recoverable variants mentioned there remain
outside these statements. If $\Gamma=0$, optimize using the $p_j$ smallest
$\min(C_i,c_i)$ in each group. If $\Gamma\ge n$, replace $c_i$ there by
$c_i+D_i$. These endpoint rules follow from monotonicity in every price.

![Scope of the exact and approximate algorithms. Hardness is a worst-case statement over instances of unbounded size.](paper/fig_phase_map.pdf)

## 2. Why fractional comparison gives binary recourse

For fixed $S$, let $R_j=G_j\setminus S$ and $q_j=p_j-|S\cap G_j|$.
A late vector $y$ is admissible if $0\le y_i\le1$, $y_i=0$ on $S$ and
$\sum_{i\in R_j}y_i=q_j$. Use $[s]_+=\max(0,s)$. For $\theta\ge0$ put

$$
 L_i(y,\theta)=c_i y+[D_i y-\theta]_+,\qquad
 F(S,y,\theta)=\sum_{i\in S}C_i+\Gamma\theta+\sum_i L_i(y_i,\theta).
                                                                    \tag{3}
$$

**Lemma 1 (price formulation).** For every feasible early set,
$J(S)=\min_{y,\theta} F(S,y,\theta)$. The minimum is attained with
$0\le\theta\le D_{\max}=\max_i D_i$. For any feasible certificate the
same rule, taking the $q_j$ cheapest observed remaining items per group,
has cost at most $F$ in every scenario. This is the slack-eliminated
form of [GHW, (2MRS-C), p. 5](https://arxiv.org/pdf/2602.16465v1#page=5).

*Proof.* For fixed prices the sum of the $q_j$ cheapest is at most the
cost of any admissible mass. Subtract a cutoff price between selected
and excluded items. The selected terms are nonpositive and the excluded
terms nonnegative. This proves the inequality by the unit bounds and
equal total mass. The empty and full selections are immediate.
Also, coordinatewise,

$$
              (c_i+D_i\delta_i)y_i
              \le L_i(y_i,\theta)+\theta\delta_i.
$$

Summing gives the claimed upper bound, with $\Gamma\theta$ charged once.

For the reverse inequality, index the finitely many joint completions by
$T$. Let $Z$ be the set of their simultaneous late cost vectors as
$\delta$ varies. It is compact and convex, since each component is affine
and the scenario set is compact and convex. Write
$v=\max_{z\in Z}\min_T z_T$. For any $\eta>0$ the closed upper orthant
$H_\eta=\{w:w_T\ge v+\eta\}$ is disjoint from $Z$. A closest pair
$z_0,w_0$ exists by compactness of $Z$ and coordinatewise projection
onto $H_\eta$. Its nonzero difference $w_0-z_0$ is nonnegative and
positive only where $(w_0)_T=v+\eta$. Normalize the difference to sum
one, obtaining $\lambda$. Differentiating squared distance to $w_0$
along the segment from $z_0$ to any $z\in Z$ gives
$\lambda^\top z\le\lambda^\top z_0\le v+\eta$. Taking a convergent
subsequence of simplex weights as $\eta\downarrow0$ gives a single
$\lambda$ working for all $z$ at bound $v$. The marginals
$y_i=\sum_{T\ni i}\lambda_T$ are admissible. Their linear late cost is
at most $v$ in every scenario.

Finally, for $w_i=D_i y_i\ge0$,

$$
 \max_{\delta\in{\cal D}}\sum_i w_i\delta_i
      =\min_{\theta\ge0}\left(\Gamma\theta+\sum_i[w_i-\theta]_+\right).
                                                                    \tag{4}
$$

The upper inequality follows by splitting off $\theta$. If $\Gamma<n$,
sort $w$ decreasingly, fill the first $\lfloor\Gamma\rfloor$ coordinates,
put the remainder on the next one, and use that next weight as $\theta$.
This attains equality even at a tie or an integral budget. If $\Gamma\ge n$,
use all ones and $\theta=0$. Thus the marginals above have a certificate
at cost at most $J(S)$. The comparison establishes equality and the
price bound. The executable policy consists of $S$ and the cheapest-completion rule. $\square$

Lean proves the minimax step by the saddle-point form of Sion's theorem
in Mathlib and proves (4) by the explicit sorted attack. No independent
budget, randomized executable policy or information beyond prices enters
either argument.

## 3. Hardness with a common first price

The reduction has two parts. The first produces independent items whose
remaining weights must add to an integer. The second realizes this test
with integer prices and two attacks in the original game.

### 3.1. Encoding exact cover by unit fractions

Start with Exact Cover by 3-Sets (X3C), an NP-complete problem
[Gilbert, p. 4](https://www.ias.edu/sites/default/files/math/wam/2011/AGlect2.pdf#page=4).
Write $h\ge3$ for the number of elements, $t$ for the number of indexed
triples and $u=\max(h,t)$. We may take $3\mid h$. Trivial smaller and
nondivisible cases can be decided directly. Repetitions and isolated
elements cause no difficulty.

**Lemma 2 (independent residual items).** In polynomial time we can produce
$m_0$ ordinary items with denominators $d_i\ge2$, flags $h_i\in\{1,2\}$
and an integer $W\in[0,m_0]$ such that exact cover is equivalent to

$$
   \exists R\subseteq O,\qquad
   \{i:h_i=2\}\subseteq R,\qquad
   \sum_{i\in R}(1-1/d_i)=W.                                      \tag{5}
$$

Here $O$ indexes the ordinary items. We have $m_0=3W=O(u^8)$ and
$\max_i d_i=O(u^{13})$.

*Proof.* Choose distinct primes $p_v\in(u,32u^2]$ for the elements.
For existence let $r=16u^2$. The product formula gives
$\binom{2r}{r}\ge2^r$. Counting factors of a prime $p$ in the factorials
gives the exponent
$\sum_{\ell\ge1}(\lfloor2r/p^\ell\rfloor-2\lfloor r/p^\ell\rfloor)$.
Each term is zero or one, so each prime contributes a power at most $2r$.
If at most $2u$ primes were available up to $2r$, the product would be
at most $(32u^2)^{2u}<2^{16u^2}$, using $u\le2^u$ and $5+2u<8u$.
Thus more than $2u$ primes are available, enough even after excluding
integers up to $u$. Trial division on this polynomial range suffices.

For each triple $e$ define
$$
      P_e=\prod_{v\in e}p_v,\qquad T_e=\sum_{v\in e}P_e/p_v .
$$
Modulo $p_v$ for $v\in e$, exactly the term $P_e/p_v$ is nonzero.
Hence $T_e$ is a unit modulo $P_e$. Let $b_e$ be its least positive
inverse. Among $b_e+sP_e$ for $0\le s\le h$, every outside prime excludes
at most one representative, since the step is invertible and $h<p_v$.
No inside prime divides a representative. Take a surviving $k_e$ and put
$a_e=(k_eT_e-1)/P_e$. Then $0\le a_e<k_e\le(h+1)P_e$ since
$\sum_{v\in e}1/p_v<1$. In particular,

$$
                \frac1{k_eP_e}+\frac{a_e}{k_e}
                    =\sum_{v\in e}\frac1{p_v}.                     \tag{6}
$$

Make $p_v-1$ forced copies of denominator $p_v$ for every $v$.
For each triple make one optional marker of denominator $k_eP_e$ and
$a_e$ optional corrections of denominator $k_e$. When $a_e>0$, $k_e>1$.
Let $W$ count all items so far and add $2W$ optional fillers of denominator
two. Every copy is a separate item. Forced means $h_i=2$ and optional
means $h_i=1$.

Given a cover, select the forced items, the cover markers and their
corrections. Their reciprocal sum is
$\sum_v(1-1/p_v)+\sum_v1/p_v=h$ by (6). Their weight in (5) is an
integer between zero and $W$. Select twice its shortfall in fillers.

Conversely, (5) makes the selected reciprocal sum integral. Let $Q_*$
be the LCM of all denominators, used only in this proof. Each $p_v$
occurs to exponent exactly one in $Q_*$ by construction. Multiply the
integrality identity by $Q_*$ and reduce modulo $p_v$. A forced copy
for $v$ contributes $Q_*/p_v$. Each selected incident marker contributes
the same residue since
$k_e(P_e/p_v)\equiv k_e T_e\equiv1\pmod{p_v}$. All other terms vanish,
including **every** correction copy, regardless of which markers are in
$R$. Cancel the unit $Q_*/p_v$. If $s_v$ incident markers are selected,
$p_v-1+s_v\equiv0\pmod{p_v}$. As $0\le s_v\le t<p_v$, this forces
$s_v=1$. The markers give an exact cover.

Finally $P_e=O(u^6)$, $k_e=O(u^7)$, $k_eP_e=O(u^{13})$, and
$W=\sum_v(p_v-1)+\sum_e(1+a_e)=O(u^8)$. All copies can be written out
in unary polynomial size. Neither $Q_*$ nor a coupled purchase constraint
is present in the output. $\square$

### 3.2. Turning equality into a worst-case price test

**Lemma 3 (anchor equivalence).** Let $O$ be any nonempty set of $m_0$
ordinary items as in (5), with $0\le W\le m_0$. Fix positive integers
$a,b$ with $g=a/b$ and put
$$
 J_0=\lceil g\rceil,\quad M=4m_0b,\quad
 L=M+2\max_i d_i+2,\quad C=L-1,\quad P_0=m_0-W .
$$
Make one group with these ordinary items and $J_0$ additional items
called anchors. Give all items first price $C$. Set
$$
\begin{array}{c|cc}
 & c_i & D_i\\ \hline
 \text{ordinary} & L-h_i d_i & M d_i\\
 \text{anchor} & 0 & M
\end{array}
\qquad
\begin{aligned}
 p&=P_0+J_0,\\
 \Gamma&=g,\\
 B&=Mg+LP_0-\sum_{i\in O} h_i.
\end{aligned}                                                       \tag{7}
$$
The threshold is attainable exactly when (5) holds. Moreover every
legal first decision costs at least $B$ in the worst case, with equality
exactly when it buys no anchor or forced item and its remaining ordinary
set solves (5).

*Proof.* We have $1\le p\le m_0+J_0$, $Mg=4m_0a$, $B\ge2m_0$ and
$L-h_i d_i\ge M+2$. All integer and sign requirements hold.

Let $S\subseteq O$ be the ordinary early set, $s=|S|$, and let $q$ count
early anchors. Define
$$
 R=O\setminus S,\quad r_i=1/d_i,\quad k=P_0-s,\quad
 z=\sum_{i\in S}(h_i-1).
$$
The number $k$ may be negative. For each $\eta\in\{-1,1\}$ charge
$\delta_i=(h_i+\eta r_i)/M$ on $R$ and zero on $S$. Put
$$
                  u=\frac{Mg-\sum_{i\in R}(h_i+\eta r_i)}{J_0}
$$
and charge $u/M$ on **every** anchor, including purchased ones. The
ordinary numerators lie in $[0,3]$, $M\ge4$ and $Mg\ge4m_0$.
Since $g\le J_0$, we have $0\le u\le M$. The total spend is exactly $g$.
Remaining ordinary items now all cost $L+\eta$ and anchors cost $u$.

Any response with $t$ ordinary items and $v$ anchors satisfies
$s+q+t+v=P_0+J_0$. Its cost minus $B$ is exactly
$$
 z+\eta\left(k-\sum_{i\in R}r_i\right)
      +q(C-u)+(J_0-q-v)(L+\eta-u).                                 \tag{8}
$$
This follows by substituting $J_0u=Mg-\sum_{i\in R}(h_i+\eta r_i)$
and eliminating $t$. Both last coefficients are strictly positive and
$J_0-q-v\ge0$. Choose the sign making the second term nonnegative.
Thus every early choice has worst cost at least $B$. To have cost at
most $B$ requires $q=z=0$ and $k=\sum_R r_i$. These conditions exclude
early forced purchases and imply $|R|-\sum_R r_i=W$. Equation (8)
also covers the case $k<0$ without interpreting it as a cardinality.

Conversely, let $R$ solve (5) and buy $S=O\setminus R$ early.
Then $k=\sum_R r_i$ is a nonnegative integer, so $s\le P_0$.
Use all anchors and masses $r_i$ on $R$ as a comparator. The early
plus nominal cost is $LP_0-\sum_O h_i$ since $h_i=1$ on $S$.
Every positive late exposure $D_i y_i$ equals $M$, hence the extra
bill is at most $Mg$. The cheapest binary completion after each
observation costs no more by Lemma 1. This proves equality. $\square$

**Completion of H.** Combining the two lemmas gives a many-one reduction.
For fixed $a,b$, $J_0$ is constant, $M=O(u^8)$, $L=O(u^{13})$ and both
$B$ and the largest width are $O(u^{21})$. Finding inverse representatives,
testing coprimality and writing every item are polynomial even with unary
output. The choice of distinct primes also gives $m_0\ge u$ because a
single element has $p_v-1\ge u$ copies. Thus the numerical bounds are
polynomial even in the number of output items. This proves strong
NP-hardness. For membership, guess the early set and verify its best
certificate by the fixed-set scan in §4. Its arithmetic and bit bounds
are polynomial even without a quota cap when the early sets are supplied.
Equivalently one can include the attained rational price and late vector
in the witness. Together these arguments prove H. $\square$

The reduction sharpens the knapsack hardness of
[GHW, Theorem 8, pp. 14–20](https://arxiv.org/pdf/2602.16465v1#page=14).

## 4. Exact search by local price events

Fix a group and an allowed early subset $S_j\subseteq G_j$.
Write $q=p_j-|S_j|$ and $R=G_j\setminus S_j$. At price $\theta$ put
$$
 u_i(\theta)=
 \begin{cases}
 1 & D_i=0,\\
 \min(1,\theta/D_i) & D_i>0.
 \end{cases}
$$
Make two segments per $i\in R$ with lengths $u_i,1-u_i$ and unit
prices $c_i,c_i+D_i$, respectively. Sort in nondecreasing price,
using the cheaper segment of each item first in a tie. The order
is independent of $\theta$.

**Lemma 4 (segment filling).** Filling the first $q$ units of this list,
allowing a fractional last segment, minimizes the late part of (3).
Lengths sum to $|R|$. In any interval between consecutive widths, its
cost is affine except possibly where a prefix length hits $q$ with
nonzero slope.

*Proof.* A mass $y$ splits as $\min(y,u_i)$ and $y-\min(y,u_i)$.
The charge of these two amounts equals $L_i(y,\theta)$. Conversely,
combining any feasible two amounts and moving as much as possible to
the cheaper segment never increases cost. In a sorted list any positive
mass on a later segment can be shifted to an earlier unfilled one until
one is exhausted, without increasing cost. This proves greedy optimality.
For the second assertion let $H_\ell$ be the length through position
$\ell$, with $H_0=0$. The amount taken at position $\ell$ is
$\min(q,H_\ell)-\min(q,H_{\ell-1})$. Within a width interval the
$H_\ell$ are affine. Constant prefixes equal to $q$ need no new event.
The expression is affine on the closed intervals cut out by the
remaining roots, including endpoints by continuity. $\square$

The splitting and fixed-choice analysis use the structure in
[GHW, pp. 12–14, Lemmas 6–7](https://arxiv.org/pdf/2602.16465v1#page=12).
The following step avoids a Cartesian product of early choices.

**Algorithm P.** Generate the local lists for all $|S_j|\le p_j$.
Take the union of zero, all widths, and the strict interior prefix
crossings from each list. At each price in the union, minimize the
early plus greedy cost in each group independently. Add $\Gamma\theta$
once. Return the best price, choices and masses, and implement the
cheapest-completion rule.

**Proof of P.** Start from any certificate and restrict to
$[0,D_{\max}]$ by Lemma 1. Freeze its early choices and optimize the
late fills. On every interval of the common event partition the
resulting objective is affine by Lemma 4. One endpoint has cost no
greater than at the starting price. Reoptimizing the early choices
at that endpoint can only improve it. The finitely many computed
certificates are feasible, so the best value equals $V$. This reasoning
never requires finding intersections between different early choices.
It covers coincident widths, $D_{\max}=0$, $q=0$, empty residual sets,
and optima attained on a whole interval.

For the complexity let
$$
      N_j=\sum_{s=0}^{p_j}\binom{n_j}{s},\qquad
      H=\sum_j n_j N_j.
$$
In any prefix an item contributes $0$, $u_i$ or $1$. Thus each prefix
is nondecreasing globally and has at most one strict interior crossing
of $q$. A plateau can start or end at a width, already in the set.
There are $O(H)$ distinct candidates. The implementation generates roots
on the local width intervals by linear interpolation. It stops a prefix
scan when the left endpoint already reaches $q$, as no longer prefix
can cross strictly there. Sorting and rescanning each list for its widths
takes $O(n_j^2)$ operations per choice. At each candidate all fills
take $O(H)$ operations including reconstruction. Sorting and merging
the candidate list is covered by $O(H^2)$. Hence
$$
                  O\!\left(H^2+\sum_j n_j^2N_j\right)               \tag{9}
$$
arithmetic operations suffice. For fixed $P$, $N_j\le(P+1)n_j^P$.
For a supplied early set there is just one local list per group, which
gives $H=n$. The bound in (9) also covers the direct single-list
verification used for membership in NP.

For bit complexity, write $\operatorname{num}$ and $\operatorname{den}$
for the reduced numerator and positive denominator. Between widths every
prefix is an integer plus $\theta$ times a sum of at most $n_j$ reciprocal
positive widths. Clearing with $P_D=\prod_{D_i>0}\operatorname{num}(D_i)$
gives $O(n\ell)$ bits for these coefficients and hence for each crossing.
At a fixed candidate $\theta$, $Q=\operatorname{den}(\theta)P_D$ clears
all segment lengths, prefix sums and fill amounts. Multiplying $Q$ by
the product of all input price, width and budget denominators clears
the entire objective. Its terms sum to at most $O(n)$ times the largest
price plus the shared charge. Thus numerators and denominators use
$O(n\ell)$ bits, also for the constant number of products and differences
in each interpolation. Each trial starts from the input. This proves
the polynomial claim in the binary model. $\square$

Lean uses the slightly larger grid obtained by dividing at every global
width before taking roots. It proves a binomial bound per group, at most
$2n_j$ roots per option on a cell, at most $(n+1)^2$ possible pairs of
adjacent or equal endpoints, and optimality of a winner. The sharper
global monotonicity count in (9) is for the Python implementation.

### 4.1. A complementary bound using the number of widths

**Corollary P′ (local choice of parameter).** Let $d_j$ be the number
of distinct positive widths in group $j$. There is also an exact algorithm
using $n^{O(1+\rho)}$ arithmetic operations, where
$\rho=\max_j\min(p_j,d_j)$. In particular a fixed number of widths per
group suffices even for unrestricted quotas. There is no requirement that
the groups choose the same parameter or use the same widths.

*Proof.* Consider the finite slope set
$$
    {\cal R}_j=\left\{\sum_{i\in I}1/D_i:
                         I\subseteq\{i\in G_j:D_i>0\}\right\}.
$$
If width $w$ occurs $m_w$ times then its contribution is determined by a
count from zero through $m_w$. Hence $R_j^*=|{\cal R}_j|$ is at most
$\prod_{w>0}(m_w+1)\le(n_j+1)^{d_j}$, where the product is over distinct
positive widths in the group. Starting with zero, update the current set
by union with its translate by $1/D_i$ for each positive width item.

On a width interval every prefix length of Lemma 4 is an integer plus
$\theta s$ for $s\in{\cal R}_j$. A strict interior crossing must therefore
occur at $a/s$ with $s>0$ and $1\le a\le p_j$ an integer. Add these
candidates to zero and the widths. When processing widths in decreasing
order, it suffices to emit $a/s<w$ when $s$ first appears at width $w$.
Indeed all terms contributing to the slope of an interior crossing
have width strictly above that crossing. The first appearance of their
sum is at least as early as processing the smallest such width. There
are at most $1+d_j+p_j R_j^*$ candidate prices for this group.

At a trial price, fix an optimal early set for the group and use the
sorted fill of Lemma 4. At most one segment ends strictly inside its
available length. Consequently, except possibly for one late item, each
item is unused, bought early, given late mass $u_i$ or given late mass
one. Enumerate an exceptional late item or no exception. For the other
items update a table keyed by **exact total mass**, retaining the
smallest local cost and a realizing assignment for each mass. Start
with zero mass at zero cost. The four transitions use increments
$(0,0),(1,C_i),(u_i,c_i u_i),(1,L_i(1,\theta))$. Discard masses
above $p_j$. At each final entry the remaining mass must be in $[0,1]$
if an exception is present. Charge (3) for this exact remainder on that
item. With no exception, require zero remainder. Every returned assignment
is feasible. The optimal sorted fill was among the possibilities, and
discarding a costlier partial assignment of equal mass cannot affect the
future transitions. When all segment lengths are integral, integrality
of the quota forces the last fill to be integral too. In this case the
code skips all exceptional items.

Each key has form $b+\theta s$, with $0\le b\le p_j$ integral and
$s\in{\cal R}_j$. Thus at most $(p_j+1)R_j^*$ keys occur per row.
There are at most $n_j+1$ exception choices and $n_j$ rows per choice.
Even a linear lookup per entry is polynomial in these bounds. The bit
argument of §4 applies to each slope and trial. For the table we can
clear mass denominators with the LCM of the $u_i$ denominators and price
denominators with the LCM of the input and trial price denominators.
Their product clears all charges, including that of the exception.

Use the algorithm of P if $p_j\le d_j$ and this procedure otherwise.
Take the union of the local price lists, and at each trial evaluate
every group with its chosen algorithm. As in P, the union contains an
optimal price. Both the number of prices and the local work have the
claimed bound. The pure slope method also works if the number of
distinct reciprocal subset sums per group is polynomial despite many
widths. $\square$

The exception is needed. With three items of common first price nine,
nominal zero, widths $(1,3,3)$, quota two and budget $5/2$, the unique
best price is one. The optimal late mass $(1,2/3,1/3)$ costs $7/2$,
matching the attack $(1/2,1,1)$. Forcing every late mass to be an endpoint
misses this value. This rejected shortcut is O14-C7 in `GRAVEYARD.md`.

## 5. An FPTAS that keeps demand exact

The variable to discretize is the common monetary charge
$\Gamma\theta$. Discretizing the price itself by a fixed absolute step
can give unbounded relative error when the optimum is small. Rounding
late masses can destroy an exact quota. We instead give each item a
monetary allowance and maximize the mass affordable under that allowance.

### 5.1. An initial scale including zero optima

Let $\lambda=\min(1,\Gamma)$, $w_i=\min(C_i,c_i+\lambda D_i)$ and let
$U$ be the sum of the $p_j$ smallest $w_i$ in each group. On a selected
item use the cheaper stage, breaking ties early.

**Lemma 5 (static estimate).** The initial choice has a certificate costing at most $U$,
and $V\le U\le nV$.

*Proof.* Give each selected late item mass one. If $\Gamma\ge1$ use
$\theta=0$. Otherwise use the largest selected late width, or zero if
there is none. Then $\Gamma\theta$ is at most the sum of the individual
late surcharges allowed in $U$, and all late excess terms vanish in this
second case. This proves the upper certificate.

For the lower estimate use the feasible scenario with every
$\delta_i=\min(1,\Gamma/n)$. At this scenario the cost of every purchase
in either stage is at least $w_i/n$, since
$n\min(1,\Gamma/n)\ge\lambda$ and all costs are nonnegative. Every
policy purchases $p_j$ items per group. Thus $J(S)\ge U/n$ for all $S$.
At $\Gamma=0$ the initial choice is nominally optimal. If $U=0$ it is
also optimal, and $V=0$ forces $U=0$. $\square$

### 5.2. The dynamic program

Handle both zero cases as above. For each $j=0,\ldots,\lceil\log_2 n\rceil$
use the guess $G=U/2^j$ and compute
$$
   \tau=\frac{\epsilon G}{n+1},\qquad
   K=\left\lceil\frac{2(n+1)}{\epsilon}\right\rceil+n+1.
$$
For every $k=0,\ldots,K$ set $\theta=k\tau/\Gamma$. At this price, paying
$b$ buckets for item $i$ gives a maximum mass
$$
 a_i(b)=
 \begin{cases}
  1,& C_i\le b\tau,\\[2pt]
  \displaystyle\min\left\{1,\frac{b\tau}{c_i},
                           \frac{b\tau+\theta}{c_i+D_i}\right\},
       & C_i>b\tau .
 \end{cases}                                                       \tag{10}
$$
Omit a quotient whose denominator is zero. In the first case take an
early purchase. In the second case the mass is late. Indeed
$L_i(y,\theta)\le b\tau$ is equivalent to
$c_i y\le b\tau$ and $(c_i+D_i)y\le b\tau+\theta$. Thus (10) is attained
and dominates every valid alternative at that monetary cost.

Within each group process the items in any fixed order. For
$0\le b\le K$, compute
$$
        F_0(b)=0,\qquad
        F_i(b)=\max_{0\le l\le b,\ l\in\mathbb Z}
                     \{F_{i-1}(b-l)+a_i(l)\}.                      \tag{11}
$$
The index $i$ here is local. Choose the smallest $b_j$ reaching quota
$p_j$ in the last row for group $j$. Reject a trial if a group fails or
$k+\sum_j b_j>K$. Otherwise record its charged upper bound
$\tau(k+\sum_j b_j)$. Keep the least recorded bound, including the
initial $U$ as a candidate.

**Lemma 6 (attainment and trimming).** Recurrence (11) gives the largest
mass attainable by distributing at most $b$ integral buckets. A row
reaching an integer quota admits an exact-quota certificate at no higher
cost, with binary early purchases.

*Proof.* Induct on the row. For a given split (10) attains the best
contribution of the last item and the previous row attains the best
remainder. Every distribution has such a split, and unused buckets are
permitted already in row zero. Store maximizing indices or recompute
them when backtracking. If early purchases number at least $p_j$, keep
any $p_j$ of them and discard all other purchases. Otherwise retain them
all and truncate the late amounts successively until their sum equals
the integer residual quota. This is possible by the mass test. Early
prices are nonnegative and $L_i$ is nondecreasing in $y$. The charged
bound is therefore valid. Apply Lemma 1 for the binary response. $\square$

**Proof of the ratio in A.** Lemma 5 ensures that some guess satisfies
$G\le V\le2G$. Take an optimal certificate $(S^*,y^*,\theta^*)$ from
Lemma 1. Round the shared charge up to $k\tau$, so
$k=\lceil\Gamma\theta^*/\tau\rceil$. The new price is at least
$\theta^*$, and each late charge can only decrease. Round each of
the $n$ original individual charges up to a multiple of $\tau$.
At those allowances (10) achieves at least the original mass, including
all early purchases. By Lemma 6 the sum of required group buckets
cannot be greater. The charged total is at most
$$
 V+(n+1)\tau = V+\epsilon G\le(1+\epsilon)V,\qquad
 V+(n+1)\tau\le 2G+(n+1)\tau\le K\tau.                              \tag{12}
$$
Nonnegative charges imply that the common and local allocations all
fit the cap. The good trial or an equally good incumbent is retained.
The implementation uses the strict improvement limit
$\min(K,\lceil U_{\rm best}/\tau\rceil-1)$. As groups are processed,
the already spent buckets are deducted. Every omitted trial would
tie or exceed the incumbent or violate the cap. Recomputing a winning
group with just its minimum budget reproduces the applicable entries
of (11). Thus both the pruned and full searches satisfy (2). $\square$

### 5.3. Linear work per row

Direct evaluation takes $O(K^2)$ operations per row and
$O(nK^3\log(2n))$ in total. A useful speedup is possible without
assuming concavity of the row across the early-purchase jump.

**Lemma 7 (affine runs).** At a fixed trial, (11) and one attaining
split per entry can be computed in $O(K)$ arithmetic operations per item.

*Proof.* Before the early threshold, (10) is the lower envelope of at
most three affine functions on integer arguments. Each line is minimal
on an interval, since the comparisons with other lines are linear.
After the threshold the row is constant. On sampling at the integers
there are only a constant number of runs of equal first differences,
including the differences that straddle changes of line or the jump.
Partition the integer indices into disjoint affine runs. Singletons
are allowed. Past the first mass one, larger spends are redundant since
$F_{i-1}$ is nondecreasing.

For a run $l\in[L,R]$ with $a_i(l)=s l+t$, its contribution to entry
$b\ge L$ equals
$$
     s b+t+
     \max_{\max(0,b-R)\le j\le b-L}\{F_{i-1}(j)-s j\}.                \tag{13}
$$
As $b$ increases, maintain the eligible indices in a deque, increasing
by index and decreasing by score. A new index removes trailing scores
no larger than its own because it expires no earlier. Expired leading
indices are discarded. The front is a maximizer. Each index enters
and leaves at most once per run. Maximize over the constant number
of runs, keeping an attaining split. This proves the bound. $\square$

**Bit and time bounds.** The static sum $U$ has $O(n\ell)$ bits by clearing
the input denominators once. A guess shifts by $O(\log(2n))$ bits.
Hence $\tau$ and $\theta=k\tau/\Gamma$ use
$O(\mathcal L)$ bits for $\mathcal L=n\ell+\ell_\epsilon+\log(2n/\epsilon)$.
In each trial the routine `_group_dp` scales masses by the LCM of up to
$3n_j$ denominators, those of $\tau/c_i,\tau/(c_i+D_i),\theta/(c_i+D_i)$
within group $j$. Omit quotients with zero divisor. This LCM divides
$$
  \operatorname{den}(\tau)\operatorname{den}(\theta)
  \prod_{i\in G_j:\ c_i>0}\operatorname{num}(c_i)
  \prod_{i\in G_j:\ c_i+D_i>0}\operatorname{num}(c_i+D_i).
$$
Indeed each quotient denominator divides the denominator of its dividend
times the numerator of its divisor. The two shared denominators therefore
enter this product only once. Each local factor has $O(\ell)$ bits.
The scale has $O(\mathcal L)$ bits and clears (10) for every bucket index.
Every scaled entry lies between zero and $n_j$ times the scale. Signed
deque scores, intercepts and products by indices still use $O(\mathcal L)$ bits.
Trimming preserves the group denominator. Trials never accumulate scales.

Each guess takes $K+1$ trials of $O(nK)$ arithmetic operations. Two rows
suffice for the search and the backtracking choices take $O(nK)$ entries.
This includes initial sorting and proves the basic version of A.

For a conservative bit bound one can charge $O(\mathcal L^2)$ elementary bit
operations per arithmetic operation with schoolbook arithmetic. In a gcd,
long division of $s$ bits by $t\le s$ bits costs $O((s-t+1)t)$. Successive
length drops telescope and two Euclidean steps at least halve the larger
argument. The same quadratic bound thus covers gcd, lcm and reduction of
fractions. This accounts for the cost of exact arithmetic separately from
the number of table updates.

### 5.4. One estimate from a sharp LP bound

A lower bound within a constant factor of $V$ eliminates the search
over scales. Replace each early decision by a real $x_i\ge0$. Require
$y_i\ge0$, $x_i+y_i\le1$ and $\sum_{i\in G_j}(x_i+y_i)=p_j$. Write
$$
 T=\Gamma\theta+\sum_i L_i(y_i,\theta),\qquad
 L_*=\min_{x,y,\theta\ge0}\left\{\sum_i C_i x_i+T\right\},\qquad
 a_n=1-\left(1-\frac1n\right)^n .                                  \tag{14}
$$
Only the early choices have been relaxed. The positive parts can be
represented by linear inequalities.

**Theorem R (sharp LP comparison).** For $n\ge1$,
$$
                       a_n V\le L_*\le V.                            \tag{15}
$$
The integer instance (17) attains the left inequality with equality
at every $n$, with $V=n^{n-1}>0$, a single full quota and $\Gamma=1$.
A feasible binary policy with a price
certificate of cost at most $L_*/a_n$ is computable in $O(n^2)$ arithmetic
operations. In particular $V\le2L_*$.

**Solving (14).** At a fixed price, keep the two segment lengths in §4
and change their prices to
$$
                  \min(C_i,c_i),\qquad \min(C_i,c_i+D_i).
$$
The lengths still use $D_i$, with low before high at a tie. To see why,
first fill $y_i$ units of the original segments and clip the prices. The
cost cannot increase. Another $x_i$ units fit, at marginal cost at most
$C_i$. Conversely, if $C_i\le c_i$ fill both amounts early. If
$c_i+D_i\le C_i$ combine them into late mass, shifting to the cheaper
segment if needed. In the remaining case use the low segment late and
the high segment early. All three reconstructions respect $x_i+y_i\le1$.
Ties may use either attaining reconstruction.

There is just one sorted list per group and every prefix has the
structure of Lemma 4. Freeze these lists and repeat the price scan with
quota $p_j$. A price above $D_{\max}$ can again be lowered to that width.
Equation (9) applies with $H=n$. This computes an attained LP optimum
in $O(n^2)$ unit-cost rational operations on $O(n\ell)$-bit numbers. The
one-item example O14-C10 in the Graveyard explains why the widths
themselves cannot be clipped.

**Rounding at a common threshold.** The inequality $L_*\le V$ follows
from Lemma 1. Take an optimum of (14). In each group refill the early
mass in order of increasing $C_i$, each capacity being $1-y_i$, keeping
the total early mass and every $y_i$ fixed. The exchange of early mass
from a more expensive to a cheaper slot cannot increase cost. At most
one item in a group now satisfies $0<x_i<1-y_i$. This is the refill in
[GKZ, proof of Theorem 12, pp. 18–19](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=18).
The number of positive early entries in a group is at most its quota.
Indeed, if there are $b>0$ such entries, at least $b-1$ have total
mass one and the remaining one has positive mass, so $p_j>b-1$.

For $0\le r<1$ purchase where $x_i>r$, and allow each remaining item
late mass up to $\min(1,y_i/(1-r))$. This reaches the quota. To prove it,
count $s$ items bought early or having $y_i\ge1-r$, in one group.
If $s<p_j$, all other items satisfy $x_i\le r$ and $y_i<1-r$. At most
one of them has $x_i>0$ by the refill property. They therefore carry
at least $p_j-s-r\ge(1-r)(p_j-s)$ units of original late mass.
The claim follows by division. Trim surplus late mass to the exact
residual quota. At price $\theta/(1-r)$ the cost is at most
$$
               H(r)=\sum_{i:x_i>r} C_i+\frac{T}{1-r}.              \tag{16}
$$
Indeed, scaling both the late mass and the price by the same positive
factor scales each late charge by that factor, and trimming cannot
increase it. This also proves $V\le2L_*$ directly at $r=1/2$.
Strict thresholding requires the refill, as shown by O14-C8.

Use $r=0$ and all distinct $x_i<1$. On each interval starting at one
of these thresholds, the early purchases are fixed and $H$ is
nondecreasing. Thus the least actual certificate cost $W$ found satisfies
$V\le W\le H(r)$ for **every** $0\le r<1$. If all $x_i>0$, the quota
argument above forces every group to be full. At zero threshold buy
everything and set the price to zero. Then $W\le\sum_i C_i$. All thresholds
can be evaluated in $O(n^2)$ arithmetic operations. The common denominator
$Q$ of §4 still clears the refilled masses and every listed threshold.
At such an $r$, the positive integer $Q-Qr$ clears the scaled price and
all scaled, capped and trimmed late masses. Clearing input prices as
in §4 again gives $O(n\ell)$ bits per number.

**The sharp factor.** Order the $n$ items by decreasing refilled $x_i$,
ignoring group boundaries, and let $S_i=\sum_{j\le i} C_j$, $S_0=0$.
If $W\le T$, (15) already holds for $W$ in place of $V$. Otherwise put
$h_i=\max(T,W-S_i)$, so $h_0=W$. At $r=x_i<1$ every item bought early in (16)
has index less than $i$. Consequently
$$
               h_{i-1}(1-x_i)\le T
$$
also when $x_i=1$ or $h_{i-1}=T$. For $1\le i<n$ let
$q_i=h_i/h_{i-1}$, using $q_i=1$ if $h_{i-1}=0$. We have
$0\le q_i\le1$, $h_{n-1}=W\prod_{i<n}q_i\ge T$ and
$$
  C_i x_i\ge(h_{i-1}-h_i)x_i
      \ge h_{i-1}-h_i-T(1-q_i).
$$
The last item needs no ratio. If $h_{n-1}=T$ it contributes at least
zero. Otherwise $x_n>0$ by the preceding threshold inequality. Hence
all early entries are positive, $W\le S_n$ and $C_n\ge h_{n-1}$.
In either case $C_n x_n\ge h_{n-1}-T$. This also handles $n=1$.

Put $w=\sum_{i<n}(1-q_i)$. Summing and using the arithmetic-geometric
mean inequality on the $n$ nonnegative numbers $w,q_1,\ldots,q_{n-1}$
of sum $n-1$ gives
$$
  L_*\ge W-Tw,\qquad
  Tw\le Ww\prod_{i<n}q_i\le W\left(\frac{n-1}{n}\right)^n .
$$
Thus $a_n W\le L_*$, proving the asserted policy bound.

**Attainment.** Use $0^0=1$ so that $n=1$ gives the single item $(1,0,1)$. Take
one group with $p=n$, budget one, nominal prices zero, and
$$
      D_0=0,\qquad D_i=n^{i-1}(n-1)^{n-i},\qquad
      C_i=D_i-D_{i-1}\quad (1\le i\le n).                           \tag{17}
$$
If any item is deferred, let $k$ be the largest deferred index.
Attacking it costs the buyer $D_k$ in addition to at least $D_n-D_k$
paid early. Buying all early costs $D_n$, so $V=D_n$.
Choose $\theta=D_1$, $y_i=D_1/D_i$ and $x_i=1-y_i$. There is no excess,
$C_i/D_i=1/n$ for $i\ge2$ and the LP charge is
$D_n-(n-1)D_1/n=a_nD_n$. Under $\delta_i=1/n$ the cheaper stage costs $D_1/n$ for the
first item and $C_i$ for every later one. Their sum gives the same
lower bound even for fractional choices after observing prices. Thus
equality holds. The construction uses first prices that can vary with
the item. Its bit length is polynomial, and no unary-size assertion is
needed for this comparison. The supremum over $n$ of $V/L_*$ for
$L_*>0$ is $e/(e-1)$ by the limit of $(1-1/n)^n$ and $1-t\le e^{-t}$.
$\square$

![Ratios attained by (17) at integer sizes, with a logarithmic horizontal scale. The three-item instance exceeds four thirds.](paper/fig_gap.pdf)

**Scope of R.** The upper bound on the gap also applies to the
single-group simultaneous late-cost programs
[GKZ, (23)–(34), pp. 18–19](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=18).
There $T\ge0$ must dominate $f^\top y$ for every $f$ in a given set of
nonnegative prices. The same refill and threshold construction works,
since the new late vector is coordinatewise at most $y/(1-r)$. This
proves (16) for those programs without a price variable or any restriction
on the number of inequalities describing the set. Here one may use the
least of the bounds (16) at the listed thresholds and the cost of buying
the quota entirely early. Identification with adaptive binary recourse
uses compact convex uncertainty, as in the separation proof of Lemma 1.
In the lower example the budget is one. The relative box upper bounds are
redundant, so (17) uses the single nonnegative deviation inequality
$\sum_i z_i/D_i\le1$. For that inequality, support at a late vector $y$ is exactly
$\max_i D_i y_i$, by spending the full budget on a maximizer. This
is also the least feasible dual charge in
[GKZ, (35)–(40), pp. 19–20](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=19).
This comparison concerns that LP. It gives no hardness of approximation
at the displayed ratio.

### 5.5. An accelerated implementation of A

Retain the zero cases of §5.1. Otherwise compute (14) and use the
cheapest of the static and threshold certificates as incumbent $I$.
If $I\le(1+\epsilon)L_*$ it already suffices. For the remaining cases
use the same item recurrence and trimming with
$$
    \tau=\frac{\epsilon L_*}{2n},\qquad
    K'=\lceil4n/\epsilon\rceil+2n,\qquad
    k\in\{0,n,2n,\ldots,\lfloor K'/n\rfloor n\}.                    \tag{18}
$$
The shared price is still $k\tau/\Gamma$. Theorem R places $V$ in
$[L_*,2L_*]$. In the proof of (12) round the optimal shared charge up
to the next multiple of $n\tau$. It increases by at most $n\tau$.
Rounding the individual charges costs at most another $n\tau$.
Thus the rounded total is at most $V+\epsilon L_*\le(1+\epsilon)V$
and at most $2L_*+\epsilon L_*\le K'\tau$. The proof of (12) otherwise
applies verbatim, including strict improvement pruning. In particular
an incumbent can win without any new DP solution.

There are $O(1/\epsilon)$ trial prices. Lemma 7 costs $O(nK')$ arithmetic
operations per trial, giving $O(n^2/\epsilon^2)$ such operations overall
with $O(n^2/\epsilon)$ working entries. The initial scan and threshold
sweep fit these bounds. Since $L_*$ uses $O(n\ell)$ bits, §5.3 applies
with the same $\mathcal L$ to (18). In the binary model this gives, for example,
$O(n^2\mathcal L^2/\epsilon^2)$ bit operations and $O(n^2\mathcal L/\epsilon)$ working
bits. This proves the accelerated bound in A.

## 6. Why strong hardness and an FPTAS coexist

The familiar route from an FPTAS to pseudopolynomial time requires enough
separation between distinct objective values. For example, for an
integer-valued objective with optimum below a known polynomial in unary
input size, a reciprocal-polynomial relative tolerance forces exactness
[Hetland, p. 1](https://folk.idi.ntnu.no/mlh/algkon/complexity.pdf#page=1).
Here the nominal data are integers, but the **maximum of the minimum
completion costs** may have a large denominator. Multiplying by a common
denominator may destroy any unary polynomial bound. The following two
constructions separate the issue of evaluating a value from that of
identifying a correct first decision.

**Proposition 8 (two small gaps).** For every $t\ge2$ let $p_1,\ldots,p_t$
be the first $t$ odd primes and $Q=\prod_j p_j$. At budget one there are
integer instances of unary size polynomial in $t$ with

1. optimum $B+6/Q$ for an integer threshold $B$, and
2. optimum $B'$ attained by one early set and cost $B'+3/Q$ for a
   different early set in the same instance.

*Proof.* Let $b_j\in[1,p_j-1]$ be the inverse of $Q/p_j$ modulo $p_j$.
Form the list $A$ of $b_j$ copies of denominator $p_j$ for each $j$.
If its length is $m'$, then
$$
                   \sum_{d\in A}1/d=k+1/Q .
$$
Indeed $Q\sum_A 1/d\equiv1$ modulo every $p_j$. The sum exceeds $1/Q$,
so $k$ is a positive integer, and $k<m'/3$ since all primes are at
least three. The products in this proof do not become price coefficients.

First use (7) with all $m'$ items forced, $W=m'-k$ and one anchor.
Every nonempty early set has worst cost at least $B+1$ by (8) with
$\eta=0$. For the empty set use $\eta=-6$. The ordinary numerators
$2-6/d$ lie in $[0,2]$, and $L-6\ge M$, so the attack is feasible
and the anchor is at least as cheap as the other items. Equation (8)
gives the lower bound $B+6/Q$. For the matching upper bound use one
anchor, ordinary masses $1/d$, and reduce one mass with $d=3$ by $1/Q$.
Now the ordinary mass is $k$. With $\theta=M$ every excess is zero and
the nominal bill is $Lk-2m'+6/Q$. Since $6/Q<1$, the empty set is
optimal, proving the first statement.

For the second instance, make all items optional. Alongside $A$ place
a list $A'$ of exactly $m'$ denominators with reciprocal sum $k$.
Start with $2k$ copies of two, repeatedly replacing one smallest
denominator $d$ by two copies of $2d$. Each replacement preserves the
sum and increases length by one. A smallest denominator before a split
is at most the current length divided by $k$, by averaging reciprocals.
Thus the final maximum is at most $2m'$. Apply (7) to the union, again
with $W=m'-k$. Buying all of $A$ early leaves $A'$ as a solution to
(5), so the optimum is $B'$. Buying all of $A'$ early leaves $A$.
Now (8) with $\eta=-3$ gives a lower bound $B'+3/Q$, since the
ordinary numerators on $A$ are $1-3/d\in[0,1]$ and $L-3\ge M$.
The same mass reduction on a denominator three attains this value.
In each use of (8) outside the two signs in Lemma 3 we have just
verified the numerator and price conditions needed for that identity.

The prime count of Lemma 2 bounds $p_t$ by $32(t+1)^2$, hence $m'=O(t^3)$.
All coefficients and even the expanded unary encodings have polynomial
size in $t$. Since $Q\ge3^t$, the gaps are smaller than any inverse
polynomial in that size for sufficiently large $t$. $\square$

This refutes the inference that sufficiently fine reciprocal-polynomial
accuracy must identify an exact policy. It does not assert that a particular
algorithm will choose the bad policy, or that all hard instances have
small gaps. [Wojtczak, pp. 5, 8–11](https://arxiv.org/pdf/1802.09465v1#page=5)
gives related rational prime encodings and coexistence of strong hardness
and approximation for rational knapsack data. In (7) and Proposition 8
the denominators arise inside the game despite integer data at budget one.

## 7. Attempts at falsification

The specification, pass conditions, attacks and small-instance comparisons
preceded the proof development. All exact comparisons in the experiment
use integers or rational numbers. The executable algorithms use neither
a numerical solver nor a GPU. Solver calls are separate diagnostics.

### 7.1. An oracle in the adverse variables

We used a second algorithm for evaluating a fixed early set. It works
directly in the attack variables and returns an explicit scenario. This
makes a lower bound for **every** early set independently checkable against
the binary game.

**Lemma 9 (attack curve).** For fixed early choices, the best attack is
obtainable by merging the positive slopes of finitely many group curves,
in decreasing order, and spending at most $\Gamma$. Each curve is the
upper concave hull of feasible attack scores at nominal and upper prices,
with horizontal extension after the last improvement.

*Proof.* In a group with $q>0$ remaining purchases, write
$f_i=c_i+D_i\delta_i$ on the remaining items. The sum of the $q$ smallest
prices equals
$$
       \max_x \left(qx-\sum_i[x-f_i]_+\right).                     \tag{19}
$$
Every selection gives an upper bound on the expression by using only
its $q$ shortfalls. Equality holds at the $q$th smallest price, so
$\min_i c_i\le x\le\max_i(c_i+D_i)$ suffices. If $q=0$ the curve is zero.

At fixed $x$, start at zero spend with score $qx-\sum_i[x-c_i]_+$.
Increasing $\delta_i$ gives slope $D_i$ up to
$\min(1,\max(0,(x-c_i)/D_i))$ for positive widths. Ignore width zero
after computing the starting score. Transfer spend to a higher available
slope whenever possible. This gives an optimal prefix in decreasing
width order with at most one partial last coordinate. Spend after
saturation can be omitted.

For every $x$ equal to a nominal or upper price, record the spend,
score and vector of each full prefix, including the empty prefix.
Between adjacent levels the spend and score of a fixed full prefix
are affine in $x$. Its point is therefore a convex combination of
recorded points. A partially filled last coordinate interpolates two
such prefixes. Every attainable optimum at a given spend limit is thus
bounded above by the best convex combination with mean spend within
the limit. Conversely, average the recorded attack vectors with those
same weights. Spend averages exactly. The sum of the $q$ smallest prices
is concave in the vector, being a minimum of affine functions, and at each
recorded point it dominates the recorded score by (19). Hence the averaged
attack realizes at least the convex combination. These two bounds prove
the hull description, even when a recorded score is below the cost of
the corresponding cheapest reply.

Discard dominated points, retaining decreasing positive slopes. Different
groups have disjoint coordinates. The same exchange argument allocates
the one shared budget to the largest slopes first, respecting the order
within each group. Interpolating the last edge produces the desired
feasible attack. $\square$

For each case we enumerated every legal early set and evaluated the
cheapest binary response to its returned attack. The minimum of these
costs lower-bounds $V$ even if the maximizer in Lemma 9 is implemented
incorrectly. For the upper bound we checked the returned sets, disjointness,
exact residual masses, the price and the cost in (3). Agreement sandwiches
$V$ exactly. For the approximation policy we also maximized a late value
$z$ by a separate rational LP, with the original box and budget and one row
$$
           z\le\sum_{i\in T}(c_i+D_i\delta_i)
                  \quad\text{for each joint }T\in{\cal Y}(S_A).
$$
These are all binary completions across all groups. We added the early
cost and replayed the resulting vector. The LP uses the repository's
exact simplex oracle. Enumeration and this LP are for validation on
small instances.

For independent replay, `receipts/certificates.jsonl` records the full
inputs, early masks, feasible attacks and upper certificates for all
three solvers. A separate tight certificate for each returned mask
matches its attack cost even when the reported bound is loose.
`verify_certificates.py` regenerates all legal masks by bit enumeration,
sorts realized prices, checks each mass and charge and recomputes the
ratios. It uses the Python standard library and imports no solver.
It needs only one feasible attack per legal mask. Optimality of the
attack is required only for the reported policies, where the two bounds
meet.

### 7.2. Negative controls and the reduction

Before proof, the repository's 14 registered witnesses and seven T1–T7
controls ran in ordinary and optimized Python. The local boundary checks
also compare 180 two-item games with exact LPs. Four real-arithmetic
searches in Z3 returned unsatisfiable for violations of the signed
inequalities, the affine lower-envelope inequality, the two charge
constraints in (10) and monotonicity under raising the price.
These test local implications. They cannot certify a general theorem.

**Two items suffice to detect three errors.** Give both items data
$(C,c,D)=(2,0,1)$, with $p=\Gamma=1$. Buying nothing early gives
$\max_{\delta_1+\delta_2\le1}\min(\delta_1,\delta_2)=1/2$. This follows
from the average bound and an equal split. Binary attacks give zero.
A precommitted late item costs one in the worst case. Scanning only the
width endpoints $0,1$ gives one, missing the prefix crossing at $1/2$.
Splitting the same two items into singleton groups with both quotas one
gives value one, or two if the budget is erroneously reset per group.
The first six rejected shortcuts, including removal of a forced-item discount,
are retained in `GRAVEYARD.md`. None of the three frozen parent statements
failed a test.

**Table 1. Reduction stress tests.** Some categories overlap.

| Test | Population | Observed checks |
|:--|--:|:--|
| Lemma 2 | 96 families | 48 with repeats, 45 with isolated elements, 12 empty lists |
| Modular projection | 8,160 marker subsets | 131 covers, 119 inverse adjustments across the families |
| Expanded three-element YES case | 8,510 multiplicity tuples | One winning tuple, replayed through (7) |
| Lemma 3 | 1,495 instances | 26,702 legal sets, 230 equalities, 1,086 floating LP checks |
| Adverse purchases | 17,132 with an early anchor | 13,290 with an early forced item, 5,806 with $k<0$ |

The first screen uses 24 families at each $h=3,6,9,12$ (seed 1702602).
It checks divisibility for every correction type separately, randomizes
their multiplicities even for absent markers and constructs each YES
filling. The expanded case exhausts counts of indistinguishable copies.
The second screen exhausts multisets of one through three ordinary items
from $\{2,3,6\}\times\{1,2\}$, all allowed $W$ and
$g\in\{1/17,1,18/17,3/2,2\}$. Both signs in (8) were replayed on every
early set. All equality and strict-excess predictions held.

For $t=2,3,4,5,6,8,12,16,24,32$ we verified matching lower and upper
witnesses in both families of Proposition 8. At $t=12$ the first
instance has 105 items. Its optimum exceeds $2708$ by exactly
$2/50708377254535$. In the second instance, with 209 items, the two
policies cost $100468$ and $100468+1/50708377254535$. Binary64 loses
both gaps.

### 7.3. Exact and approximate decisions

The corpus contains 576 seeded cases (seed 260216465) and 37 named
adversarial cases, all distinct, with 1–9 items and 1–3 groups.
There are 295 multigroup instances, 77 zero budgets and 57 zero optima.
The tests include full quotas, coincident prices, common first costs,
zero widths, coprime denominators, budgets very near an integer and
extreme scales. The full scan covered 32,743 early sets. For all 613
cases P had zero residual and we verified, with $F_A$ given by (3),
$$
       V=U_P=J(S_P)\le J(S_A)\le F_A\le U_A\le(1+\epsilon)V .
$$
In particular every quantity vanishes on every zero optimum. For positive
$V$ this implies the requested two-sided relative interval, with a stronger
lower bound of one. The policy, certificate and charged bound strictly
exceeded $V$ on 35, 216 and 232 instances, respectively.

**Table 2. Basic scheme, observed maxima on positive optima.** The last column is the
proved upper limit. Maxima in the two preceding columns are taken
separately. The sample gives no estimate of the true worst-case ratio.

| $\epsilon$ | Cases | $V=0$ | Max $J(S_A)/V$ | Max $U_A/V$ | $1+\epsilon$ |
|--:|--:|--:|--:|--:|--:|
| $1/6$ | 4 | 0 | $1$ | $385/384$ | $7/6$ |
| $1/5$ | 103 | 8 | $130/127$ | $615/581$ | $6/5$ |
| $1/4$ | 108 | 8 | $23/22$ | $1675/1568$ | $5/4$ |
| $2/7$ | 97 | 11 | $22/21$ | $325/301$ | $9/7$ |
| $1/3$ | 105 | 13 | $4350/4187$ | $172/153$ | $4/3$ |
| $1/2$ | 103 | 8 | $3344/3029$ | $433854575/366214512$ | $3/2$ |
| $1$ | 93 | 9 | $2132/1663$ | $11164/8315$ | $2$ |

The largest policy ratio occurred at `random-0205`, with six items,
two groups, $\Gamma=2/3$ and $\epsilon=1$. Here $V=1663/252$,
$J(S_A)=F_A=533/63$ and $U_A=2791/315$. The absolute policy residual
$67/36$ was below the tolerance $1663/252$.
The rational completion LP agreed for every approximation policy.
The separate linear-time transition test compared the deque with the
defining maximum, including split indices, on 888 arrays.

**Floating diagnostics.** On 608 cases SciPy/HiGHS also solved the
GHW mixed-integer model and a joint completion LP. Five extreme-scale
cases were reserved for exact arithmetic. At zero requested MIP relative
gap, two discrepancies exceeded $10^{-7}$ in absolute value.
On `random-0132` a row violation near $10^{-6}$ lowered the returned cost
below $3035/504$. On `random-0431` a binary variable was approximately
$4.76\cdot10^{-8}$ and the objective was $28.999999809523807$ instead
of $29$. All early sets for these two cases were rechecked by rational
LP. After diagnostic reruns without presolve the largest absolute
objective discrepancy across the floating comparisons was below
$1.14\cdot10^{-13}$. The original failures remain recorded.

On the 613 inputs, median CPU times for constructing the plans were
9.22 s for P, 20.42 s for basic A and 0.74 s for accelerated A. We timed
three full passes in rotating order with CPython 3.12.3 on an AMD EPYC
7B12, excluding validation. The accelerated scheme stopped on 110
static cases and 500 tolerance checks. Only three required its DP.
This distribution limits the interpretation of the timing comparison.
Individual times and the policy digest are in `receipts/timing.json`.
The per-instance results for P and basic A are in `receipts/benchmark.csv`.
The two Python modes agreed byte for byte on the exact experiment
results without timings.

To compare different tolerances, divide each residual by $\epsilon V$
on positive optima. The largest shares of the allowed error consumed by
the policy and the bound, respectively, were $469/1663$ and $19/51$
for basic A, and $52157/149984$ and $2132/4023$ for accelerated A.
These are separate maxima. For example, the largest scaled bound residual
for basic A occurred at `random-0036`, where the policy was optimal.
`receipts/bounds.csv` lists each cost, $J-V$, $U-V$ and the allowance.

**Follow-up for P′.** After the original series we tested the pure slope
method and the mixed algorithm on the 613 cases, O14-C7 and a grid of
1,008 cases. The grid uses every three-item multiset from
$\{3\}\times\{0,1\}\times\{0,1,3\}$ in $(C,c,D)$ order, every
quota and budgets $0,1/2,1,3/2,5/2,3$. Across 2,062 group occurrences
the generated lists contained all knots from 19,061 local early choices.
All 8,164 fixed-price comparisons and 3,244 returned policies agreed with
the corresponding exact values. In 81 cases the mixed scan used both
methods. The record is in `receipts/widths.json`.

### 7.4. Larger instances with one matching scenario

Six additional instances use a lower bound independent of the search
and of the hull algorithm. In group $j$ use one item with first price
$4-1/j$ and late nominal price 10, followed by $r_j$ pairs of late
options. The quota is $r_j+1$. Set $K_0=\sum_j r_j$ and
$0<\Gamma\le K_0$. For each pair choose two positive masses summing to one.
Give a late option of mass $y_i$ first price $8K_0+1$, nominal zero and
width $4K_0/(\Gamma y_i)$. Buy the distinguished items early. All late
exposures equal the price $\theta=4K_0/\Gamma$. Thus (3) costs
$\sum_j(4-1/j)+4K_0$. In the scenario $\delta_i=\Gamma y_i/K_0$ on
the late options, zero elsewhere, all late prices there are four. Even
a buyer allowed to choose both stages after seeing this vector must pay
the displayed sum. This proves optimality.

**Table 3. Basic scheme, larger instances with analytic optima.** All six policy
ratios were exactly one. Only here, the last column rounds *up* to four
decimal places. A dash marks a scan omitted because of its quota dependence.

| $n$ | Groups | $P$ | $\Gamma$ | $\epsilon$ | P residual | $U_A/V$ at most |
|--:|--:|--:|--:|--:|--:|--:|
| 36 | 12 | 2 | $1/7$ | $1/3$ | 0 | 1.0281 |
| 63 | 21 | 2 | $1$ | $1/2$ | 0 | 1.0261 |
| 96 | 32 | 2 | $43/7$ | $1$ | 0 | 1.1336 |
| 49 | 1 | 25 | $1$ | $1/3$ | — | 1.0048 |
| 70 | 6 | 14 | $15/2$ | $1/2$ | — | 1.0088 |
| 99 | 3 | 18 | $10^{-45}$ | $1$ | — | 1.0081 |

The 96-item case admits $7^{32}$ legal early sets. Its independent
group minimizations illustrate why an unrestricted number of groups
is compatible with P. All six cases share a designed worst scenario.
They are separate from Table 2. Full fractions are in `receipts/scaling.json`.

### 7.5. LP comparison and accelerated decisions

For a check of (14) independent of the price scan, let Nature move
before **both** stages. Given its vector, use the cheaper stage price
on each item and sum the cheapest $p_j$ in each group. This gives a
lower bound on (14). Indeed, for any fractional plan the late charge
dominates the scenario cost, and $x+y$ satisfies the ordinary quota
polytope. We maximized this lower bound with a rational LP over
$\delta\in{\cal D}$, cutoffs $z_j\ge0$ and shortfalls $h_i\ge0$.
Its objective is $\sum_j p_j z_j-\sum_i h_i$, subject to
$z_j-h_i\le C_i$ and $z_j-h_i\le c_i+D_i\delta_i$ for $i\in G_j$,
by (19). We rescored the returned scenario directly. Agreement certifies
the LP value by two feasible witnesses.

We added all 2,565 cases from unordered pairs with repetition in
$\{0,2,4\}\times\{0,1\}\times\{0,3,7\}$, using one group of quota
one or two, or two singletons, and $\Gamma=0,1/3,1,3/2,2$.
On the resulting 3,178 cases every lower witness matched (14).
There were 167 strict relaxation gaps, 1,115 zero optima and 3,438
threshold checks. Another 1,200 refilled vectors of 1–11 items, including
954 with nonintegral total early mass, passed 6,830 tests at thresholds
and midpoints. We checked (17) at every size through 32 by the
largest-deferred-index argument, including exhaustive enumeration through
six. Three items already give $V/L_*=27/19$ in Figure 2. See O14-C8
through O14-C10 in the Graveyard.

The accelerated policy was strictly suboptimal on 30 cases, with largest
ratio $652093/599936$ at `random-0524` for $\epsilon=1/4$. Its largest
charged ratio was $31/26$ at `random-0400` for $\epsilon=1$. We also
forced the single-scale search with the static incumbent on all 1,803
positive-budget, positive-value cases. The largest policy ratio was
$2132/1663$. All bounds passed. On the six designed instances of
Table 3 the accelerated bound equalled the optimum. These instances
favor the relaxation because their matching scenario already allows
both stages to be chosen after revelation. See `receipts/relaxation.json`.

Finally we tested the transfer to GKZ using 240 seeded convex hulls
of 1–7 nonnegative rational price vectors on up to six items, the
GKZ Theorem 14 example and the first six sizes of (17). We imposed one
late-cost inequality per vertex in the LP. For each of 3,750 early
sets we separately maximized the cheapest completion over convex
combinations of the vertices by rational LP. All 247 cases and 280
thresholds passed, including 21 strict gaps and 27 zero optima.
See `receipts/polytopes.json`.

## 8. Machine-checked statements and their limits

### 8.1. Semantics

The formal development uses real costs for P and A. This includes the
binary rationals of the algorithms. `Item` contains the three nonnegativity
proofs. A `Group` has a list of items and a natural quota. `WellFormed`
requires the quota to fit. The list position is the item identity, so
duplicate costs cannot collapse a quota. The general statements allow
zero quotas. The approximation bound assumes at least one item and
$\epsilon>0$.

The basic predicate `Buckets.Game us g B` has the following reading.
There exists a family of early subsets respecting all quotas. For every
real attack in the product box with total sum at most $g$, there exists
a disjoint family of binary replies with all residual cardinalities exact
and total cost at most $B$. `observation_policy` gives an equivalent
description using a single function of the observed prices. Thus a
zero-width item cannot reveal hidden information. `game_iff_price`
relates this decision predicate to the existence of (3) at the same
threshold. Its proof preserves the chosen early sets through the
comparison with the saddle point and the binary response.

For H, `Single` uses a finite ground set, a common first cost and the
same ordering of quantifiers. Given indexed triples $X$, `code_exists`
supplies a code of primes, multipliers and copy counts. For **every**
such $w$ and positive $a,b$, `Code.encode` fixes all the data in (7)
using integer arithmetic, including $\lceil a/b\rceil$ anchors.
`integer_reduction` proves the size bounds and expands the binary game
for that output in its conclusion. `group_of_single` proves that
`listGroup` preserves every row and the decision at every budget and
threshold. `Encoding.joint` instantiates P and A on this enumeration
of the same output. It supplies a price cell and winner
$V$ satisfying $Game(B)\Longleftrightarrow V\le B$ for all $B$, an
exact cover equivalence at the integer threshold, and an attained DP
bound in $[V,(1+\epsilon)V]$ for every positive $\epsilon$. Exhausting
the exact scan on these instances can take exponential time.

### 8.2. Declaration map

All names are relative to `OPR14`. The main entry points are
`Encoding.Code.correct`, `Encoding.fixed_budget` and
`Encoding.integer_reduction` for H,
`Scan.game_exact` for P, `Buckets.game_approximation` and
`Fast.accelerated` for A, `Relax.gap`, `Relax.sweep_bound` and
`Relax.sharp_integer` for R, and
`exact_and_approximate` for the common optimum. The following map uses
the module basenames under `lean/OPR14/`. `lean/Inventory.lean` contains
every fully qualified theorem name.

* **Chronology and Lemma 1.** `Model` and `Purchase` give `price_policy`,
  `round_purchase` and `certificate_completion`. `Support` proves
  `support_equal`. `Saddle` proves `Dual.saddle` and `Dual.minimax_price`.
  In the `Buckets` namespace, `Decisions`, `Vectors` and `Game` supply
  `packed_iff`, `Certificate.of_vector`, `binary_reply`,
  `observation_policy` and `game_iff_price`.
* **Lemma 2.** `Projection` and `Cover` prove `single_hit`,
  `cover_of_target`, `target_of_cover` and `game_iff_cover`. For each
  prime they track denominators coprime to it, dispensing with a global
  LCM. `Primes`, `Triples`, `Labels` and `Gadget` in `Encoding` supply
  `many_primes`, `avoid`, `triple_inverse`, `code_exists`, `Code.rows`,
  `Code.blocks`, `Code.den_bounds` and `Code.item_bounds`.
* **Lemma 3 and H.** `Anchors` proves `attack_bound`, `signed_attack`,
  `first_iff`, `reduction_iff` and `rational_budget`. `Hardness` and `Flat`
  give the equivalence for every code, existence for every input and
  the bounds on the explicit integer game. `Code.one_lt_size` excludes
  a singleton output. `Relabel` proves
  `single_map`, `Buckets.game_single` and `Buckets.group_of_single`.
  `Joint` combines the three main results.
* **Lemma 4 and P.** In `Scan`, `Segments`, `Cells` and `Scan` establish
  `split_cost`, `greedy_optimal`, `greedy_affine`, `cuts_size`,
  `move_to_grid` and `exact_scan`. `Pairs` and `Options` connect the
  price segments to item choices via `Paired.encode`, `Paired.decode`,
  `early_encode`, `early_decode`, `option_count` and `option_size`.
  `Intervals` and `Exact` give `cells_count`, `knots_count`, `locate`,
  `on_cell` and `game_exact`.
* **Lemmas 5–6 and A.** In `Buckets`, `Static` gives `Static.attain`
  and `Static.lower`. `Capacity` proves `offer_spec` and `Packed.trim`.
  `DP` proves `dp_attained`, `dp_dominates`, `spend_feasible` and
  `spend_bound`. `Scheme`, `Approximation` and `Game` establish
  `round_all`, `good_guess`, `dyadic`, `scheme`, `approximation` and
  the ratio against every feasible binary threshold.
* **Theorem R.** In `Relax`, `Refill` gives `exchange`, `refill`
  and `coverage`. `Threshold` extends the finite comparisons to every
  $r$ by `curve_of_cuts` and proves `ratios`, `product_bound` and
  `curve_bound`. In `Relaxed`, `policy_gap` needs only $W\ge0$,
  $W\le H(r)$ at the listed thresholds and $W\le\sum_i C_i$ when
  all $x_i>0$. A `Sweep` assigns each listed threshold a feasible
  game bound at most (16) and satisfies the last comparison at zero.
  `sweep_exists` constructs one after refill. For **any** such sweep,
  `sweep_bound` gives a minimizing threshold and proves $W\le L_*/a_n$
  at an LP optimum. `gap` specializes the comparison to a lower bound
  on all feasible games. `of_game` and `twice` give the other inequalities.
  In `Geometric`, `sharp` gives thresholds $D,a_nD$ for any real $D>0$.
  `sharp_integer` takes $D=n^{n-1}$ and verifies each integer width
  $D_{n-j}$ and first price $D_{n-j}-D_{n-j-1}$ at list position
  $j=0,\ldots,n-1$, including the singleton case. Both thresholds
  hold on this same full group at budget one.
  `Polyhedral` proves `uniform_gap` for the
  two simultaneous late-cost programs over arbitrary nonnegative price
  sets. This last theorem concerns their inequalities directly.
* **Accelerated A.** `Relax.Clipped.encode` and `Relax.Clipped.decode`
  in `Clipped` implement the two directions of the clipped segment
  argument. `Estimate` proves `Relax.events_count` (at most $2n+2$
  knots per global cell) and `Relax.estimate_exists`. In `Fast`,
  `Stride` gives `menu_size`, `witness` and `positive`.
  `Accelerated` proves `accelerated` for every feasible incumbent
  bounded by the static certificate, including the stopping cases.
  `accelerated_sweep` uses $I=\min(U,W)$ and bounds the winning charge
  by both $(1+\epsilon)V$ and $V/a_n$.
* **Proposition 8.** Under `Gap`, the modules `Gap`, `CRT`, `Family` and
  `Separation` give `policy_value`, `fractions`, `Family.integer_bounds`,
  `Family.game`, `no_instance` and `yes_instance`. The last two construct
  the families for every $t\ge2$, with $Q\ge3^t$ and explicit size bounds.
  The proofs use any qualifying prime set containing three and an upper
  bound on the largest denominator in (7). For the balanced list the
  formal proof uses $2(k-1)$ halves and a final block of
  $m'-2(k-1)$ equal shares summing to one. This also proves the needed
  existence with denominators at most $m'$. The Python checks use the
  splitting construction of §6 and the first odd primes.

### 8.3. Verification boundary

Using Lean 4.35.0-rc2 and the pinned Mathlib revision,
`lean/check.py --lake-only` runs `lake build OPR14` in a fresh directory
and checks `#print axioms` for every inventoried theorem. The external
packages and Lean binaries remain trusted. The check covered 43 modules
and 304 named theorems. The only reported axioms were `propext`,
`Classical.choice` and `Quot.sound`. The receipts record the package
revisions, source digests, raw axiom output and statement controls.
This run excludes a separate `leanchecker` replay.

The singleton control proves the former existential claim by splitting
on exact cover and choosing one item with a yes or no answer. It then
checks both current statements against the formulas in (7). Applying
the singleton proof to `integer_reduction` must fail at the output fixed by `Code.encode`.

Seven controls each change one conclusion in memory. H adds one to the
required quota. P demands feasibility one unit below the attained value.
A replaces $1+\epsilon$ by $1-\epsilon$. Three controls add one to
the left side of (15), the chosen sweep charge or an integer width in
(17), respectively. The accelerated scheme control subtracts
$\epsilon L_*$ instead of adding it to the charge bound. Each altered
proof must fail at a specific step with the changed target in its
diagnostic. The last change also invalidates two subsequent uses.

The reduction equivalence and explicit bounds do not encode a machine
model, the NP-completeness of X3C or a class separation. Operation counts,
bit lengths, the finer prefix count, Corollary P′, pruning, Lemmas 7 and
9, the limit $e/(e-1)$ and the link between the general polyhedral
programs and adaptive decisions are paper arguments. The formal searches
use finite sets, real operations and classical choice. The Python
implementation of the sweep, its trimming and tie rules, and the
lower examples for Proposition 10 are analyzed on paper. This local
check excludes code extraction, independent semantic review, priority
certification and attestation.

## 9. Priority and applicability

**Literature cutoff.** The screen below is dated 12 December 2026.
It compares the mathematical hypotheses and order of moves. It found no
matching H, P or A in the works inspected. The evidence is insufficient
to claim global priority. The ideas behind all three candidates, including
the modular encoding, the anchor construction, the proposed prefix search
and monetary rounding, were present in §1 of the supplied feasibility
matrix. That material also discusses a type-based DP with one exception,
a deque for affine runs and separate rounding scales for shared and
individual charges in a more general budget model. The evidence bundle
includes pilot code and prior Lean work on H. Here we give proofs and
adversarial tests for the specified game, connect H, P and A to one
formal optimum, analyze two explicit small-gap families and use a sharp
LP comparison with a clipped price scan to remove the scale search.
We claim no independent discovery of the supplied arguments. The
bundle was refreshed during this work. Both sets of input digests are
recorded in `receipts/priority.json`.

### 9.1. Exact scope of the 2026 comparison

**GHW.** [Goerigk, Henke and Wulf, v1, pp. 2–5](https://arxiv.org/pdf/2602.16465v1#page=2)
give the uncertainty sets and mixed-integer reformulation. Their
[Theorem 5, p. 11](https://arxiv.org/pdf/2602.16465v1#page=11)
already gives $O(n\log n)$ for unit quotas. P extends the range of
quotas, with a worse time bound on this overlap. Their
[Lemmas 6–7 and Theorem 8, pp. 12–20](https://arxiv.org/pdf/2602.16465v1#page=12)
give the fixed-choice analysis and NP-hardness. H strengthens the latter
to a unary reduction at each fixed positive rational budget with one
first price. The pseudopolynomial implication uses the usual condition
$\mathrm P\ne\mathrm{NP}$. A supplies a separate approximation guarantee.
The three issues on [p. 24](https://arxiv.org/pdf/2602.16465v1#page=24)
should therefore be counted as two consequences of H and one theorem P.
No claim is made here on the further question of recoverability.

**The 3 December shared-budget paper.** Pumkaesorn and Witthayapraphakorn
(PW) address a different order of decisions. In
[PW, pp. 2, 5, equations (2)–(4)](https://mdpi-res.com/d_attachment/algorithms/algorithms-19-01070/article_deploy/algorithms-19-01070.pdf#page=5)
the planner chooses $x$, observes first deviations $\alpha$, chooses a
completion $y$, then faces second deviations $\beta$ from the remaining
budget. Thus the order is $\min_x\max_\alpha\min_y\max_\beta$. The authors
distinguish earlier scenario-before-recourse models on p. 2 and cite
GHW as reference 11 on p. 34. The timing also appears in
[Goerigk, Lendl and Wulf, pp. 2–4](https://arxiv.org/pdf/2104.03043v3#page=2).
[PW, Theorem 4, p. 14](https://mdpi-res.com/d_attachment/algorithms/algorithms-19-01070/article_deploy/algorithms-19-01070.pdf#page=14)
gives exact continuous optimization for matroid bases, a class including
partition bases. Its order of information is decisive.

Set PW's first widths to zero. On the two identical items in §7.2, Nature
can take $\alpha=0$ and spend one on whichever late item the buyer names.
The PW value is exactly one, since buying early costs two and one is an
upper bound for buying late. In (1), the value is one half. Moving the
adversary's last choice across the completion changes the answer even for
one group of rank one. The cited [3 December paper](https://doi.org/10.3390/a19121070)
consequently does not imply an exact algorithm for (1).

### 9.2. Other potential overlap

**Absolute and subset budgets.** Write $z_i=D_i\delta_i$ and omit zero
widths from the deviation coordinates. The effective set in (1) is
$$
           0\le z_i\le D_i,\qquad \sum_{i:D_i>0} z_i/D_i\le\Gamma .
$$
[Chassein et al., pp. 2–5](https://arxiv.org/pdf/1701.06064v2#page=2)
study a continuous absolute budget. This is also the distinction between
$U^{\rm C}$ and $U^{\rm AC}$ on GHW p. 2. Take two late items of nominal
zero and widths 1 and 2, with first prices three, $p=\Gamma=1$. Raising
both realized prices to $x$ costs $3x/2$ in relative units and $2x$ in
absolute units. The respective optima are $2/3$ and $1/2$. Equal widths
permit rescaling to an absolute budget. The heterogeneous case is essential
to this distinction.

The final journal version of [Goerigk, Kasperski and Zieliński (GKZ),
p. 5](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=5)
contains our set in the general polyhedral class. Its $U_0^{\rm HP}$ has
an absolute sum bound with caps. Its $U_1^{\rm HP}$ uses unweighted sums
over subsets. [Theorem 9, pp. 15–16](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=15)
and [Theorems 15 and 17, pp. 20–22](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=20)
give important FPTAS precedents with a constant number of the latter
constraints. A heterogeneous relative sum has unequal positive coefficients
in monetary coordinates. Even adding singletons for all the caps to a
subset description can cost $n$ constraints. In relative coordinates the
prices acquire the factors $D_i$. The hypotheses of those FPTAS theorems
therefore do not directly apply. GKZ discuss the remaining budgeted
settings on [p. 29](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=29).
We claim no novelty for polyhedral dualization, monetary discretization
in general, or the use of knapsack dynamic programming.

**LP gap.** [GKZ, Theorems 12–14, pp. 18–20](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf#page=18)
give a factor-two rounding, show tightness of that particular algorithm
and prove a lower bound of $4/3$ on the LP gap. They ask about closing
the interval on p. 20. For nonnegative prices, (15) and its transfer
give the sharp finite-size gap of the relaxation of their (35)–(40).
Indeed LP duality identifies its least late charge with the support
of the price set, in both the integral and relaxed problems. The
single-constraint family (17) attains the bound. Their tightness
example concerns a fixed threshold. Our scan chooses a threshold
from the given optimal LP solution and attains the improved guarantee.
Efficient access to that solution for general uncertainty
depends on the representation, as in their Assumption 1.

**Adjacent models.** [Lhomme et al., pp. 1–3](https://pagesperso.ls2n.fr/~gurevsky-e/articles/TCS2026.pdf#page=1)
study single-stage selection. [Jackiewicz, Kasperski and Zieliński,
pp. 1–2](https://arxiv.org/pdf/2608.15836v1#page=1) start from a complete
selection, require overlap with the second solution and use a budget on
absolute increases. Neither supplies the missing completion-order result.
The prime-isolation precedent of Wojtczak was discussed in §6.

### 9.3. Search trail and limitations

The search included title, problem-name and complexity-term queries,
the first ten results of a Crossref title screen and citation lookups.
The [OpenAlex forward query](https://api.openalex.org/works?filter=cites:W7130550428&select=id,title,doi,publication_date)
returned the single-stage article and PW. The
[Semantic Scholar query](https://api.semanticscholar.org/graph/v1/paper/ARXIV:2602.16465?fields=title,year,citations.title,citations.externalIds)
returned no citing papers, missing both known links. Counts depend
on indexing. The version check for GHW found only v1. For GKZ the
[OpenAlex](https://api.openalex.org/works?filter=cites:W3191883188&per_page=200&select=id,title,doi,publication_date)
and [Semantic Scholar](https://api.semanticscholar.org/graph/v1/paper/DOI:10.1007/s10878-021-00776-4?fields=title,year,citations.title,citations.externalIds)
forward searches yielded 13 and 11 records. This was a metadata
screen. In particular the chapter [Robust Selection Problems](https://doi.org/10.1007/978-3-031-61261-9_6)
was not verified theorem by theorem.

Two earlier conference abstracts also matter. The
[OR 2024 abstract, p. 58](https://or2024.de/wp-content/uploads/2024/08/OR2024-Scientific-Program.pdf#page=58)
describes a polynomial algorithm for representative selection. The
[SIGOPT 2025 abstract, p. 32](https://sigopt2025.uni-siegen.de/Ablaufplan_Programm_SIGOPT2025.pdf#page=32)
also announces hardness results without specifying a fixed budget or
strong hardness. Neither abstract states H, P for general bounded
quotas, or A. The talks may have contained additional results.

Reprocessing the supplied arXiv OAI snapshot for mathematics,
computer science, statistics, economics and electrical engineering/systems
science yielded 20,804 distinct identifiers in the 2–12 December window,
with last observed datestamp 11 December. The broad title/abstract pattern
matched 28 records. There was no direct closure evident in that screen.
A terminology match such as the title of arXiv:2612.14185 concerns
label shift. The query pattern, dates, identifier digest,
matching titles and forward metadata are recorded in `receipts/priority.json`.

The refreshed bundle retains the window summary. The raw OAI cache
was transient. This is a finite screen, with revision lag, partial database coverage and
no access to private submissions. Title and abstract triage can miss
an equivalent theorem stated under a different model. A priority claim
would require a fresh independent search and theorem-level comparison
at submission time.

## 10. Boundaries and open directions

**Table 4. Which conclusions use which assumptions?**

| Change | Consequence | Evidence or limit |
|:--|:--|:--|
| Budget zero or at least $n$ | A deterministic endpoint suffices | §1, price monotonicity |
| All widths equal | Relative spend rescales to absolute spend | §9.2, with width zero treated separately |
| Discrete attack or committed completion | Value can change at budget one | §7.2, two items |
| Separate group budgets | The common charge and optimum change | §7.2, two singleton groups |
| Arbitrary quotas | P can enumerate exponentially many sets | (9), H and A still apply in their stated scopes |
| Fractional early purchases | H relies on binary choices | No transfer of the reduction is asserted |
| Signed stage costs | A multiplicative guarantee can fail | $V<0$ makes (2) impossible |
| Signed widths only | Replace negative widths by zero | Nature can always set that deviation to zero |
| Partial observations or recovery | A different space of replies is required | §§2, 9, no guarantee here |

For example, a single required item with $C=-1$, $c=D=0$ has
$V=-1>(1+\epsilon)V$ for every $\epsilon>0$. In contrast, if only
widths may be negative, setting their deviations to zero increases
prices weakly and frees budget. This proves the normalization in Table 4.
For the sharp examples in (17), full quota makes the fixed first
decision easy to evaluate. At budget one it even makes optimization
easy. At any largest permitted deferred width, buy every larger item
early and on the others take the cheaper of the two nominal stages.
Add that width as an upper bound on the attack. Trying zero and all
widths includes the largest deferred width of an optimal policy.
Thus the tight LP examples do not rely on the complexity of H.

Three questions merit further work, in order of proximity to the results.

1. **Quota dependence.** Can the exponent in P be made independent of
   $P$? Compare a parameter-preserving hardness reduction with an algorithm
   having time $f(P)n^{O(1)}$. The scan alone establishes only XP. A
   separate proposed reduction in the starting material remains outside
   the claims and checks in this note.
2. **Faster approximation.** Can the common price trials be processed
   together? A useful target is subquadratic dependence on
   $1/\epsilon$ in the accelerated scheme while
   preserving exact group masses and an explicit binary policy. Any such
   argument must handle the jump in (10).
3. **Counting distinct widths.** Can P′ be improved to a bound of the
   form $f(d)n^{O(1)}$ for $d=\max_j d_j$? The price list and the mass
   table each allow a factor of order $n^d$. One would need to compress
   both, or show that such a bound is unlikely under a stated
   parameterized complexity assumption.

The present conclusion is restricted to the specified finite selection
game, with known nonnegative costs, a single continuous relative budget,
complete observation of prices and irreversible binary purchases.

## Appendix A. Worst-case costs of the returned policies

The maxima in Table 2 depend on a sample. We now compute the two
worst-case ratios analytically. The result concerns the particular
algorithms and tie rules of §§5.2–5.5. It gives no lower bound on what
a different algorithm could achieve.

**Proposition 10 (policy ratios).** Fix rational $0<\epsilon\le1$. Over
inputs of arbitrary size with $V>0$, write $S_b,S_f$ for the policies
returned by `fptas` and `fast_fptas`. Then
$$
 \sup\frac{J(S_b)}{V}=1+\epsilon,\qquad
 \sup\frac{J(S_f)}{V}=\min\!\left(1+\epsilon,\frac{e}{e-1}\right).
                                                                    \tag{20}
$$
The same suprema hold for the respective charged bounds. For both
lower bounds one can require integer costs, strictly positive widths
and budget one. The second lower bound uses only unit quotas.

*Upper bounds.* Apply (2) to both schemes. At zero budget the static
charge equals $V$. Otherwise the accelerated scheme starts with
$I=\min(U,W)$, where $W$ is the least trimmed certificate charge in
§5.4. Each charge satisfies (16) at its threshold and the all-positive
case uses price zero at $r=0$. Theorem R gives $I\le W\le L_*/a_n\le V/a_n$.
The search keeps or improves $I$, as in `Fast.accelerated_sweep`.
Since $1/a_n\le e/(e-1)$ this proves both upper bounds, even for the
charged amounts.

### A.1. Basic scheme and the last admissible bucket

Take $n\ge6$ with $R=(n+1)/\epsilon$ integral. There are arbitrarily
large such $n$. Put $m=n-2$, $H=R+2$ and $D=mH$. Use one full group
with items in $(C,c,D_i)$ order
$$
          (m(H-6),0,D),\quad(2D,0,D),\quad
          m\text{ copies of }(m,1,1).
$$
Spending one on the second item forces $D+m$ even if both decisions
could see this attack. Deferring everything costs exactly that much.
The static bound is $2mR$ and the bucket sizes are $2m,m,m/2,\ldots$
with cap $K=2R+n+1$.

Full quota forces mass one on every item. At any price the two large
items including the shared charge cost at least $D$. Buying either
early costs strictly more in total, as seen by attacking the remaining
large item or paying both first prices. When both are late their charge
is $\theta+2[D-\theta]_+=D+|D-\theta|$. Each small item needs at least
one bucket even at high prices.

At size $m$ pay $H$ buckets on the shared charge and one on each small
item. This attains the lower bound $D+m^2$ on that grid. Equality forces
$\theta=D$ and both large items late. By (10) the small items are bought
early since each first price fits its single bucket. The coarser grid
costs at least $D+2m^2$. The finer grid needs at least $2H+m=K+1$
buckets and every smaller grid fails too. Since $H>m+4$, the winning
charge is strictly below $2mR$. The actual worst cost equals the charge.
Hence
$$
 \frac{J(S_b)}{V}=\frac{H+m}{H+1}
   =1+\frac{\epsilon(n-3)}{n+1+3\epsilon}\ \longrightarrow\ 1+\epsilon .
                                                                    \tag{21}
$$

**Six-item calculation.** At $n=6$ and $\epsilon=1$, $H=9$,
$D=36$ and $K=21$. Waiting costs $40$. The static choice costs
$56$. At bucket size four the winning split spends nine on price
and four on the small purchases. The payment is $4(9+4)=52$,
and an attack on the second item realizes it. At bucket size two
the large pair alone needs eighteen, leaving three for four small
items. This instance uses the very last exclusion at the cap.

### A.2. Accelerated scheme and the stopping inequality

For an integer $k\ge2$, use the geometric prices of (17) with $k$
in place of $n$. Write $t=D_1$, $B=D_k$ and $L=a_kB$.
Make $k$ groups of quota one. The first group consists of $(t,0,t)$.
In every other group place its primary item $(C_i,0,D_i)$ first and
an alternative $(2B,C_i,t)$ second. Here $C_i=D_i/k$ for $i>1$.
There are $2k-1$ items.

At deviation $1/k$ on every primary, including the singleton, and zero
on alternatives, even a buyer who knows prices in advance pays at least
$$
                 t/k+\sum_{i=2}^k C_i=L .
$$
This bound also applies to (14). Wait on every group. At price $t$ use
late mass one on the singleton and $t/D_i$ on each later primary,
placing the remainder on its alternative. No excess is charged. The
total is $t+\sum_{i>1} C_i(1-t/D_i)=L$. Thus $V=L_*=L$.

To trace the code, the clipped segments in group $i>1$ have an initial
unit price of zero and a remaining marginal price $C_i$, with the
primary preceding the alternative at equality. The fixed-price
relaxation therefore costs
$$
       \theta+[t-\theta]_+
            +\sum_{i=2}^k C_i[1-\theta/D_i]_+ .
$$
It decreases strictly up to $t$ and increases strictly afterwards,
since $\sum_{i>1}C_i/D_i=(k-1)/k$. At $t$ the ordered fill puts all
mass on each primary. Decoding and refilling give late masses $t/D_i$
and early masses $1-t/D_i$ on the primaries, zero on alternatives.
The singleton is entirely late by the equality rule in `relax`.

The thresholds are $1-t/D_j$ for $1\le j\le k$. At the $j$th threshold
all later primaries are bought early. All primaries through $j$ have
scaled late capacity one, with price $D_j$. The certificate costs
$D_j+\sum_{i>j}C_i=B$. The static candidate buys all primaries early
and costs $B$ as well. The code considers it first and keeps it at a
tie. Its actual worst cost is $B$.

To place the stopping boundary at a prescribed tolerance, add to both
stage prices of the singleton the nonnegative amount
$$
                 z=\max\{0,(B-L)/\epsilon-L\}.                     \tag{22}
$$
Its width is unchanged. This adds $z$ to every policy and certificate
above, leaving all choices unchanged. The test $B+z\le(1+\epsilon)(L+z)$
passes, and the returned ratio is exactly
$\min(1+\epsilon,1/a_k)$. Clear the denominator of $z$ by scaling all
prices and widths together. This multiplies every trial price and
cost by the same factor and preserves all comparisons. Letting $k$
increase proves (20). In particular a finite member attains $1+\epsilon$
whenever this is strictly below $e/(e-1)$. $\square$

**Three-item calculation.** Set $k=2$ and $\epsilon=1/3$. The
singleton is $(1,0,1)$ and the pair is $(1,0,2),(4,1,1)$. The uniform
primary attack gives $1/2+1=3/2$. Waiting attains this bound with
late masses one and $(1/2,1/2)$ at price one. In the computed LP
optimum the pair instead has early and late masses of one half on
the primary alone. At threshold zero the certificate buys the second
primary early and pays one for price. At threshold one half it waits
and pays two for price. Both certificates cost two. The static
policy also costs two and is returned. Thus $J/V=4/3$ at three items,
even though the LP optimum is identical to the binary optimum.
This illustrates why the gap in Theorem R and the algorithm's
approximation loss are distinct quantities.

### A.3. Sensitivity checks

**Moving the cap.** In §A.1 take $H=R+1$ and first price $m(H-4)$
on the first large item. This keeps $U=2mR$. Now $2H+m=K-1$, so the
grid of size $m/2$ fits. It attains $D+m^2/2$ by using one bucket for
each small item at $\theta=D$. The full-quota lower bound shows this
beats all coarser grids, and $4H+m>K$ excludes finer grids. Each
small item must be late because $m/2<m$. The actual cost is optimal.

**Changing the segment order.** Reversing each pair in §A.2 gives
the alternative priority at cost $C_i$. The ordered fill then recovers
the waiting certificate at $L+z$ directly. To give the primary strict
priority even in this reversed list, increase each alternative nominal
price by $\eta$, where $0<\eta\le1/(2k)$. The clipped fill, static choice
and stopping test of §A.2 are restored. The exact binary optimum is now
$$
              V=L+z+\eta\sum_{i=2}^k(1-t/D_i).                     \tag{23}
$$
The waiting certificate proves the upper bound. Against waiting put
$(C_i+\eta)/D_i$ on each later primary, the remaining budget on the
singleton and zero on alternatives. The remaining budget is nonnegative
since $\sum_{i>1}\eta/D_i\le(k-1)/(2kt)\le1/k$. Each group pays its
cheapest observed price and the total equals (23).

For an early purchase in group one, the uniform primary attack already
forces $L+z+t(1-1/k)$. For an early purchase in group $i>1$, move that
group's $1/k$ to the singleton, which can take $2/k\le1$. Group $i$
still costs at least $C_i$, and the total is at least $L+z+t/k$.
Both bounds dominate (23) since $(k-1)\eta\le t/k$. Thus one needs
to consider the early decision when proving the lower bound. At
$k=2,z=0,\eta=1/4$, multiplying costs by four gives a waiting cost
$13/2$ yet an early policy costs only $11/2$ against the waiting attack
alone. The six worst policy costs appear in O14-C11. Taking rational
$\eta$ down to zero and clearing denominators preserves the supremum
with strict ordering of the critical pair of segments.

**Follow-up experiments.** After the main study we registered the two
families in `SHARPNESS.md`. The driver `sharpness.py` uses exact
arithmetic and both public solvers on §A.1. Its 48 original and 35
adjacent-cap trials matched (21) and the control, respectively. For
$n=47$ and $\epsilon=1$ the basic policy cost $95/51$ times optimum.
The accelerated method was exact throughout this family.

For §A.2 we checked 70 primary-first trials through $k=64$. In 56
trials the policy consumed the entire tolerance, including examples
with $\epsilon=1/7777$. All 70 reversed ties gave optimal policies.
We also ran 11 positive premiums and checked (23). Together these
trials evaluated 1,272 threshold certificates. In ten more unshifted
instances we set $\epsilon=1/a_k-1-1/10000$. The DP then improved
the incumbent in every case and the resulting policies were optimal.
The additional results in `receipts/sharpness.json` are separate
from the 613 cases of §7. These implementation-specific proofs and
tests are outside the Lean claims of §8.

## Source ledger

Each linked title identifies the PDF used. Pages are physical PDF pages.
The 64 hexadecimal digits below each entry give its SHA-256 digest.
The referenced PDFs are external to the repository.

**GHW.** M. Goerigk, D. Henke and L. Wulf. [The Complexity Landscape of Two-Stage Robust Selection Problems with Budgeted Uncertainty](https://arxiv.org/pdf/2602.16465v1). arXiv:2602.16465v1 (18 February 2026), pp. 2–5, 11–20, 24.\
`3711684a3c303b1d00e860ecaf6715a80b60f7aa8888c1190f0f1eb93328283f`

**PW.** P. Pumkaesorn and A. Witthayapraphakorn. [The Price of Commitment in Two-Stage Robust Combinatorial Optimization with a Shared Uncertainty Budget](https://mdpi-res.com/d_attachment/algorithms/algorithms-19-01070/article_deploy/algorithms-19-01070.pdf). Algorithms 19 (2026), 1070, [DOI 10.3390/a19121070](https://doi.org/10.3390/a19121070), pp. 1–2, 5, 14, 34.\
`3fc8fad3ec7c700def10675e9e98872ae8720ed98d0b1c1ace0cac4bb5869719`

**GKZ.** M. Goerigk, A. Kasperski and P. Zieliński. [Robust two-stage combinatorial optimization problems under convex second-stage cost uncertainty](https://link.springer.com/content/pdf/10.1007/s10878-021-00776-4.pdf). Journal of Combinatorial Optimization 43 (2022), 497–527, [DOI 10.1007/s10878-021-00776-4](https://doi.org/10.1007/s10878-021-00776-4), pp. 5, 15–16, 18–22, 28–29.\
`ebf0958e1bf42b81faaac6c25edaa5767ed9e733c4283da6346c77dd70ed0895`

**GLW.** M. Goerigk, S. Lendl and L. Wulf. [Two-Stage Robust Optimization Problems with Two-Stage Uncertainty](https://arxiv.org/pdf/2104.03043v3). arXiv:2104.03043v3 (2021), pp. 2–4.\
`b34635654c8a12f4279d6c88f2f52779a0ddb6651a9e023e7847c1708814222d`

**CGKZ.** A. Chassein, M. Goerigk, A. Kasperski and P. Zieliński. [On Recoverable and Two-Stage Robust Selection Problems with Budgeted Uncertainty](https://arxiv.org/pdf/1701.06064v2). arXiv:1701.06064v2 (2017), pp. 2–5.\
`dba63fe7727f2c5e4d4b7de2a711d8f6b44b7762181873ca5ab4cda88b01b453`

**JKZ.** M. Jackiewicz, A. Kasperski and P. Zieliński. [Recoverable robust representatives selection problem under interval continuous budgeted uncertainty](https://arxiv.org/pdf/2608.15836v1). arXiv:2608.15836v1 (2026), pp. 1–2.\
`77012800fab291d82bcbcf99038b83a4a9eff33d13a39f9247b22b292a3348b1`

**LBGKP.** A. Lhomme, N. Brauner, E. Gurevsky, M. Y. Kovalyov and E. Pesch. [Robust single-stage selection problems with budgeted uncertainty](https://pagesperso.ls2n.fr/~gurevsky-e/articles/TCS2026.pdf). Theoretical Computer Science 1087 (2026), 116269, [DOI 10.1016/j.tcs.2026.116269](https://doi.org/10.1016/j.tcs.2026.116269), pp. 1–3, 10.\
`3c097b10fe92b8cb2cf52bcddc9ab584db4b4a1903ecb9854f65e566092a728b`

**W.** D. Wojtczak. [On Strong NP-Completeness of Rational Problems](https://arxiv.org/pdf/1802.09465v1). arXiv:1802.09465v1 (2018), pp. 5, 8–11.\
`cd16c7dc320034a5c18322b591bcf6167748ea3bc880c3cf99a94257d8d2f7a0`

**X3C.** A. C. Gilbert. [Algorithms for sparse analysis, Lecture II, Hardness results for sparse approximation problems](https://www.ias.edu/sites/default/files/math/wam/2011/AGlect2.pdf). Institute for Advanced Study, lecture slides, p. 4.\
`5b0b683694e0f80d514ae25822d8e92de73605f7837e269b16ee0f6ac4e78709`

**HET.** M. L. Hetland. [A brief note on FPTAS and strong NP-hardness](https://folk.idi.ntnu.no/mlh/algkon/complexity.pdf). 30 March 2012, p. 1.\
`8c7602f7b33c5a3b87c284070743ffda399495c69e082a218e39fbc04112d15b`

**OR24.** M. Goerigk, D. Henke and L. Wulf. [On Two-Stage Robust Representative Selection Problems with Budgeted Uncertainty](https://or2024.de/wp-content/uploads/2024/08/OR2024-Scientific-Program.pdf). OR 2024 scientific program, abstract, p. 58.\
`26e0c3b34e75930ae9e901f489ac5f15ef2f414335dfc585ff49be389e77176d`

**SIG25.** D. Henke, M. Goerigk and L. Wulf. [On Two-Stage Robust Selection Problems with Budgeted Uncertainty](https://sigopt2025.uni-siegen.de/Ablaufplan_Programm_SIGOPT2025.pdf). SIGOPT 2025 scientific program, abstract, p. 32.\
`90078db6255e4559e2261049e650e470ecb64405743c7dfe9e87ff050cd6b44f`

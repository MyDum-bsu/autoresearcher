"""Exact rational & integer Lean 4 certificate emitters for certified AlphaEvolve witnesses.

Fail-closed & provenance-honesty contract (P1-8):
  - NO emitter may produce a Lean 4 certificate for an uncertified/failed witness.
  - Hadamard PAF and Ramsey coloring certificates encode the ACTUAL witness data (sequences /
    adjacency matrix) and prove the witness property directly in Lean 4's kernel via `by decide`
    (total structural recursion, zero `native_decide`, zero `partial`, zero `sorry`).
  - Delsarte and Frankl certificates explicitly declare their provenance scope
    (`lean_rational_sample_check_plus_external_sturm` / `lean_rational_grid_check_only`)
    and state that continuous-domain positivity beyond sampled/grid points requires an
    in-Lean Sturm/interval proof.
"""

from __future__ import annotations

import math
from fractions import Fraction
from typing import Any


def _frac_to_lean_q(f: Fraction) -> str:
    if f.denominator == 1:
        return f"({f.numerator} : ℚ)"
    return f"(({f.numerator} : ℚ) / {f.denominator})"


def _count_k_cliques_adj(adj_rows: list[list[bool]], k: int, want_red: bool) -> int:
    n = len(adj_rows)
    masks = [0] * n
    for u in range(n):
        row = adj_rows[u]
        for v in range(n):
            if u != v and (bool(row[v]) is want_red):
                masks[u] |= 1 << v

    def rec(candidates: int, depth: int) -> int:
        if depth <= 0:
            return 1
        if depth == 1:
            return candidates.bit_count()
        if candidates.bit_count() < depth:
            return 0
        total = 0
        c = candidates
        while c:
            lsb = c & -c
            v = lsb.bit_length() - 1
            c ^= lsb
            nxt = c & masks[v]
            if nxt.bit_count() >= depth - 1:
                total += rec(nxt, depth - 1)
        return total

    return rec((1 << n) - 1, k)


def emit_delsarte_lean_cert(cert: dict[str, Any], dim: int) -> str:
    """Emit a Lean 4 rational sample-point & bound-arithmetic check for a Delsarte polynomial.

    Provenance scope: `lean_rational_sample_check_plus_external_sturm`.
    Continuous-domain nonpositivity on [-1, 1/2] beyond the 5 sampled rational points is
    checked externally via SymPy exact QQ[x] Sturm sequences and requires an in-Lean
    Sturm/interval proof for full kernel closure.
    """
    if not cert.get("sturm_root_verified"):
        raise ValueError("refusing to emit Delsarte Lean certificate without Sturm verification")

    coeffs_raw: list[str] = cert.get("gegenbauer_coeffs", [])
    mono_raw: list[str] = cert.get("monomial_coeffs", [])
    if not coeffs_raw or not mono_raw:
        raise ValueError("missing Gegenbauer or monomial coefficients in Delsarte certificate")

    coeffs = [Fraction(c) for c in coeffs_raw]
    monos = [Fraction(a) for a in mono_raw]
    f_at_1 = Fraction(cert["f_at_1"])
    bound_q = Fraction(cert["delsarte_bound_exact"])
    bound_floor = int(cert["delsarte_bound_floor"])
    sturm_roots = int(cert.get("sturm_root_count_m1_half", 0))
    if sturm_roots != 0:
        raise ValueError(f"refusing to emit Delsarte Lean cert with {sturm_roots} roots on [-1, 1/2]")

    coeff_defs = "\n".join(
        f"def c{i} : ℚ := {_frac_to_lean_q(c)}" for i, c in enumerate(coeffs)
    )
    mono_defs = "\n".join(
        f"def a{i} : ℚ := {_frac_to_lean_q(a)}" for i, a in enumerate(monos)
    )
    poly_terms: list[str] = []
    for i in range(len(monos)):
        if i == 0:
            poly_terms.append("a0")
        elif i == 1:
            poly_terms.append("a1 * t")
        else:
            poly_terms.append(f"a{i} * t ^ {i}")
    poly_body = " + ".join(poly_terms)

    nonneg_lemmas = "\n".join(
        f"lemma c{i}_nonneg : (0 : ℚ) ≤ c{i} := by unfold c{i}; norm_num"
        for i in range(len(coeffs))
    )
    sum_expr = " + ".join(f"c{i}" for i in range(len(coeffs)))
    c_names = " ".join(f"c{i}" for i in range(len(coeffs)))
    a_names = " ".join(f"a{i}" for i in range(len(monos)))

    return f"""import Mathlib.Tactic.NormNum

/-! Auto-generated rational Delsarte kissing-number sample & bound check (dimension d = {dim}).
    Certificate scope: lean_rational_sample_check_plus_external_sturm.
    Exact rational bound: f(1) / c_0 = {bound_q} (floor = {bound_floor}).

    What IS proved in the Lean 4 kernel below:
      - Exact Gegenbauer coefficients c_0 > 0, c_k >= 0 and sum(c_k) = fAtOne
      - Expanded polynomial delsartePoly (t : ℚ) matching delsartePoly 1 = fAtOne
      - Rational sign checks at 5 sample points in [-1, 1/2]: -1, -1/2, 0, 1/4, 1/2
      - Exact rational Delsarte ratio f(1) / c_0 = {bound_q} <= {bound_floor + 1}

    What is EXTERNAL (not yet proved in-Lean):
      - Continuous-domain nonpositivity f(t) <= 0 for ALL real t in [-1, 1/2] beyond the
        5 sampled points was audited externally via SymPy exact QQ[x] Sturm sequence
        (sturm_root_count_on_[-1, 1/2] = {sturm_roots}) and requires an in-Lean Sturm/interval
        proof for full continuous-domain kernel closure. -/

namespace V6Cert.DelsarteD{dim}

{coeff_defs}

{mono_defs}

/-- Explicit expanded Delsarte auxiliary polynomial f(t) = sum_k c_k P_k^(d)(t) over ℚ. -/
def delsartePoly (t : ℚ) : ℚ := {poly_body}

def fAtOne : ℚ := {_frac_to_lean_q(f_at_1)}
def delsarteBound : ℚ := fAtOne / c0

{nonneg_lemmas}

lemma c0_pos : (0 : ℚ) < c0 := by
  unfold c0
  norm_num

lemma coeff_sum_eq_fAtOne : {sum_expr} = fAtOne := by
  unfold {c_names} fAtOne
  norm_num

theorem delsartePoly_at_one : delsartePoly 1 = fAtOne := by
  unfold delsartePoly {a_names} fAtOne
  norm_num

theorem delsartePoly_at_neg_one_neg : delsartePoly (-1) < 0 := by
  unfold delsartePoly {a_names}
  norm_num

theorem delsartePoly_at_neg_half_nonpos : delsartePoly (-1 / 2) ≤ 0 := by
  unfold delsartePoly {a_names}
  norm_num

theorem delsartePoly_at_zero_nonpos : delsartePoly 0 ≤ 0 := by
  unfold delsartePoly {a_names}
  norm_num

theorem delsartePoly_at_quarter_nonpos : delsartePoly (1 / 4) ≤ 0 := by
  unfold delsartePoly {a_names}
  norm_num

theorem delsartePoly_at_half_neg : delsartePoly (1 / 2) < 0 := by
  unfold delsartePoly {a_names}
  norm_num

theorem delsarte_rational_sample_bound_check :
    delsartePoly (-1) < 0 ∧
    delsartePoly (-1 / 2) ≤ 0 ∧
    delsartePoly 0 ≤ 0 ∧
    delsartePoly (1 / 4) ≤ 0 ∧
    delsartePoly (1 / 2) < 0 ∧
    delsarteBound = {_frac_to_lean_q(bound_q)} ∧
    delsarteBound ≤ ({bound_floor + 1} : ℚ) := by
  refine ⟨delsartePoly_at_neg_one_neg, delsartePoly_at_neg_half_nonpos,
    delsartePoly_at_zero_nonpos, delsartePoly_at_quarter_nonpos, delsartePoly_at_half_neg, ?_, ?_⟩
  · unfold delsarteBound fAtOne c0; norm_num
  · unfold delsarteBound fAtOne c0; norm_num

end V6Cert.DelsarteD{dim}
"""


def emit_robust_polytope_lean_cert(cert: dict[str, Any]) -> str:
    """Emit a Lean 4 rational bound summary certificate for certified ARO witnesses."""
    if not cert.get("exact_rational_verified"):
        raise ValueError("refusing to emit robust polytope Lean cert for uncertified witness")
    lower = Fraction(cert["lower_bound"])
    upper = Fraction(cert["upper_bound"])
    gap = upper - lower
    intercept = Fraction(cert["intercept_b"])
    slopes = [Fraction(s) for s in cert.get("slopes_y", [])]
    slope_defs = "\n".join(
        f"def y{i} : ℚ := {_frac_to_lean_q(s)}" for i, s in enumerate(slopes)
    )
    return f"""import Mathlib.Tactic.NormNum

/-! Auto-generated exact rational two-sided [L, U] robust optimization bound summary
    (dim = {cert.get("dim")}, budget = {cert.get("budget")}).
    Certificate scope: lean_rational_bound_summary_plus_python_vertex_check. -/

namespace V6Cert.RobustPolytope

def interceptB : ℚ := {_frac_to_lean_q(intercept)}
{slope_defs}
def dualLower : ℚ := {_frac_to_lean_q(lower)}
def primalUpper : ℚ := {_frac_to_lean_q(upper)}
def adaptivityGap : ℚ := primalUpper - dualLower

theorem weak_duality_cert : dualLower ≤ primalUpper := by
  unfold dualLower primalUpper
  norm_num

theorem adaptivity_gap_exact : adaptivityGap = {_frac_to_lean_q(gap)} := by
  unfold adaptivityGap primalUpper dualLower
  norm_num

end V6Cert.RobustPolytope
"""


def emit_frankl_lean_cert(cert: dict[str, Any]) -> str:
    """Emit an honest Lean 4 rational grid-check certificate for a Frankl/Gilmer threshold.

    Provenance scope: `lean_rational_grid_check_only`.
    Explicitly states that continuous-domain validity of H(x + y - x*y) >= (H(x) + H(y)) / 2
    on all of (0, p]^2 beyond the finite rational grid requires an in-Lean interval/analytic proof.
    """
    if not cert.get("certified_gilmer_condition"):
        raise ValueError("refusing to emit Frankl Lean cert for uncertified threshold")
    p = Fraction(cert["candidate_p"])
    min_ratio_lo = Fraction(cert["min_entropy_ratio_lo"])
    if min_ratio_lo < Fraction(1):
        raise ValueError("refusing to emit Frankl Lean cert with min_entropy_ratio_lo < 1")
    return f"""import Mathlib.Tactic.NormNum

/-! Auto-generated exact rational Frankl / Gilmer threshold & finite-grid check.
    Certificate scope: lean_rational_grid_check_only.

    What IS proved in the Lean 4 kernel below:
      - 0 < candidateP < 1/2
      - Exact Gilmer diagonal quadratic inequality candidateP^2 - 3*candidateP + 1 >= 0
        (equivalently 2*candidateP - candidateP^2 <= 1 - candidateP)
      - Recorded finite rational grid lower bound minGridEntropyRatioLo >= 1

    What is EXTERNAL (not yet proved in-Lean):
      - Exact Fraction interval arithmetic verified H(x + y - x*y) >= (H(x) + H(y)) / 2
        only on a finite rational grid in (0, candidateP]^2; continuous-domain positivity
        beyond the sampled rational grid points requires an in-Lean interval/analytic proof. -/

namespace V6Cert.FranklEntropy

def candidateP : ℚ := {_frac_to_lean_q(p)}
def minGridEntropyRatioLo : ℚ := {_frac_to_lean_q(min_ratio_lo)}

theorem candidateP_in_unit_half : (0 : ℚ) < candidateP ∧ candidateP < (1 : ℚ) / 2 := by
  unfold candidateP
  norm_num

theorem gilmer_diagonal_poly_nonneg :
    candidateP ^ 2 - 3 * candidateP + 1 ≥ (0 : ℚ) := by
  unfold candidateP
  norm_num

theorem gilmer_union_symmetry_bound :
    2 * candidateP - candidateP ^ 2 ≤ 1 - candidateP := by
  unfold candidateP
  norm_num

theorem frankl_rational_grid_check :
    (0 : ℚ) < candidateP ∧
    candidateP < (1 : ℚ) / 2 ∧
    candidateP ^ 2 - 3 * candidateP + 1 ≥ (0 : ℚ) ∧
    (1 : ℚ) ≤ minGridEntropyRatioLo := by
  refine ⟨?_, ?_, gilmer_diagonal_poly_nonneg, ?_⟩
  · unfold candidateP; norm_num
  · unfold candidateP; norm_num
  · unfold minGridEntropyRatioLo; norm_num

end V6Cert.FranklEntropy
"""


def emit_combinatorial_lean_cert(cert: dict[str, Any], name: str = "CombinatorialWitness") -> str:
    """Emit a kernel-checked Lean 4 Hadamard PAF certificate proved via `by decide`.

    Certificate scope: `lean_kernel_complete_witness_check`.
    Encodes the actual 4 +/-1 sequences and computes `pafEnergy blockLen seqs = 0` directly
    inside Lean 4's kernel (zero hardcoded energy constants, zero `native_decide`, zero `partial`).
    """
    energy = int(cert.get("exact_energy", -1))
    order = int(cert.get("order", 0))
    block_len = int(cert.get("block_len", 0))
    if energy != 0 or not cert.get("exact_integer_verified"):
        raise ValueError("refusing to emit Hadamard PAF Lean certificate when exact_energy != 0")
    seqs = cert.get("sequences")
    if not isinstance(seqs, list) or len(seqs) != 4:
        raise ValueError("Hadamard PAF Lean certificate requires exactly 4 explicit +/-1 sequences")
    if block_len <= 0:
        block_len = len(seqs[0])
    if order != 4 * block_len:
        raise ValueError(f"Hadamard order {order} != 4 * block_len ({4 * block_len})")

    norm_seqs: list[list[int]] = []
    for k, seq in enumerate(seqs):
        vals = [int(v) for v in seq]
        if len(vals) != block_len or any(v not in (-1, 1) for v in vals):
            raise ValueError(f"Hadamard sequence {k} must have length {block_len} with +/-1 entries")
        norm_seqs.append(vals)

    # Independent pre-emission recomputation check.
    recomp_energy = 0
    for s in range(1, block_len):
        paf = sum(
            sum(seq[i] * seq[(i + s) % block_len] for i in range(block_len))
            for seq in norm_seqs
        )
        recomp_energy += paf * paf
    if recomp_energy != 0:
        raise ValueError(f"Hadamard sequences failed independent PAF energy check: energy={recomp_energy}")

    seq_defs = "\n".join(
        f"def seq{k} : List Int := [{', '.join(str(v) for v in s)}]"
        for k, s in enumerate(norm_seqs)
    )
    return f"""/-! Auto-generated kernel-checked Hadamard periodic-autocorrelation witness
    (order = {order}, block_len = {block_len}).
    Certificate scope: lean_kernel_complete_witness_check.
    Lean 4's kernel directly computes `isSignSeq` and `pafEnergy` on the actual sequences
    via total structural recursion and `by decide` (pure kernel reduction, zero compiler-trust axioms). -/

namespace V6Cert.{name}

def blockLen : Nat := {block_len}
def witnessOrder : Nat := 4 * blockLen

{seq_defs}
def seqs : List (List Int) := [seq0, seq1, seq2, seq3]

def isSignSeq (n : Nat) (xs : List Int) : Bool :=
  xs.length == n && xs.all (fun x => x == 1 || x == -1)

def shiftPaf (xs : List Int) (s : Nat) : Int :=
  let n := xs.length
  (List.range n).foldl (fun acc i =>
    acc + xs.getD i 0 * xs.getD ((i + s) % n) 0) 0

def pafAtShift (ss : List (List Int)) (s : Nat) : Int :=
  ss.foldl (fun acc xs => acc + shiftPaf xs s) 0

def pafEnergy (n : Nat) (ss : List (List Int)) : Int :=
  (List.range (n - 1)).foldl (fun acc idx =>
    let p := pafAtShift ss (idx + 1)
    acc + p * p) 0

theorem valid_sign_sequences :
    seqs.length = 4 ∧ seqs.all (isSignSeq blockLen) = true := by
  decide

theorem witness_zero_autocorrelation_energy : pafEnergy blockLen seqs = 0 := by
  decide

end V6Cert.{name}
"""


def emit_ramsey_lean_cert(cert: dict[str, Any]) -> str:
    """Emit a kernel-checked Lean 4 Ramsey 2-coloring certificate proved via `by decide`.

    Certificate scope: `lean_kernel_complete_witness_check`.
    Encodes the actual N x N symmetric boolean adjacency matrix `redAdj` and proves
    `isValidSymmetricAdj numVertices redAdj = true` and
    `hasMonoClique redAdj ramseyR ramseyS = false` directly inside Lean 4's kernel
    via total structural recursion and `by decide` (zero hardcoded clique counts).
    """
    if not cert.get("exact_integer_verified"):
        raise ValueError("refusing to emit Ramsey Lean certificate for witness with monochromatic cliques")
    r = int(cert["ramsey_r"])
    s = int(cert["ramsey_s"])
    n = int(cert["num_vertices"])
    if int(cert.get("red_cliques", -1)) != 0 or int(cert.get("blue_cliques", -1)) != 0:
        raise ValueError("refusing to emit Ramsey Lean certificate with nonzero cliques")

    adj_rows = cert.get("red_adj_rows")
    if not isinstance(adj_rows, list) or len(adj_rows) != n:
        raise ValueError(f"Ramsey Lean certificate requires explicit {n}x{n} red_adj_rows witness matrix")
    norm_rows: list[list[bool]] = []
    for i, row in enumerate(adj_rows):
        if not isinstance(row, list) or len(row) != n:
            raise ValueError(f"Ramsey red_adj_rows[{i}] must have length {n}")
        norm_rows.append([bool(x) for x in row])
    for i in range(n):
        if norm_rows[i][i]:
            raise ValueError(f"Ramsey red_adj_rows diagonal [{i}][{i}] must be False")
        for j in range(i + 1, n):
            if norm_rows[i][j] != norm_rows[j][i]:
                raise ValueError(f"Ramsey red_adj_rows must be symmetric at ({i}, {j})")

    if _count_k_cliques_adj(norm_rows, r, True) != 0 or _count_k_cliques_adj(norm_rows, s, False) != 0:
        raise ValueError("Ramsey red_adj_rows failed independent clique-freedom check")

    row_lits = [
        "  [" + ", ".join("true" if cell else "false" for cell in row) + "]"
        for row in norm_rows
    ]
    adj_lit = "[\n" + ",\n".join(row_lits) + "\n]"

    return f"""/-! Auto-generated kernel-checked Ramsey ({r}, {s}) lower-bound witness on N = {n} vertices.
    Certificate scope: lean_kernel_complete_witness_check.
    Lean 4's kernel directly verifies matrix symmetry/irreflexivity and proves
    `hasMonoClique redAdj ramseyR ramseyS = false` on the actual 2-coloring via
    total structural recursion and `by decide` (pure kernel reduction, zero compiler-trust axioms). -/

namespace V6Cert.RamseyR{r}S{s}N{n}

def ramseyR : Nat := {r}
def ramseyS : Nat := {s}
def numVertices : Nat := {n}

def redAdj : List (List Bool) :=
{adj_lit}

def isRed (adj : List (List Bool)) (u v : Nat) : Bool :=
  (adj.getD u []).getD v false

def isColorEdge (adj : List (List Bool)) (wantRed : Bool) (u v : Nat) : Bool :=
  u != v && (isRed adj u v == wantRed)

def tails : List Nat → List (Nat × List Nat)
  | [] => []
  | v :: rest => (v, rest) :: tails rest

def hasCliqueIn (adj : List (List Bool)) (wantRed : Bool) : Nat → List Nat → Bool
  | 0, _ => true
  | 1, cands => !cands.isEmpty
  | k + 1, cands =>
    (tails cands).any (fun p =>
      let nextCands := p.2.filter (fun w => isColorEdge adj wantRed p.1 w)
      hasCliqueIn adj wantRed k nextCands)

def hasMonoClique (adj : List (List Bool)) (r s : Nat) : Bool :=
  let verts := List.range adj.length
  hasCliqueIn adj true r verts || hasCliqueIn adj false s verts

def isValidSymmetricAdj (n : Nat) (adj : List (List Bool)) : Bool :=
  adj.length == n &&
  (List.range n).all (fun i =>
    let row := adj.getD i []
    row.length == n &&
    !row.getD i false &&
    (List.range n).all (fun j => row.getD j false == isRed adj j i))

theorem valid_coloring_matrix : isValidSymmetricAdj numVertices redAdj = true := by
  decide

theorem ramsey_clique_free_witness : hasMonoClique redAdj ramseyR ramseyS = false := by
  decide

end V6Cert.RamseyR{r}S{s}N{n}
"""


def emit_lonely_runner_lean_cert(cert: dict[str, Any]) -> str:
    """Emit a Lean 4 rational witness theorem verifying fixed-integer distances |t* * v_i - k_i| >= 1/n.

    Provenance scope: `fixed_integer_distance_witness_only`.
    Checks each moving speed against its chosen nearest integer k_i at a single witness time t*;
    does NOT prove universal quantification over all integers k or all velocity tuples.
    """
    if not cert.get("exact_rational_verified"):
        raise ValueError("refusing to emit Lonely Runner Lean certificate for uncertified instance")
    n = int(cert["n_runners"])
    t_star = Fraction(cert["witness_time"])
    speeds = [int(v) for v in cert["velocities"]]
    checks: list[str] = []
    for idx, v in enumerate(speeds):
        prod = t_star * v
        k_near = math.floor(prod + Fraction(1, 2))
        checks.append(
            f"theorem runner_{idx}_lonely : ((1 : ℚ) / {n}) ≤ |witnessTime * ({v} : ℚ) - ({k_near} : ℚ)| := by\n"
            f"  unfold witnessTime\n"
            f"  norm_num"
        )
    checks_src = "\n\n".join(checks)
    return f"""import Mathlib.Tactic.NormNum

/-! Auto-generated exact rational Lonely Runner witness for n = {n} runners.
    Certificate scope: fixed_integer_distance_witness_only.
    Verifies each moving velocity v_i satisfies |t* * v_i - k_i| >= 1/{n} at t* = {t_star}
    for fixed chosen integers k_i (does NOT prove universal quantification over all integers k
    or the general Lonely Runner conjecture). -/

namespace V6Cert.LonelyRunnerN{n}

def witnessTime : ℚ := {_frac_to_lean_q(t_star)}

{checks_src}

end V6Cert.LonelyRunnerN{n}
"""


def emit_erdos36_lean_cert(cert: dict[str, Any]) -> str:
    """Emit a Lean 4 rational certificate for an exact-mean-1/2 Erdos #36 step-function witness."""
    if not cert.get("exact_rational_verified"):
        raise ValueError("refusing to emit Erdos #36 Lean cert for uncertified witness")
    bins_q = [Fraction(x) for x in cert.get("step_values", [])]
    if not bins_q:
        raise ValueError("missing step_values in Erdos #36 cert")
    n = len(bins_q)
    if sum(bins_q, Fraction(0)) != Fraction(n, 2):
        raise ValueError("Erdos #36 step_values do not have exact mean 1/2")
    defs = "\n".join(f"def f{i} : ℚ := {_frac_to_lean_q(q)}" for i, q in enumerate(bins_q))
    names = " ".join(f"f{i}" for i in range(n))
    sum_expr = " + ".join(f"f{i}" for i in range(n))
    return f"""import Mathlib.Tactic.NormNum

/-! Auto-generated exact rational Erdos #36 step-function upper-bound witness ({n} bins).
    Certificate scope: lean_rational_mean_check_plus_python_convolution.
    Exact rational mean = 1/2; exact max overlap = {cert.get("exact_max_overlap")}. -/

namespace V6Cert.Erdos36B{n}

{defs}

theorem exact_mean_half : ({sum_expr}) / ({n} : ℚ) = (1 : ℚ) / 2 := by
  unfold {names}
  norm_num

end V6Cert.Erdos36B{n}
"""

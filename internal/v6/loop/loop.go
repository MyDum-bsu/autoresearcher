package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"autoresearcher/internal/novelty"
	roi "autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/tactics"
	"autoresearcher/internal/v6/telemetry"
	"autoresearcher/internal/v6/tracks"
)

// Options configures `ar-v6 loop`.
type Options struct {
	Literature  novelty.Literature
	Track       string
	MaxWaves    int
	Infinite    bool
	TelemetryDB string
	StopFile    string
	DryRun      bool
	OutDir      string
	RunID       string
}

// WaveResult records the outcome of one orchestrated discovery wave.
type WaveResult struct {
	Wave                  int     `json:"wave"`
	Track                 string  `json:"track"`
	ProblemID             string  `json:"problem_id"`
	ProblemTitle          string  `json:"problem_title"`
	Strategy              string  `json:"strategy,omitempty"`
	Evaluator             string  `json:"evaluator"`
	DryRun                bool    `json:"dry_run"`
	DNDChecked            bool    `json:"dnd_checked"`
	BestFitness           float64 `json:"best_fitness,omitempty"`
	Certified             bool    `json:"certified"`
	PrunedBranches        int     `json:"pruned_branches,omitempty"`
	TacticCascadeAttempts int     `json:"tactic_cascade_attempts,omitempty"`
	TacticCascadeHits     int     `json:"tactic_cascade_hits,omitempty"`
	SorryBefore           int     `json:"sorry_before,omitempty"`
	SorryAfter            int     `json:"sorry_after,omitempty"`
	ApolloTargetFile      string  `json:"apollo_target_file,omitempty"`
	ApolloOutputFile      string  `json:"apollo_output_file,omitempty"`
	PublishedDir          string  `json:"published_dir,omitempty"`
	Status                string  `json:"status"`
	ElapsedMS             int64   `json:"elapsed_ms"`
}

// Summary aggregates all completed waves for a loop invocation.
type Summary struct {
	RunID          string       `json:"run_id"`
	Track          string       `json:"track"`
	DryRun         bool         `json:"dry_run"`
	StoppedByFile  bool         `json:"stopped_by_file"`
	WavesCompleted int          `json:"waves_completed"`
	Waves          []WaveResult `json:"waves"`
}

// Run executes the infinite/bounded track discovery loop with fail-closed DND gating
// and graceful stop-file pausing.
func Run(ctx context.Context, opts Options) (Summary, error) {
	if opts.Track == "" {
		return Summary{}, errors.New("--track is required (track1..track5)")
	}
	if !opts.Infinite && opts.MaxWaves <= 0 {
		opts.MaxWaves = 1
	}
	if opts.RunID == "" {
		opts.RunID = fmt.Sprintf("loop-%s-%d", opts.Track, time.Now().UTC().Unix())
	}

	reg, err := tracks.LoadDNDRegistry("")
	if err != nil {
		return Summary{}, err
	}
	cat, err := tracks.LoadCatalog("")
	if err != nil {
		return Summary{}, err
	}
	tp, err := cat.GetTrack(opts.Track)
	if err != nil {
		return Summary{}, err
	}
	var openProblems []tracks.Problem
	for _, p := range tp.Problems {
		if strings.EqualFold(p.Status, "open") || p.Status == "" {
			openProblems = append(openProblems, p)
		}
	}
	if len(openProblems) == 0 {
		return Summary{}, fmt.Errorf("track %s has no open problems", opts.Track)
	}
	sort.SliceStable(openProblems, func(i, j int) bool {
		if openProblems[i].Priority != openProblems[j].Priority {
			return openProblems[i].Priority < openProblems[j].Priority
		}
		return openProblems[i].ID < openProblems[j].ID
	})

	var ledger *roi.Store
	if !opts.DryRun {
		if opts.TelemetryDB == "" {
			opts.TelemetryDB = roi.DefaultDB
		}
		opts.TelemetryDB, err = filepath.Abs(opts.TelemetryDB)
		if err != nil {
			return Summary{}, err
		}
		ledger, err = roi.Open(opts.TelemetryDB)
		if err != nil {
			return Summary{}, err
		}
		defer ledger.Close()
		if opts.Literature == nil {
			opts.Literature = novelty.NewArXiv()
		}
	}
	var store *telemetry.Store
	if opts.TelemetryDB != "" {
		store, err = telemetry.Open(opts.TelemetryDB)
		if err != nil {
			return Summary{}, err
		}
	}

	repoRoot, pyBin, err := tactics.FindRepoRootAndPython()
	if err != nil {
		return Summary{}, err
	}
	outDir := opts.OutDir
	if outDir == "" {
		outDir = filepath.Join(repoRoot, "out", "loops", opts.Track)
	}

	sum := Summary{
		RunID:  opts.RunID,
		Track:  opts.Track,
		DryRun: opts.DryRun,
		Waves:  []WaveResult{},
	}

	for wave := 1; opts.Infinite || wave <= opts.MaxWaves; wave++ {
		if ctx.Err() != nil {
			return sum, ctx.Err()
		}
		if opts.StopFile != "" {
			if _, serr := os.Stat(opts.StopFile); serr == nil {
				sum.StoppedByFile = true
				return sum, nil
			}
		}

		prob := openProblems[(wave-1)%len(openProblems)]
		t0 := time.Now()

		strategy := prob.Strategy
		if strategy == "" {
			if prob.Evaluator == "lean_proof_search" {
				strategy = "lean_proof_search"
			} else {
				strategy = "evolutionary_witness"
			}
		}

		wr := WaveResult{
			Wave:         wave,
			Track:        opts.Track,
			ProblemID:    prob.ID,
			ProblemTitle: prob.Title,
			Strategy:     strategy,
			Evaluator:    prob.Evaluator,
			DryRun:       opts.DryRun,
			DNDChecked:   true,
			Status:       "completed",
		}

		if opts.DryRun {
			dnd, err := reg.CheckDup(prob.ID + " " + prob.Title)
			if err != nil {
				return sum, err
			}
			if dnd.Blocked {
				return sum, fmt.Errorf("HARD STOP: %s matched %s", prob.ID, dnd.EntryID)
			}
			wr.Status = "dry_run_ok"
			wr.ElapsedMS = time.Since(t0).Milliseconds()
			if store != nil {
				// P1-10: dry-run MUST NOT log a proved unit or set comparator_pass=true!
				_, lerr := store.LogEvent(ctx, telemetry.Event{
					RunID:          opts.RunID,
					Track:          opts.Track,
					ProblemID:      prob.ID,
					Wave:           wave,
					Stage:          "loop_dry_run",
					LemmaName:      prob.ID,
					PassAtK:        0.0,
					ReplLatencyMS:  float64(wr.ElapsedMS),
					ComparatorPass: false,
					Notes:          "dnd=clear strategy=" + strategy + " evaluator=" + prob.Evaluator,
				})
				if lerr != nil {
					return sum, lerr
				}
			}
			sum.Waves = append(sum.Waves, wr)
			sum.WavesCompleted = wave
			continue
		}

		candidate := novelty.Candidate{ProblemID: prob.ID, Title: prob.Title, Keywords: prob.Tags[:min(2, len(prob.Tags))]}
		gate, err := ledger.Screen(ctx, reg, opts.Track, candidate, opts.Literature)
		if err != nil {
			return sum, err
		}
		if gate.Verdict != novelty.Pass {
			return sum, fmt.Errorf("HARD STOP: %s %s (%s)", prob.ID, gate.Verdict, gate.Reason)
		}
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		computeStart := time.Now()
		waveDir := filepath.Join(outDir, fmt.Sprintf("wave_%03d_%s", wave, prob.ID))
		if err := os.MkdirAll(waveDir, 0o755); err != nil {
			return sum, err
		}

		// P1-7: Analytic / symbolic formal conjectures execute the real APOLLO tactic cascade runner
		// (engine/v6/apollo_cascade.py) on a per-problem Lean 4 target file or generated skeleton,
		// logging real tactic_cascade_attempts, hits, repl_latency_ms, sorry_before/after, and comparator_pass=false.
		if strategy == "lean_proof_search" || prob.Evaluator == "lean_proof_search" {
			targetLean, lerr := resolveOrGenerateProofSearchLean(repoRoot, waveDir, prob)
			if lerr != nil {
				return sum, fmt.Errorf("wave %d lean_proof_search target setup failed: %w", wave, lerr)
			}
			repairedLean := filepath.Join(waveDir, "Repaired.lean")
			repairRes, repairErr := tactics.Repair(ctx, tactics.RepairOptions{
				File:        targetLean,
				Out:         repairedLean,
				TelemetryDB: opts.TelemetryDB,
				RunID:       opts.RunID,
				Track:       opts.Track,
				ProblemID:   prob.ID,
				Wave:        wave,
				Stage:       "lean_proof_search",
			})
			if repairErr != nil && repairRes.InputFile == "" {
				return sum, fmt.Errorf("wave %d lean_proof_search apollo failed: %w", wave, repairErr)
			}
			if repairRes.SorryBefore > 0 && repairRes.TacticCascadeAttempts == 0 {
				return sum, fmt.Errorf("wave %d lean_proof_search apollo recorded 0 tactic attempts on %d sorry holes",
					wave, repairRes.SorryBefore)
			}

			status := "lean_proof_search_executed"
			if repairRes.CompiledOK && repairRes.SorryAfter == 0 {
				status = "lean_proof_search_candidate_ready"
			}
			resultPath := filepath.Join(waveDir, "lean_proof_search_result.json")
			resultDoc := map[string]any{
				"schema_version":          "ar-v6.proof_search.v2",
				"problem_id":              prob.ID,
				"problem_title":           prob.Title,
				"formal_conjectures_ref":  prob.FormalConjecturesRef,
				"strategy":                "lean_proof_search",
				"numerical_probe_invoked": false,
				"apollo_executed":         true,
				"target_lean":             targetLean,
				"repaired_lean":           repairedLean,
				"apollo_result":           repairRes,
				"comparator_pass":         false,
				"certified":               false,
				"status":                  status,
			}
			rawRes, merr := json.MarshalIndent(resultDoc, "", "  ")
			if merr != nil {
				return sum, merr
			}
			if werr := os.WriteFile(resultPath, append(rawRes, '\n'), 0o644); werr != nil {
				return sum, werr
			}

			wr.Status = status
			wr.Certified = false
			wr.TacticCascadeAttempts = repairRes.TacticCascadeAttempts
			wr.TacticCascadeHits = repairRes.TacticCascadeHits
			wr.SorryBefore = repairRes.SorryBefore
			wr.SorryAfter = repairRes.SorryAfter
			wr.ApolloTargetFile = targetLean
			wr.ApolloOutputFile = repairedLean
			// Account for orchestration in addition to the latency already
			// recorded in lemma_events, without counting that latency twice.
			if err := ledger.RecordSearch(gate, overhead(computeStart, repairRes.ReplLatencyMS), status == "lean_proof_search_executed"); err != nil {
				return sum, err
			}
			wr.ElapsedMS = time.Since(t0).Milliseconds()
			sum.Waves = append(sum.Waves, wr)
			sum.WavesCompleted = wave
			continue
		}

		// Live evolutionary_witness wave: execute problem-specific AlphaEvolve evaluator with actual problem parameters.
		evOut := filepath.Join(waveDir, "evolve_out.json")
		leanCert := filepath.Join(waveDir, "Cert.lean")
		evalName := prob.Evaluator
		if evalName == "" {
			return sum, fmt.Errorf("problem %s has strategy=%q but missing evaluator", prob.ID, strategy)
		}
		dimVal := problemDim(prob)
		args := []string{
			"-B", "-m", "engine.v6.evolve.runner",
			"--problem", evalName,
			"--dim", strconv.Itoa(dimVal),
			"--generations", "3",
			"--pop-size", "8",
			"--seed", strconv.Itoa(20261214 + wave),
			"--out", evOut,
			"--emit-lean", leanCert,
			"--run-id", opts.RunID,
			"--track", opts.Track,
			"--problem-id", prob.ID,
		}
		if len(prob.Params) > 0 {
			if rawParams, merr := json.Marshal(prob.Params); merr == nil {
				args = append(args, "--params-json", string(rawParams))
			}
		}
		if opts.TelemetryDB != "" {
			args = append(args, "--telemetry-db", opts.TelemetryDB)
		}
		cmd := exec.CommandContext(ctx, pyBin, args...)
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "LAKE_NO_CACHE=true")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if rerr := cmd.Run(); rerr != nil {
			return sum, fmt.Errorf("wave %d evolve failed: %w (%s)", wave, rerr, strings.TrimSpace(stderr.String()))
		}
		rawEv, rerr := os.ReadFile(evOut)
		if rerr != nil {
			return sum, rerr
		}
		var parsed struct {
			ElapsedMS      float64 `json:"elapsed_ms"`
			BestFitness    float64 `json:"best_fitness"`
			BestCertified  bool    `json:"best_certified"`
			PrunedBranches int     `json:"pruned_branches"`
		}
		if jerr := json.Unmarshal(rawEv, &parsed); jerr != nil {
			return sum, jerr
		}
		wr.BestFitness = parsed.BestFitness
		wr.Certified = parsed.BestCertified
		wr.PrunedBranches = parsed.PrunedBranches
		if err := ledger.RecordSearch(gate, overhead(computeStart, parsed.ElapsedMS), !wr.Certified); err != nil {
			return sum, err
		}
		wr.ElapsedMS = time.Since(t0).Milliseconds()
		sum.Waves = append(sum.Waves, wr)
		sum.WavesCompleted = wave
	}

	return sum, nil
}

func overhead(start time.Time, loggedMS float64) roi.Usage {
	return roi.Usage{WallMS: max(0, float64(time.Since(start))/float64(time.Millisecond)-loggedMS)}
}

func problemDim(prob tracks.Problem) int {
	for _, key := range []string{"dim", "block_len", "n_runners", "num_vertices", "bins"} {
		if v, ok := prob.Params[key]; ok {
			switch n := v.(type) {
			case float64:
				if int(n) > 0 {
					return int(n)
				}
			case int:
				if n > 0 {
					return n
				}
			}
		}
	}
	return 5
}

func resolveOrGenerateProofSearchLean(repoRoot, waveDir string, prob tracks.Problem) (string, error) {
	candidates := []string{}
	if prob.LeanFile != "" {
		if filepath.IsAbs(prob.LeanFile) {
			candidates = append(candidates, prob.LeanFile)
		} else {
			candidates = append(
				candidates,
				filepath.Join(repoRoot, prob.LeanFile),
				filepath.Join(repoRoot, "verification", "lean", prob.LeanFile),
			)
		}
	}
	if prob.LeanModule != "" {
		modRel := strings.ReplaceAll(prob.LeanModule, ".", string(filepath.Separator)) + ".lean"
		candidates = append(candidates, filepath.Join(repoRoot, "verification", "lean", modRel))
	}
	for _, cand := range candidates {
		if st, err := os.Lstat(cand); err == nil && st.Mode()&os.ModeSymlink == 0 && st.Mode().IsRegular() {
			return cand, nil
		}
	}
	targetPath := filepath.Join(waveDir, "Target.lean")
	src := renderProofSearchSkeleton(prob)
	if err := os.WriteFile(targetPath, []byte(src), 0o644); err != nil {
		return "", err
	}
	return targetPath, nil
}

func sanitizeLeanIdent(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" || (out[0] >= '0' && out[0] <= '9') {
		out = "P_" + out
	}
	return out
}

func renderProofSearchSkeleton(prob tracks.Problem) string {
	header := fmt.Sprintf("-- Autoresearcher v6 APOLLO Proof Search Target: %s\n-- Title: %s\n-- Ref: %s\n\n",
		prob.ID, prob.Title, prob.FormalConjecturesRef)
	switch prob.ID {
	case "fc-erdos-0003":
		return header + `namespace ProofSearch.Erdos0003

def ContainsAP (A : Nat → Prop) (k : Nat) : Prop :=
  ∃ a d : Nat, d > 0 ∧ ∀ i : Nat, i < k → A (a + i * d)

def DivergentReciprocals (A : Nat → Prop) : Prop :=
  ∀ M : Nat, ∃ L : List Nat,
    L.Nodup ∧ (∀ n ∈ L, n > 0 ∧ A n) ∧
    let denom := L.foldl (fun acc n => acc * n) 1
    let numer := L.foldl (fun acc n => acc + denom / n) 0
    numer ≥ M * denom

theorem erdos_0003_target (A : Nat → Prop) (hDiv : DivergentReciprocals A) (k : Nat) :
    ContainsAP A k := by
  sorry

end ProofSearch.Erdos0003
`
	case "fc-erdos-0009":
		return header + `namespace ProofSearch.Erdos0009

def IsPrimeNat (p : Nat) : Prop :=
  p ≥ 2 ∧ ∀ d : Nat, d ∣ p → d = 1 ∨ d = p

def IsSumPrimeTwoPowers (n : Nat) : Prop :=
  ∃ p k l : Nat, IsPrimeNat p ∧ n = p + 2 ^ k + 2 ^ l

def ExceptionalOdd (n : Nat) : Prop :=
  n % 2 = 1 ∧ ¬ IsSumPrimeTwoPowers n

theorem erdos_0009_target :
    ∃ c : Nat, c > 0 ∧ ∀ N₀ : Nat, ∃ N : Nat, N ≥ N₀ ∧
      ∃ L : List Nat, L.Nodup ∧ (∀ x ∈ L, x ≤ N ∧ ExceptionalOdd x) ∧ c * L.length ≥ N := by
  sorry

end ProofSearch.Erdos0009
`
	case "fc-erdos-0028":
		return header + `namespace ProofSearch.Erdos0028

def IsAdditiveBasis2 (A : Nat → Prop) : Prop :=
  ∃ N₀ : Nat, ∀ n : Nat, n ≥ N₀ → ∃ a b : Nat, A a ∧ A b ∧ a + b = n

def HasBoundedRep (A : Nat → Prop) (M : Nat) : Prop :=
  ∀ n : Nat, ∀ L : List (Nat × Nat),
    L.Nodup → (∀ p ∈ L, A p.1 ∧ A p.2 ∧ p.1 + p.2 = n) → L.length ≤ M

theorem erdos_turan_0028_target (A : Nat → Prop) (hBasis : IsAdditiveBasis2 A) :
    ∀ M : Nat, ¬ HasBoundedRep A M := by
  sorry

end ProofSearch.Erdos0028
`
	case "fc-erdos-0090":
		return header + `namespace ProofSearch.Erdos0090

structure IntPoint2 where
  x : Int
  y : Int
  deriving DecidableEq

def IsUnitPair (scale : Int) (p q : IntPoint2) : Prop :=
  (p.x - q.x) ^ 2 + (p.y - q.y) ^ 2 = scale ^ 2

theorem erdos_0090_unit_distance_target (scale : Int) (hScale : scale > 0) :
    ∃ C : Nat, ∀ pts : List IntPoint2, pts.Nodup →
      ∀ pairs : List (IntPoint2 × IntPoint2), pairs.Nodup →
        (∀ e ∈ pairs, e.1 ∈ pts ∧ e.2 ∈ pts ∧ e.1 ≠ e.2 ∧ IsUnitPair scale e.1 e.2) →
        pairs.length ^ 10 ≤ C * (pts.length + 1) ^ 11 := by
  sorry

end ProofSearch.Erdos0090
`
	case "fc-kakeya-d4":
		return header + `namespace ProofSearch.KakeyaD4

structure Vec4 where
  x1 : Int
  x2 : Int
  x3 : Int
  x4 : Int
  deriving DecidableEq

def ContainsDiscreteLine (S : Vec4 → Prop) (base dir : Vec4) (N : Nat) : Prop :=
  ∀ t : Nat, t < N →
    S ⟨base.x1 + Int.ofNat t * dir.x1, base.x2 + Int.ofNat t * dir.x2,
       base.x3 + Int.ofNat t * dir.x3, base.x4 + Int.ofNat t * dir.x4⟩

theorem kakeya_d4_minkowski_target :
    ∃ C : Nat, C > 0 ∧ ∀ (N : Nat) (dirs : List Vec4) (pts : List Vec4),
      N ≥ 2 → dirs.Nodup → pts.Nodup →
      (∀ d ∈ dirs, ∃ b : Vec4, ContainsDiscreteLine (fun p => p ∈ pts) b d N) →
      C * pts.length ^ 4 ≥ dirs.length * N ^ 4 := by
  sorry

end ProofSearch.KakeyaD4
`
	case "fc-hadwiger-nelson":
		return header + `namespace ProofSearch.HadwigerNelson

structure UnitDistGraph (V : Type) where
  adj : V → V → Prop
  symm : ∀ u v, adj u v → adj v u
  irrefl : ∀ u, ¬ adj u u

def IsProperColoring {V : Type} (G : UnitDistGraph V) (k : Nat) (col : V → Fin k) : Prop :=
  ∀ u v, G.adj u v → col u ≠ col v

theorem hadwiger_nelson_6_colorable_target {V : Type} (G : UnitDistGraph V)
    (h7 : ∃ c7 : V → Fin 7, IsProperColoring G 7 c7) :
    ∃ c6 : V → Fin 6, IsProperColoring G 6 c6 := by
  sorry

end ProofSearch.HadwigerNelson
`
	case "fc-singmaster":
		return header + `namespace ProofSearch.Singmaster

def binom : Nat → Nat → Nat
  | _, 0 => 1
  | 0, _ + 1 => 0
  | n + 1, k + 1 => binom n k + binom n (k + 1)

theorem singmaster_multiplicity_target :
    ∃ C : Nat, ∀ t : Nat, t > 1 →
      ∀ L : List (Nat × Nat), L.Nodup →
        (∀ p ∈ L, p.2 ≤ p.1 ∧ binom p.1 p.2 = t) →
        L.length ≤ C := by
  sorry

end ProofSearch.Singmaster
`
	case "fc-littlewood":
		return header + `namespace ProofSearch.Littlewood

def DistToIntScaled (q num : Int) : Int :=
  let r := num % q
  if 2 * r ≤ q then r else q - r

theorem littlewood_rational_target (q : Int) (hq : q > 0) (a b : Int) :
    ∀ epsDenom : Int, epsDenom > 0 →
      ∃ n : Nat, n > 0 ∧
        Int.ofNat n * DistToIntScaled q (Int.ofNat n * a) * DistToIntScaled q (Int.ofNat n * b) * epsDenom < q ^ 2 := by
  sorry

end ProofSearch.Littlewood
`
	default:
		ident := sanitizeLeanIdent(prob.ID)
		return header + fmt.Sprintf(`namespace ProofSearch.%s

theorem target_%s (Claim : Prop) : Claim := by
  sorry

end ProofSearch.%s
`, ident, ident, ident)
	}
}

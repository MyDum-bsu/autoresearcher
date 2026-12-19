package paper

// A tactic sequence starts at 'by', not at every occurrence of a tactic-like
// identifier. Each layout frame ends on dedent or at its enclosing delimiter.
// Branch bullets and combinators start sequences of their own. In particular,
// `exact decide p`, `simp [omega]` and the terms in a calc chain are not
// additional tactic invocations.
type tacticFrame struct {
	depth, indent, limit int
	alternatives         bool // only first/solve use | as a tactic separator
}

func (d *leanSyntax) tactics(m *TacticMetrics) map[int]bool {
	ts := d.module.tokens
	heads := map[int]bool{}
	var frames []tacticFrame
	lineIndent := 1
	next := false
	branch := false
	for i := d.params; i < d.stop; i++ {
		t := ts[i]
		if t.first {
			lineIndent = t.column
			branch = false
		}
		for len(frames) > 0 {
			f := frames[len(frames)-1]
			if t.depth >= f.depth && !(t.first && t.column <= f.limit) && !(f.depth > 0 && t.depth == f.depth && t.text == ",") {
				break
			}
			frames = frames[:len(frames)-1]
			next = false
		}
		if t.text == "calc" {
			m.CalcBlockCount++
		}
		if i+1 < d.stop && t.text == "by" {
			limit := lineIndent
			if i == d.value+1 {
				// A wrapped header may end farther right than the proof.
				limit = 0
			} else if len(frames) > 0 && frames[len(frames)-1].depth == t.depth {
				parent := frames[len(frames)-1].indent
				if ts[i+1].first {
					// A nested have can also have a wrapped type.
					limit = parent
				} else {
					limit = max(limit, parent)
				}
			}
			frames = append(frames, tacticFrame{depth: t.depth, indent: ts[i+1].column, limit: limit})
			next = true
			continue
		}
		if len(frames) == 0 {
			continue
		}
		f := &frames[len(frames)-1]
		if t.depth != f.depth {
			continue
		}
		start := next || t.first && t.column <= f.indent
		if t.first && t.column <= f.indent && t.text != "|" {
			f.alternatives = false
		}
		next = false
		switch t.text {
		case ";", "<;>":
			next = true
			continue
		case "·":
			if i+1 < d.stop {
				frames = append(frames, tacticFrame{depth: t.depth, indent: ts[i+1].column, limit: t.column})
				next = true
			}
			continue
		case "(", "{":
			if start && i+1 < d.stop {
				frames = append(frames, tacticFrame{depth: t.depth + 1, indent: ts[i+1].column})
				next = true
			}
			continue
		case "case", "case'":
			branch = true
			continue
		case "|":
			// Absolute values and rcases patterns are not tactic heads.
			next = f.alternatives
			branch = !next && (t.first || ts[i-1].text == "with")
			continue
		case "=>":
			if branch && i+1 < d.stop {
				frames = append(frames, tacticFrame{depth: t.depth, indent: ts[i+1].column, limit: lineIndent})
				next = true
			}
			continue
		}
		if !start || !t.ident || t.text == "_" {
			continue
		}
		heads[i] = true
		m.step(t.text)
		switch t.text {
		case "first", "solve":
			f.alternatives = true
		case "all_goals", "any_goals", "repeat", "try", "focus":
			next = true
		}
	}
	return heads
}

// Count explicit proof structure separately from algebraic simplification,
// decision procedures and other tactics (e.g. rewriting). Case splits and
// calc blocks are also reported independently of these step categories.
func (m *TacticMetrics) step(word string) {
	m.TotalTacticSteps++
	switch word {
	case "decide":
		m.DecisionBreakdown.Decide++
	case "omega":
		m.DecisionBreakdown.Omega++
	case "bv_decide":
		m.DecisionBreakdown.BVDecide++
	case "native_decide":
		m.DecisionBreakdown.NativeDecide++
	case "linarith", "linarith!", "nlinarith", "nlinarith!", "ring", "ring!", "ring_nf", "ring1", "field_simp", "norm_num", "positivity", "linear_combination", "polyrith", "abel", "module", "norm_cast", "push_cast":
		m.AlgebraicTacticSteps++
	case "cases", "cases'", "rcases", "by_cases", "induction", "induction'", "split", "split_ifs", "casesm", "casesm!":
		m.CaseSplitCount++
		m.StructuredProofSteps++
	case "intro", "intros", "rintro", "let", "have", "suffices", "obtain", "specialize", "apply", "refine", "refine'", "exact", "show", "constructor", "use", "exists", "left", "right", "calc", "by_contra", "contrapose", "ext", "funext":
		m.StructuredProofSteps++
	}
}

func (m *TacticMetrics) ratios() {
	b := m.DecisionBreakdown
	m.DecisionTacticSteps = b.Decide + b.Omega + b.BVDecide + b.NativeDecide
	if m.TotalTacticSteps != 0 {
		m.DecisionTacticRatio = float64(m.DecisionTacticSteps) / float64(m.TotalTacticSteps)
	}
}

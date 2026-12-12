package lean

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"autoresearcher/internal/v5/oracle"
)

//go:embed audit.lean.tmpl
var audit string

type candidate struct {
	Body string `json:"body"`
}

// Generate only these two complete tactics. In particular, no substring
// filtering of Lean programs, user extensions or compiler options.
func (c candidate) valid() bool { return c.Body == "by omega" || c.Body == "by grind" }

type certificate struct {
	Body            string   `json:"body"`
	StatementSHA256 string   `json:"statement_sha256"`
	CoverageSHA256  string   `json:"coverage_sha256"`
	FrozenSHA256    string   `json:"frozen_sha256"`
	ProofSHA256     string   `json:"proof_sha256"`
	AuditSHA256     string   `json:"audit_sha256"`
	ImageSHA256     string   `json:"lean_image_sha256"`
	Axioms          []string `json:"axioms"`
	Witness         []int64  `json:"premise_witness"`
	Controls        controls `json:"controls"`
}

// Pin validates the trusted input independently of the candidate. No Lean
// proof synthesis takes place here.
func Pin(ctx context.Context, spec json.RawMessage) (oracle.Pin, error) {
	p, err := decode(spec)
	if err != nil {
		return oracle.Pin{}, err
	}
	if _, err := toolchain(ctx); err != nil {
		return oracle.Pin{}, err
	}
	pin := p.statement()
	canonical, _ := json.Marshal(p)
	pin.EnvironmentSHA256 = oracle.SHA(append([]byte(imageSHA256+audit), canonical...))
	return pin, nil
}

func literals(x []int64) []string {
	vars := make([]string, len(x))
	for i, v := range x {
		vars[i] = strconv.FormatInt(v, 10)
	}
	return vars
}

// Instantiate the premises. For a drop-one test additionally require that
// the omitted premise and the conclusion are both false.
func (p problem) instantiate(vars []string, drop int) string {
	var clauses []string
	for i, h := range p.Hypotheses {
		term := h.lean(vars)
		if i == drop {
			term = "¬ (" + term + ")"
		}
		clauses = append(clauses, term)
	}
	if drop >= 0 {
		clauses = append(clauses, "¬ ("+p.Conclusion.lean(vars)+")")
	}
	return strings.Join(clauses, " ∧ ")
}

type sources struct{ frozen, candidate, audit string }

var (
	errTypeChanged = errors.New("Lean audit rejected a changed resolved type")
	errAxiom       = errors.New("Lean audit rejected an additional axiom")
)

func (p problem) modules(body string, ex controls, bad *counterexample) (sources, error) {
	sig := p.statement().Type
	decl := "Candidate." + p.Declaration
	var frozen strings.Builder
	fmt.Fprintf(&frozen, "theorem v5_premises : %s := by decide +kernel\n",
		p.instantiate(literals(p.Witness), -1))
	if bad != nil {
		// A concrete failed implication gets its own negation proof, never
		// a proof of the original claim with a changed hypothesis.
		sig = "¬ (" + sig + ")"
		decl = "Candidate.refutation"
		x := literals(bad.Assignment)
		body = "by\n  intro h\n  have h' := h " + strings.Join(x, " ") +
			strings.Repeat(" (by decide +kernel)", len(p.Hypotheses)) +
			"\n  exact (by decide +kernel : ¬ (" + p.Conclusion.lean(x) + ")) h'"
	} else {
		if ex.Ray == nil {
			return sources{}, errors.New("no unbounded feasible ray in Lean controls")
		}
		vars := literals(p.Witness)
		for i, v := range ex.Ray {
			vars[i] = fmt.Sprintf("(%s + %d * t)", vars[i], v)
		}
		fmt.Fprintf(&frozen, "theorem v5_ray : ∀ t : Nat, %s := by omega\n",
			p.instantiate(vars, -1))
		for i, x := range ex.Ablations {
			if x == nil {
				return sources{}, fmt.Errorf("missing Lean ablation for premise %d", i)
			}
			fmt.Fprintf(&frozen, "theorem v5_drop%d : %s := by decide +kernel\n",
				i, p.instantiate(literals(x), i))
		}
	}
	fmt.Fprintf(&frozen, "def V5Target : Prop := %s\n", sig)
	return sources{
		frozen:    frozen.String(),
		candidate: "import Frozen\ntheorem " + decl + " : " + sig + " := " + body + "\n",
		audit:     strings.ReplaceAll(audit, "TARGET_DECL", decl),
	}, nil
}

func (s sources) check(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	bin, err := toolchain(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "ar-v5-lean-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	var log string
	for _, module := range []struct{ name, source string }{
		{"Frozen", s.frozen}, {"Candidate", s.candidate}, {"Audit", s.audit},
	} {
		file := module.name + ".lean"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(module.source), 0400); err != nil {
			return nil, err
		}
		log, err = run(ctx, bin, dir, "lean", "-j1", "-M1024", "-T300000", "--error=warning",
			"-q", "-o", module.name+".olean", file)
		if err != nil {
			if module.name == "Audit" {
				switch {
				case strings.Contains(log, "error: resolved type changed"):
					return nil, errTypeChanged
				case strings.Contains(log, "error: unapproved transitive axiom"),
					strings.Contains(log, "error: local axiom"):
					return nil, errAxiom
				}
			}
			return nil, fmt.Errorf("%s: %w", module.name, err)
		}
	}
	names, ok := strings.CutPrefix(log, "v5-audit:")
	if !ok || strings.ContainsAny(names, "\r\n") {
		return nil, errors.New("missing Lean environment audit")
	}
	replay, err := run(ctx, bin, dir, "leanchecker", "-v", "Candidate", "Frozen")
	if err != nil {
		return nil, err
	}
	if replay != "replaying Frozen\nreplaying Candidate" {
		return nil, errors.New("incomplete Lean kernel replay")
	}
	if _, err := toolchain(ctx); err != nil {
		return nil, err
	}
	if names == "" {
		return []string{}, nil
	}
	return strings.Split(names, ","), nil
}

// Prove uses Lean's Presburger search by default. The grid is
// deliberately rechecked here so even a direct caller cannot bypass it.
func Prove(ctx context.Context, spec, proposed json.RawMessage) (oracle.Evidence, error) {
	c := candidate{Body: "by omega"}
	if proposed != nil {
		c = candidate{}
		if oracle.Decode(proposed, &c) != nil || !c.valid() {
			return oracle.Evidence{}, fmt.Errorf("%w: invalid Lean proof body", oracle.ErrCandidate)
		}
	}
	p, err := decode(spec)
	if err != nil {
		return oracle.Evidence{}, err
	}
	scan, ex, err := p.scan(ctx)
	if err != nil {
		return oracle.Evidence{}, err
	}
	if scan.Counterexample != nil {
		return oracle.Evidence{}, errors.New("refuted Lean implication")
	}
	s, err := p.modules(c.Body, ex, nil)
	if err != nil {
		return oracle.Evidence{}, err
	}
	axioms, err := s.check(ctx)
	if err != nil {
		return oracle.Evidence{}, err
	}
	proof, err := json.Marshal(certificate{
		Body: c.Body, StatementSHA256: p.statement().StatementSHA256, CoverageSHA256: scan.CoverageSHA256,
		FrozenSHA256: oracle.SHA([]byte(s.frozen)), ProofSHA256: oracle.SHA([]byte(s.candidate)),
		AuditSHA256: oracle.SHA([]byte(s.audit)), ImageSHA256: imageSHA256,
		Axioms: axioms, Witness: p.Witness, Controls: ex,
	})
	return oracle.Evidence{Kind: "PROVED", Certificate: proof}, err
}

// Verify reconstructs the type, controls and proof bytes from the frozen
// problem. Rebuild in a new directory even if the original receipt looks
// correct. In particular, the submitter never chooses the expected type.
func Verify(ctx context.Context, spec json.RawMessage, pin oracle.Pin, ev oracle.Evidence) error {
	current, err := Pin(ctx, spec)
	if err != nil {
		return err
	}
	if current != pin {
		return oracle.ErrPinMismatch
	}
	switch ev.Kind {
	case "COUNTEREXAMPLE":
		p, err := decode(spec)
		if err != nil {
			return err
		}
		scan, _, err := p.scan(ctx)
		if err != nil {
			return err
		}
		var bad counterexample
		if oracle.Decode(ev.Certificate, &bad) != nil || !bytes.Equal(scan.Counterexample, ev.Certificate) {
			return errors.New("invalid Lean counterexample")
		}
		s, err := p.modules("", controls{}, &bad)
		if err != nil {
			return err
		}
		_, err = s.check(ctx)
		return err
	case "PROVED":
		var cert certificate
		if oracle.Decode(ev.Certificate, &cert) != nil || cert.StatementSHA256 != pin.StatementSHA256 {
			return errors.New("invalid Lean certificate")
		}
		raw, _ := json.Marshal(candidate{Body: cert.Body})
		replay, err := Prove(ctx, spec, raw)
		if err != nil {
			return err
		}
		if !bytes.Equal(ev.Certificate, replay.Certificate) {
			return errors.New("Lean certificate changed on replay")
		}
		return nil
	default:
		return errors.New("unsupported Lean evidence")
	}
}

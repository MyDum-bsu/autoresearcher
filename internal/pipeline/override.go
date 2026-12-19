package pipeline

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/paper"
)

const (
	refDir            = "07_referee/"
	decisionPath      = refDir + "pc_decision.json"
	ownerOverridePath = refDir + "owner_override.json"
)

// The signed files, never paper_state.json or a directory's largest suffix,
// define the attempt, round and waiver budgets. Reject gaps and extra copies.
func series(root *os.Root, dir, prefix, pattern string, limit int) (int, error) {
	dir = strings.TrimSuffix(dir, "/")
	if err := checkDir(root, dir); err != nil {
		return 0, err
	}
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		n++
		if n > limit || entry.Name() != fmt.Sprintf(pattern, n) || entry.Type()&fs.ModeSymlink != 0 {
			return 0, fmt.Errorf("invalid %s sequence or budget in %s", prefix, dir)
		}
	}
	if n == 0 {
		return 0, fmt.Errorf("missing %s sequence in %s", prefix, dir)
	}
	return n, nil
}

func attemptStatus(a paper.Contour0AttemptReceipt) (string, error) {
	status := "PASS"
	seen := map[string]bool{}
	for _, f := range a.Findings {
		if f.Severity != "FATAL" || seen[f.FindingID] || !strings.HasPrefix(f.FindingID, strings.ReplaceAll(string(f.Code), "_", "-")+"-") {
			return "", errors.New("invalid or duplicate C0 finding_id")
		}
		seen[f.FindingID] = true
		switch f.Code {
		case paper.C0ChkTeXWarn, paper.C0LaTeXOverfullMicro:
			if status == "PASS" {
				status = "WAIVABLE_FATAL"
			}
			if f.Code == paper.C0LaTeXOverfullMicro && (f.OverfullPt <= 0 || f.OverfullPt > 3 || strings.Contains(strings.ToLower(f.Detail+f.Location), "vbox")) {
				return "", errors.New("invalid C0 micro-overflow")
			}
		case paper.C0ChkTeXError, paper.C0LaTeXCompileError, paper.C0LaTeXUndefRef, paper.C0LaTeXUndefCite,
			paper.C0LaTeXMultiplyDef, paper.C0LaTeXMissingChar, paper.C0LaTeXUnsupportedEnv, paper.C0LaTeXOverfullMajor,
			paper.C0RasterTeX, paper.C0RasterPDF, paper.C0MarginOutOfBounds, paper.C0TextOverlap, paper.C0BibInline,
			paper.C0BibPhantom, paper.C0BibMismatch, paper.C0BibConflict, paper.C0BibInvalid, paper.C0TableUnauthorizedProducer,
			paper.C0TableCheckFail, paper.C0DefenseInvalid, paper.C0SecretLeak:
			status = "NONWAIVABLE_FATAL"
		default:
			return "", errors.New("unknown C0 finding code")
		}
	}
	return status, nil
}

func (r *run) attemptInputs(s *sealedPaper) (map[string]string, error) {
	m := s.meta
	want := map[string]string{auditPath: r.bindings.AuditReceiptSHA256, texPath: m.PaperTeXSHA256,
		admission.ExtractsPath: m.SourceExtractsSHA256, claimsPath: m.ClaimMapSHA256, defensePath: m.DefenseRUSHA256,
		"06_paper/references.bib": m.ReferencesBibSHA256, "06_paper/mode_decision.json": m.ModeDecisionSHA256,
		"06_paper/proof_profile.json": m.ProofProfileSHA256}
	for _, f := range m.FigureInputs {
		want[f.Path] = f.SHA256
	}
	if len(m.TableChecks) > 0 && m.TableChecks[0].Authority == paper.Stage3FalsifyOracle {
		for _, p := range []string{admission.ScriptPath, admission.ReceiptPath, admission.ProblemPath, admission.ChallengePath} {
			raw, err := document(r.root, p, maxSource)
			if err != nil {
				return nil, err
			}
			want[p] = digest(raw)
		}
	}
	return want, nil
}

func (r *run) checkAttempts(s *sealedPaper) error {
	c := s.receipt
	dir := roundDir(c.Round)
	count, err := series(r.root, dir, "c0_attempt_", "c0_attempt_%d.json", 3)
	if err != nil {
		return err
	}
	prev := ""
	for i := 1; i <= count; i++ {
		a, hash, err := readJSON[paper.Contour0AttemptReceipt](r.root, fmt.Sprintf("%sc0_attempt_%d.json", dir, i))
		if err != nil {
			return err
		}
		if a.SchemaVersion != paper.Contour0AttemptSchema || !novelty.VerifyV3(r.policy, novelty.V3Contour0Receipt, a, a.Signature) {
			return errors.New("invalid c0_attempt Ed25519 signature")
		}
		if a.RunID != c.RunID || a.Round != c.Round || a.Attempt != i || a.PrevAttemptSHA256 != prev {
			return errors.New("broken c0_attempt chain")
		}
		for path, h := range a.InputSHA256 {
			if !fs.ValidPath(path) || !shaPattern.MatchString(h) {
				return errors.New("invalid c0_attempt input digest")
			}
		}
		for _, path := range []string{auditPath, texPath, admission.ExtractsPath, claimsPath, "06_paper/mode_decision.json", "06_paper/proof_profile.json"} {
			if a.InputSHA256[path] == "" {
				return errors.New("incomplete c0_attempt input digests")
			}
		}
		if a.InputSHA256[auditPath] != s.bindings.AuditReceiptSHA256 ||
			a.InputSHA256[admission.ExtractsPath] != s.meta.SourceExtractsSHA256 ||
			a.InputSHA256["06_paper/mode_decision.json"] != s.meta.ModeDecisionSHA256 ||
			a.InputSHA256["06_paper/proof_profile.json"] != s.meta.ProofProfileSHA256 {
			return errors.New("frozen input changed during mechanical retries")
		}
		status, err := attemptStatus(a)
		if err != nil {
			return err
		}
		if a.Status != status || i < count && status == "PASS" {
			return errors.New("invalid c0_attempt status or retry after PASS")
		}
		prev, s.attempt = hash, a
	}
	if prev != c.C0AttemptSHA256 || s.attempt.Status != c.C0Status || c.C0Status == "WAIVABLE_FATAL" && count != 3 || !slices.Equal(s.attempt.Findings, s.lint.Findings) {
		return errors.New("sealed C0 attempt, status or findings mismatch")
	}
	want, err := r.attemptInputs(s)
	if err != nil {
		return err
	}
	if !maps.Equal(want, s.attempt.InputSHA256) {
		return errors.New("sealed c0_attempt input digest mismatch")
	}
	return nil
}

// checkWaiver never trusts the owner's description of a finding. Reconstruct
// evidence from authenticated bytes and let the shared AW-01 policy classify it.
// A terminal override must target the immutable decision, not the mutable mirror.
func (r *run) checkWaiver(s *sealedPaper, d paper.PCDecision, e paper.OverrideEvidence, target, outcome string) (string, error) {
	path := ownerOverridePath
	if outcome != "" {
		path = fmt.Sprintf("%sc%d_waiver.json", roundDir(d.Round), d.RejectedAtContour)
	}
	env, hash, err := readJSON[paper.OwnerOverrideEnvelope](r.root, path)
	if err != nil {
		return "", err
	}
	if !novelty.VerifyV3(r.policy, novelty.V3OwnerPaperOverride, env.Override, env.OwnerSignature) {
		return "", errors.New("invalid owner override Ed25519 signature")
	}
	if outcome != "" && env.Override.TargetOutcome != outcome || outcome == "" && env.Override.TargetOutcome != paper.ReadyForArXiv && env.Override.TargetOutcome != paper.ArchiveOnly {
		return "", errors.New("invalid AW-01 target outcome")
	}
	e.Decision, e.TargetArtifactSHA256 = d, target
	e.AuditReceiptSHA256 = s.bindings.AuditReceiptSHA256
	e.PaperTeXSHA256, e.PaperPDFSHA256 = s.meta.PaperTeXSHA256, s.meta.PaperPDFSHA256
	e.Attempt, e.Lint = s.attempt, s.lint
	// Reached only after the mandatory Stage 1..6 checks, snapshot replay
	// and authentication of every executed predecessor of this exact pause.
	e.Stages1To5Verified, e.IndependenceVerified, e.SignaturesVerified = true, true, true
	e.IntegrityVerified, e.DefenseVerified, e.DraftSealed, e.SnapshotSealed = true, true, true, true
	if err := paper.CheckOverrideEligibility(env.Override, e); err != nil {
		return "", fmt.Errorf("AW-01: %w", err)
	}
	return hash, nil
}

type signedDecision struct {
	value paper.PCDecision
	hash  string
}

type openFinding struct {
	round        int
	hash, waiver string
}

type pcHistory struct {
	*run
	decisions     []signedDecision
	next          int
	authorization string // waiver unlocking the transition from d{next} to d{next+1}
	sessions      map[string]bool
	open          [4]map[string]openFinding
	downgradedAt  int
	previous      *roundReplay
}

type roundReplay struct {
	*pcHistory
	build                       *sealedPaper
	reviews                     [4]*pcReview
	evidence                    paper.OverrideEvidence
	steps, sequence             int
	checkpointHash, receiptHash string
	closedBy                    string
	files                       map[string]bool
}

func (r *run) checkHistory() error {
	h := &pcHistory{run: r, sessions: map[string]bool{}}
	n, err := series(r.root, refDir+"rounds", "", "r%d", 3)
	if err != nil {
		return err
	}
	if n != r.sealed.receipt.Round {
		return errors.New("final round does not match live sealed build")
	}
	if err := h.readDecisions(); err != nil {
		return err
	}
	for i := 1; i <= n; i++ {
		q, err := h.startRound(i)
		if err != nil {
			return fmt.Errorf("r%d: %w", i, err)
		}
		if err := q.replay(); err != nil {
			return fmt.Errorf("r%d: %w", i, err)
		}
		if err := q.complete(); err != nil {
			return fmt.Errorf("r%d: %w", i, err)
		}
		h.previous = q
	}
	if h.next != len(h.decisions) || h.authorization != "" {
		return errors.New("unconsumed decision or waiver")
	}
	return nil
}

func (h *pcHistory) readDecisions() error {
	dir := refDir + "decisions/"
	count, err := series(h.root, dir, "", "d%02d.json", 7)
	if err != nil {
		return err
	}
	prev := ""
	for i := 1; i <= count; i++ {
		d, hash, err := readJSON[paper.PCDecision](h.root, fmt.Sprintf("%sd%02d.json", dir, i))
		if err != nil {
			return err
		}
		if d.SchemaVersion != paper.PCDecisionSchema || !novelty.VerifyV3(h.policy, novelty.V3PCDecision, d, d.Signature) {
			return errors.New("invalid PC decision Ed25519 signature")
		}
		if d.RunID != h.problem.RunID || d.Sequence != i || d.PrevDecisionSHA256 != prev {
			return errors.New("broken append-only decision chain")
		}
		h.decisions = append(h.decisions, signedDecision{d, hash})
		prev = hash
	}
	mirror, err := document(h.root, decisionPath, maxDocument)
	if err != nil || digest(mirror) != prev {
		return errors.New("pc_decision.json is not the last immutable decision")
	}
	return nil
}

func (h *pcHistory) startRound(n int) (*roundReplay, error) {
	dir := roundDir(n)
	meta, err := document(h.root, dir+"snapshot/build_meta.json", maxDocument)
	if err != nil {
		return nil, err
	}
	s, err := h.loadSealed(dir+"snapshot/", meta)
	if err != nil {
		return nil, err
	}
	if s.meta.SourceExtractsSHA256 != h.sealed.meta.SourceExtractsSHA256 || s.meta.ProofProfileSHA256 != h.sealed.meta.ProofProfileSHA256 || s.meta.VenueProfile != h.sealed.meta.VenueProfile {
		return nil, errors.New("RC-01: frozen source, venue or proof profile changed across rounds")
	}
	if n == h.sealed.receipt.Round && s.bindings != h.sealed.bindings {
		return nil, errors.New("final snapshot does not match Stage 6 build")
	}
	if err := h.route(s); err != nil {
		return nil, err
	}
	h.bindingsV2 = s.bindings
	if h.previous != nil {
		delta, err := h.previous.rebuttal(s)
		if err != nil {
			return nil, err
		}
		h.bindingsV2.PriorRoundReceiptSHA256 = h.previous.receiptHash
		h.bindingsV2.PriorRebuttalDeltaSHA256 = delta
	}
	steps, err := series(h.root, dir, "checkpoint_", "checkpoint_%02d.json", 6)
	if err != nil {
		return nil, err
	}
	q := &roundReplay{pcHistory: h, build: s, steps: steps, files: map[string]bool{"snapshot": true, "round_receipt.json": true}}
	for i := 1; i <= s.attempt.Attempt; i++ {
		q.files[fmt.Sprintf("c0_attempt_%d.json", i)] = true
	}
	return q, nil
}

func (h *pcHistory) route(s *sealedPaper) error {
	if h.previous == nil {
		if s.mode.DowngradeCount != 0 {
			return errors.New("missing initial router decision")
		}
		h.sessions[s.mode.SessionID] = true
		return nil
	}
	p := h.previous
	if p.closedBy != "downgrade_redraft" {
		if p.build.meta.ModeDecisionSHA256 != s.meta.ModeDecisionSHA256 {
			return errors.New("unapproved mode_decision change")
		}
		return nil
	}
	old, d := p.build.mode, s.mode
	if h.downgradedAt != p.build.receipt.Round || d.DowngradeCount != 1 ||
		d.Mode != p.reviews[3].editor.DowngradeTo || d.PreviousMode != old.Mode ||
		d.PriorModeDecisionSHA256 != p.build.meta.ModeDecisionSHA256 || d.C3ReviewSHA256 != p.reviews[3].hash ||
		d.Family != old.Family || d.Model != old.Model || d.SessionID != old.SessionID {
		return errors.New("unauthenticated editor downgrade transition")
	}
	return paper.ValidateDowngrade(old.Mode, d.Mode, old.DowngradeCount)
}

func contourOrder(c int, executed, unexecuted []int) bool {
	all := []int{0, 1, 2, 3}
	return c >= 0 && c <= 3 && slices.Equal(executed, all[:c+1]) && slices.Equal(unexecuted, all[c+1:])
}

func (q *roundReplay) final() bool { return q.build.receipt.Round == q.sealed.receipt.Round }

// Derive each event from the previously verified review, rather than using
// an event supplied by a mutable controller to decide which checks to skip.
func (q *roundReplay) step(c int, event, waiver string) error {
	q.sequence++
	n := q.build.receipt.Round
	name := fmt.Sprintf("checkpoint_%02d.json", q.sequence)
	cp, hash, err := readJSON[paper.RoundCheckpoint](q.root, roundDir(n)+name)
	if err != nil {
		return err
	}
	if cp.SchemaVersion != paper.RoundCheckpointSchema || !novelty.VerifyV3(q.policy, novelty.V3RoundCheckpoint, cp, cp.Signature) {
		return errors.New("invalid checkpoint Ed25519 signature")
	}
	if cp.RunID != q.problem.RunID || cp.Round != n || cp.Sequence != q.sequence || cp.Event != event ||
		cp.PrevCheckpointSHA256 != q.checkpointHash || !contourOrder(c, cp.ExecutedContours, cp.UnexecutedContours) {
		return fmt.Errorf("broken checkpoint chain: expected %s", event)
	}
	var review string
	if c > 0 {
		review = q.reviews[c].hash
	}
	b := q.build.bindings
	if cp.BuildMetaSHA256 != b.BuildMetaSHA256 || cp.C0AttemptSHA256 != q.build.receipt.C0AttemptSHA256 ||
		cp.Contour0ReceiptSHA256 != b.Contour0ReceiptSHA256 || cp.ReviewSHA256 != review || cp.AuthorizingWaiverSHA256 != waiver {
		return fmt.Errorf("%s checkpoint evidence mismatch", event)
	}
	q.checkpointHash = hash
	q.files[name] = true
	return nil
}

func (q *roundReplay) closeRound(c int, action string) error {
	n := q.build.receipt.Round
	r, hash, err := readJSON[paper.RoundReceipt](q.root, roundDir(n)+"round_receipt.json")
	if err != nil {
		return err
	}
	if r.SchemaVersion != paper.RoundReceiptSchema || !novelty.VerifyV3(q.policy, novelty.V3RoundReceipt, r, r.Signature) {
		return errors.New("invalid round_receipt Ed25519 signature")
	}
	if r.RunID != q.problem.RunID || r.Round != n || r.NextAction != action ||
		r.DowngradeAppliedInRound != (action == "downgrade_redraft") || !contourOrder(c, r.ExecutedContours, r.UnexecutedContours) ||
		r.PrevRoundReceiptSHA256 != q.bindingsV2.PriorRoundReceiptSHA256 || r.CheckpointSHA256 != q.checkpointHash ||
		r.BuildMetaSHA256 != q.build.bindings.BuildMetaSHA256 {
		return errors.New("broken round_receipt chain or transition")
	}
	if action == "downgrade_redraft" {
		if q.downgradedAt != 0 {
			return errors.New("exhausted editor veto budget")
		}
		q.downgradedAt = n
	}
	q.receiptHash, q.closedBy = hash, action
	return nil
}

func (q *roundReplay) decision(c int, outcome string) (signedDecision, error) {
	var zero signedDecision
	if q.next >= len(q.decisions) {
		return zero, errors.New("missing PC decision")
	}
	step := q.decisions[q.next]
	d := step.value
	rejected := -1
	waivable := outcome == "FATAL_REJECT"
	if waivable {
		// A rejection predates the owner's choice of continuation or terminal
		// override. Neither choice can retrofit promotion hashes into it.
		if d.ExplorerHTMLSHA256 != "" || len(d.PromotedSHA256) != 0 {
			return zero, errors.New("premature promotion in paused decision")
		}
		rejected = c
	}
	if d.Round != q.build.receipt.Round || d.Outcome != outcome || d.RejectedAtContour != rejected || d.Waivable != waivable ||
		!contourOrder(c, d.ExecutedContours, d.UnexecutedContours) || d.AuthorizingWaiverSHA256 != q.authorization ||
		d.CheckpointSHA256 != q.checkpointHash || d.RoundReceiptSHA256 != q.receiptHash ||
		d.BuildMetaSHA256 != q.build.bindings.BuildMetaSHA256 {
		return zero, errors.New("PC decision transition, waiver or evidence mismatch")
	}
	q.authorization = ""
	q.next++
	return step, nil
}

func (q *roundReplay) pause(c int) (signedDecision, error) {
	if err := q.step(c, fmt.Sprintf("c%d_waivable_pause", c), ""); err != nil {
		return signedDecision{}, err
	}
	return q.decision(c, "FATAL_REJECT")
}

func (q *roundReplay) advance(c int, d signedDecision) error {
	target, outcome := q.build.receipt.C0AttemptSHA256, paper.AdvanceToPC
	if c == 2 {
		target, outcome = q.reviews[2].hash, paper.AdvanceToContour3
	}
	hash, err := q.checkWaiver(q.build, d.value, q.evidence, target, outcome)
	if err != nil {
		return err
	}
	if err := q.step(c, fmt.Sprintf("c%d_waived_advance", c), hash); err != nil {
		return err
	}
	q.files[fmt.Sprintf("c%d_waiver.json", c)] = true
	q.authorization = hash
	for id, item := range q.open[c] {
		item.waiver = hash
		q.open[c][id] = item
	}
	return nil
}

func (q *roundReplay) review(c int) error {
	family := ""
	if c == 2 {
		family = q.reviews[1].env.Family
	}
	v, err := q.readReview(q.build, c, family, q.sessions)
	if err != nil {
		return err
	}
	q.reviews[c] = v
	spec := contours[c]
	q.files[spec.review], q.files[spec.report], q.files[spec.structured] = true, true, true
	if err := q.reconcile(c, v); err != nil {
		return fmt.Errorf("C%d prior_finding_resolutions: %w", c, err)
	}
	return nil
}

// Carry obligations across skipped contours and OPEN/REGRESSED replies, not
// just from the previous *round*. Identical labels in later audits are legal.
func (q *roundReplay) reconcile(c int, v *pcReview) error {
	prior := q.open[c]
	if len(v.resolutions) != len(prior) {
		return errors.New("omitted or extra prior finding")
	}
	remaining := map[string]openFinding{}
	for _, res := range v.resolutions {
		f, ok := prior[res.FindingID]
		if !ok || res.PriorRound != f.round || res.FindingSHA256 != f.hash || strings.TrimSpace(res.Rationale) == "" {
			return errors.New("stale, duplicate or reassigned resolution")
		}
		delete(prior, res.FindingID)
		if res.Status != paper.Waived && res.AuthorizingWaiverSHA256 != "" {
			return errors.New("unexpected resolution waiver")
		}
		switch res.Status {
		case paper.Closed:
		case paper.Waived:
			if f.waiver == "" || res.AuthorizingWaiverSHA256 != f.waiver {
				return errors.New("missing prior owner waiver")
			}
		case paper.SupersededByDowngrade:
			if q.downgradedAt < f.round || q.downgradedAt >= q.build.receipt.Round {
				return errors.New("no intervening downgrade")
			}
		case paper.Open, paper.Regressed:
			// A terminal override covers the current immutable findings, not
			// unresolved issues inherited from a different target or round.
			if q.final() || v.env.Verdict != "REVISE" && v.env.Verdict != "REQUEST_CHANGES" && v.env.Verdict != "DOWNGRADE_MODE" {
				return errors.New("unresolved prior finding")
			}
			remaining[res.FindingID] = f
		default:
			return errors.New("unknown resolution status")
		}
	}
	for id, f := range v.findings {
		if f.severity == "FATAL" || f.severity == "MAJOR" {
			remaining[id] = openFinding{round: q.build.receipt.Round, hash: f.hash}
		}
	}
	q.open[c] = remaining
	return nil
}

func (q *roundReplay) replay() error {
	if q.build.receipt.C0Status == "WAIVABLE_FATAL" {
		d, err := q.pause(0)
		if err != nil {
			return err
		}
		if err := q.advance(0, d); err != nil {
			return err
		}
	} else if err := q.step(0, "c0_pass", ""); err != nil {
		return err
	}
	q.evidence.EffectivePass[0] = true
	if err := q.review(1); err != nil {
		return err
	}
	if q.reviews[1].env.Verdict != "APPROVE" {
		return q.revise(1)
	}
	if err := q.step(1, "c1_pass", ""); err != nil {
		return err
	}
	q.evidence.EffectivePass[1] = true
	if err := q.review(2); err != nil {
		return err
	}
	q.evidence.AStar = q.reviews[2].astar
	switch q.evidence.AStar.Verdict {
	case "REVISE":
		return q.revise(2)
	case paper.ArchiveOnly:
		return q.finish(2, "c2_archive", paper.ArchiveOnly)
	case "FATAL_REJECT":
		d, err := q.pause(2)
		if err != nil {
			return err
		}
		if q.final() && q.next == len(q.decisions) {
			// The rejection is immutable: an owner archive closes the round
			// separately, never retrofits a receipt into the paused decision.
			if err := q.closeRound(2, "terminal"); err != nil {
				return err
			}
			return q.terminalOverride(2, d)
		}
		if err := q.advance(2, d); err != nil {
			return err
		}
	case paper.ReadyForArXiv:
		if err := q.step(2, "c2_pass", ""); err != nil {
			return err
		}
	default:
		return errors.New("unhandled A* verdict")
	}
	q.evidence.EffectivePass[2] = true
	if err := q.review(3); err != nil {
		return err
	}
	q.evidence.Editor = q.reviews[3].editor
	switch q.evidence.Editor.Verdict {
	case "APPROVE":
		return q.finish(3, "c3_approve", paper.ReadyForArXiv)
	case "REVISE", "DOWNGRADE_MODE":
		return q.revise(3)
	default:
		return errors.New("unhandled editor verdict")
	}
}

func (q *roundReplay) revise(c int) error {
	if q.final() {
		if c != 3 {
			return fmt.Errorf("unresolved C%d rejection: no soundness override", c)
		}
		return q.finish(c, "c3_exhausted", "FATAL_REJECT")
	}
	event, action := fmt.Sprintf("c%d_revise", c), "rebuttal"
	if c == 3 && q.evidence.Editor.Verdict == "DOWNGRADE_MODE" {
		event, action = "c3_downgrade", "downgrade_redraft"
	}
	if err := q.step(c, event, ""); err != nil {
		return err
	}
	q.files["rebuttal_delta.json"], q.files["rebuttal_delta.md"] = true, true
	return q.closeRound(c, action)
}

func (q *roundReplay) finish(c int, event, outcome string) error {
	if !q.final() {
		return errors.New("unexpected round after terminal review")
	}
	if err := q.step(c, event, ""); err != nil {
		return err
	}
	if err := q.closeRound(c, "terminal"); err != nil {
		return err
	}
	d, err := q.decision(c, outcome)
	if err != nil {
		return err
	}
	if outcome == "FATAL_REJECT" {
		return q.terminalOverride(c, d)
	}
	if _, err := q.root.Lstat(ownerOverridePath); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("unexpected owner_override.json without eligible rejection")
	}
	return q.promoted(c, &d.value)
}

func (q *roundReplay) terminalOverride(c int, d signedDecision) error {
	if _, err := q.checkWaiver(q.build, d.value, q.evidence, d.hash, ""); err != nil {
		return fmt.Errorf("unresolved FATAL_REJECT: %w", err)
	}
	// Only a regular acceptance signs a promotion inventory. The owner
	// authorizes the immutable rejection; the reviews still pin every file.
	return q.promoted(c, nil)
}

func (q *roundReplay) complete() error {
	if q.receiptHash == "" || q.sequence != q.steps {
		return errors.New("incomplete or extra checkpoint history")
	}
	dir := roundDir(q.build.receipt.Round)
	entries, err := fs.ReadDir(q.root.FS(), strings.TrimSuffix(dir, "/"))
	if err != nil {
		return err
	}
	for _, d := range entries {
		if !q.files[d.Name()] {
			return fmt.Errorf("unexpected or unexecuted round artifact %s", d.Name())
		}
	}
	return nil
}

func (q *roundReplay) promoted(last int, d *paper.PCDecision) error {
	want := map[string]string{}
	for c := 1; c <= 3; c++ {
		v, spec := q.reviews[c], contours[c]
		for i, file := range []string{spec.review, spec.report, spec.structured} {
			if c > last {
				if _, err := q.root.Lstat(refDir + file); !errors.Is(err, fs.ErrNotExist) {
					return errors.New("stale promotion from unexecuted contour")
				}
				continue
			}
			want[file] = []string{v.hash, v.env.ReportSHA256, v.env.StructuredOutputSHA256}[i]
		}
	}
	if d != nil {
		if _, ok := d.PromotedSHA256["DEFENSE_RU.md"]; ok {
			want["DEFENSE_RU.md"] = q.build.meta.DefenseRUSHA256
		}
		if !maps.Equal(want, d.PromotedSHA256) {
			return errors.New("incomplete or stale promoted_sha256 inventory")
		}
	}
	for file, hash := range want {
		raw, err := document(q.root, refDir+file, maxDocument)
		if err != nil || digest(raw) != hash {
			return fmt.Errorf("promoted file differs from final round: %s", file)
		}
	}
	html, err := document(q.root, htmlPath, 128<<20)
	if err != nil || d != nil && digest(html) != d.ExplorerHTMLSHA256 {
		return errors.New("audited explorer_html_sha256 mismatch")
	}
	return checkExplorer(html, q.build.bindings, want["statement_audit.json"])
}

// Deterministic GNU unified diff: stable labels, three context lines, no
// timestamps or ambient options. Shared with the publisher; no shell and no
// run-controlled executable or paths. Stream the output straight into SHA-256.
func texDiffSHA256(prior int, before, after []byte) (string, error) {
	if bytes.IndexByte(before, 0) >= 0 || bytes.IndexByte(after, 0) >= 0 {
		return "", errors.New("non-text manuscript")
	}
	h := sha256.New()
	err := scratch(func(dir string) error {
		if err := os.WriteFile(filepath.Join(dir, "before"), before, 0600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "after"), after, 0600); err != nil {
			return err
		}
		cmd := exec.Command("/usr/bin/diff", "-u", "--label", fmt.Sprintf("r%d/snapshot/paper.tex", prior), "--label", fmt.Sprintf("r%d/paper.tex", prior+1), "before", "after")
		cmd.Dir, cmd.Env, cmd.Stdout = dir, []string{"LC_ALL=C"}, h
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (q *roundReplay) rebuttal(next *sealedPaper) (string, error) {
	n := q.build.receipt.Round
	dir := roundDir(n)
	d, hash, err := readJSON[paper.RebuttalDelta](q.root, dir+"rebuttal_delta.json")
	if err != nil {
		return "", err
	}
	report, err := document(q.root, dir+"rebuttal_delta.md", maxDocument)
	if err != nil {
		return "", err
	}
	if d.SchemaVersion != paper.RebuttalDeltaSchema || d.RunID != q.problem.RunID || d.PriorRound != n || d.Round != n+1 ||
		d.PriorRoundReceiptSHA256 != q.receiptHash || d.PriorPaperTeXSHA256 != q.build.meta.PaperTeXSHA256 ||
		d.PaperTeXSHA256 != next.meta.PaperTeXSHA256 || d.ReportSHA256 != digest(report) {
		return "", errors.New("invalid rebuttal_delta evidence binding")
	}
	diff, err := texDiffSHA256(n, q.build.tex, next.tex)
	if err != nil {
		return "", err
	}
	if d.TeXDiffSHA256 != diff {
		return "", errors.New("rebuttal_delta tex_diff_sha256 mismatch")
	}
	seen := map[string]bool{}
	for _, e := range d.Entries {
		if e.Contour < 1 || e.Contour > 3 || q.reviews[e.Contour] == nil || seen[e.FindingID] || strings.TrimSpace(e.Response) == "" || strings.TrimSpace(e.Location) == "" {
			return "", errors.New("invalid rebuttal_delta entry")
		}
		f, ok := q.reviews[e.Contour].findings[e.FindingID]
		if !ok || f.hash != e.FindingSHA256 {
			return "", errors.New("unbound rebuttal_delta finding")
		}
		seen[e.FindingID] = true
	}
	for _, v := range q.reviews {
		if v == nil {
			continue
		}
		for id, f := range v.findings {
			if (f.severity == "FATAL" || f.severity == "MAJOR") && !seen[id] {
				return "", errors.New("omitted rebuttal_delta finding")
			}
		}
	}
	return hash, nil
}

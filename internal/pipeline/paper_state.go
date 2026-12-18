package pipeline

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/paper"
)

const (
	paperDir       = "06_paper/"
	paperLockPath  = paperDir + ".paper_run.lock"
	paperStatePath = paperDir + "paper_state.json"
	installPath    = paperDir + ".paper-install"
	profilePath    = paperDir + "proof_profile.json"
	modePath       = paperDir + "mode_decision.json"
	draftPath      = paperDir + "explorer/draft.html"
	bibPath        = paperDir + "references.bib"
	contour0Path   = paperDir + "contour0_receipt.json"
	roundsDir      = refDir + "rounds"
	decisionsDir   = refDir + "decisions"
)

func paperMkdir(root *os.Root, dir string) error {
	if !fs.ValidPath(dir) || strings.ContainsAny(dir, "\\\x00") {
		return errUnsafe
	}
	var path string
	for part := range strings.SplitSeq(dir, "/") {
		path = filepath.Join(path, part)
		if err := root.Mkdir(path, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := checkDir(root, path); err != nil {
			return err
		}
	}
	return nil
}

// Keep a kernel lock on the directory through creation, stale-lock recovery
// and unlink. PID tests alone race both another reaper and PID reuse.
func lockPaper(root *os.Root) (func(), error) {
	dir, err := root.OpenFile("06_paper", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, errors.New("paper-run already locked")
	}
	create := func() (*os.File, error) {
		return root.OpenFile(paperLockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	}
	lock, err := create()
	if errors.Is(err, fs.ErrExist) {
		if err = reapPaperLock(root); err == nil {
			lock, err = create()
		}
	}
	if err != nil {
		dir.Close()
		return nil, err
	}
	unlock := func() {
		before, e1 := lock.Stat()
		after, e2 := root.Lstat(paperLockPath)
		if e1 == nil && e2 == nil && os.SameFile(before, after) {
			_ = root.Remove(paperLockPath)
		}
		lock.Close()
		dir.Close()
	}
	if _, err := fmt.Fprintln(lock, os.Getpid()); err != nil {
		unlock()
		return nil, err
	}
	// Crash between Link and unlink leaves a second name for a fully
	// written immutable record. Retire only our staging name, never the log.
	if st, err := root.Lstat(installPath); !errors.Is(err, fs.ErrNotExist) {
		if err != nil || st.Mode() != 0600 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || root.Remove(installPath) != nil {
			unlock()
			return nil, errors.New("unsafe paper installation scratch file")
		}
	}
	return unlock, nil
}

func reapPaperLock(root *os.Root) error {
	b, err := read(root, paperLockPath, 32)
	if err != nil {
		return err
	}
	st, err := inspect(root, paperLockPath)
	if err != nil || st.Mode() != 0600 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errUnsafe
	}
	if len(b) != 0 {
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || pid <= 0 || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return errors.New("active or invalid paper-run lock")
		}
	}
	return root.Remove(paperLockPath)
}

func syncPaperDir(root *os.Root, dir string) error {
	f, err := root.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func present(root *os.Root, path string) bool {
	_, err := root.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist) // unsafe paths are never absent
}

// All temporary names stay outside verifier-enumerated round/decision dirs.
// Link gives immutable evidence atomic NOREPLACE semantics under os.Root.
func installPaper(root *os.Root, name string, data []byte, immutable bool) error {
	if len(data) == 0 || !fs.ValidPath(name) || !(strings.HasPrefix(name, paperDir) || strings.HasPrefix(name, refDir)) {
		return errUnsafe
	}
	if err := checkDir(root, filepath.Dir(name)); err != nil {
		return err
	}
	if _, err := inspect(root, name); err == nil && immutable {
		return fmt.Errorf("immutable paper record already exists: %s", name)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(installPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(installPath)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if immutable {
		if err = root.Link(installPath, name); err == nil {
			err = root.Remove(installPath)
		}
	} else {
		err = root.Rename(installPath, name)
	}
	if err != nil {
		return err
	}
	return syncPaperDir(root, filepath.Dir(name))
}

func (p *paperFactory) store(name string, data []byte, immutable bool) error {
	if err := p.transition("before:" + name); err != nil {
		return err
	}
	if err := installPaper(p.root, name, data, immutable); err != nil {
		return err
	}
	return p.transition("after:" + name)
}

func (p *paperFactory) storeJSON(name string, v any, immutable bool) error {
	raw, err := novelty.Canonical(v)
	if err != nil {
		return err
	}
	return p.store(name, raw, immutable)
}

// State is a dashboard for humans. No decision, attempt number, budget or
// authorization is ever taken from it, even when it survived a crash.
func (p *paperFactory) state(action string) error {
	s := paper.PaperState{SchemaVersion: paper.PaperStateSchema, RunID: p.problem.RunID,
		VenueProfile: p.opts.VenueProfile, MaxRounds: p.opts.MaxRounds, Round: p.round,
		Attempt: p.attempt, DowngradeCount: p.mode.DowngradeCount, NextAction: action}
	if p.q != nil {
		s.CheckpointSHA256 = p.q.checkpointHash
	}
	if p.next > 0 {
		s.DecisionSHA256 = p.decisions[p.next-1].hash
	}
	b, err := novelty.Canonical(s)
	if err != nil {
		return err
	}
	return installPaper(p.root, paperStatePath, b, false)
}

func countPaperSeries(root *os.Root, dir, prefix, pattern string, limit int) (int, error) {
	dir = strings.TrimSuffix(dir, "/")
	if err := checkDir(root, dir); err != nil {
		return 0, err
	}
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) {
			return series(root, dir, prefix, pattern, limit)
		}
	}
	return 0, nil
}

func decisionFile(n int) string { return fmt.Sprintf("%s/d%02d.json", decisionsDir, n) }

// A crash can leave the mirror exactly one append behind the authenticated
// log. Never repair an unrelated mirror or a broken signature/hash chain.
func (p *paperFactory) decisionsOnDisk(repair bool) error {
	n, err := countPaperSeries(p.root, decisionsDir, "", "d%02d.json", 7)
	if err != nil {
		return err
	}
	if n == 0 {
		if present(p.root, decisionPath) || present(p.root, ownerOverridePath) {
			return errors.New("orphan PC decision or owner override")
		}
		return nil
	}
	err = p.readDecisions()
	if err == nil || !repair || len(p.decisions) != n {
		return err
	}
	if present(p.root, decisionPath) {
		mirror, readErr := document(p.root, decisionPath, maxDocument)
		if readErr != nil || digest(mirror) != p.decisions[n-1].value.PrevDecisionSHA256 {
			return err
		}
	}
	return p.syncDecision(n)
}

func (p *paperFactory) syncDecision(n int) error {
	raw, err := document(p.root, decisionFile(n), maxDocument)
	if err != nil || digest(raw) != p.decisions[n-1].hash {
		return errors.New("decision changed before mirror synchronization")
	}
	return p.store(decisionPath, raw, false)
}

// Replay closed predecessors with the independent verifier. A signed
// rebuttal/downgrade receipt is already a handoff, even if the next round
// directory and its delta do not exist yet.
func (p *paperFactory) restore(repair bool) error {
	if err := p.decisionsOnDisk(repair); err != nil {
		return err
	}
	n, err := countPaperSeries(p.root, roundsDir, "", "r%d", 3)
	if err != nil {
		return err
	}
	if n > p.opts.MaxRounds {
		return errors.New("existing history exceeds --max-rounds")
	}
	p.round = 1
	// startRound uses the final receipt only as a round boundary and a
	// frozen-input reference. Until the current build exists use the next
	// round boundary, not an untrusted counter in paper_state.json.
	p.sealed = &sealedPaper{meta: paper.BuildMetaV2{VenueProfile: p.opts.VenueProfile,
		ProofProfileSHA256: p.profileHash, SourceExtractsSHA256: p.sourcesHash}}
	for ; p.round <= n; p.round++ {
		path := roundDir(p.round) + "round_receipt.json"
		if p.round == n && !present(p.root, path) {
			break
		}
		r, _, err := readJSON[paper.RoundReceipt](p.root, path)
		if err != nil || !novelty.VerifyV3(p.policy, novelty.V3RoundReceipt, r, r.Signature) {
			return errors.New("invalid signed round receipt")
		}
		if r.NextAction == "terminal" {
			if p.round != n {
				return errors.New("unexpected round after terminal receipt")
			}
			break
		}
		if p.round >= p.opts.MaxRounds {
			return errors.New("signed handoff exceeds --max-rounds")
		}
		p.sealed.receipt.Round = p.round + 1
		q, err := p.startRound(p.round)
		if err != nil {
			return err
		}
		if err := q.replay(); err != nil {
			return err
		}
		if err := q.complete(); err != nil {
			return err
		}
		p.remember(q)
	}
	for _, d := range p.decisions[p.next:] {
		if d.value.Round != p.round || p.round > n {
			return errors.New("decision outside the current signed history")
		}
	}
	return nil
}

func livePaperPath(name string) string {
	switch name {
	case "source_extracts.md":
		return admission.ExtractsPath
	case "DEFENSE_RU.md":
		return defensePath
	}
	return paperDir + name
}

// The verifier's exact pinned file set is the snapshot manifest. No recursive
// copy of a mutable run directory, lock, state, audit or stale page is allowed.
func (p *paperFactory) snapshot(s *sealedPaper) error {
	final := roundDir(p.round) + "snapshot"
	if present(p.root, final) {
		return s.snapshotInventory(p.root)
	}
	tmp := paperDir + ".snapshot-" + rand.Text()
	if err := p.root.Mkdir(tmp, 0700); err != nil {
		return err
	}
	defer p.root.RemoveAll(tmp)
	for name, hash := range s.files {
		data, err := document(p.root, livePaperPath(name), 128<<20)
		if err != nil || digest(data) != hash {
			return fmt.Errorf("changed before snapshot: %s", name)
		}
		dest := tmp + "/" + name
		if err := paperMkdir(p.root, filepath.Dir(dest)); err != nil {
			return err
		}
		if err := installPaper(p.root, dest, data, true); err != nil {
			return err
		}
	}
	if err := p.transition("before:" + final); err != nil {
		return err
	}
	if err := p.root.Rename(tmp, final); err != nil {
		return err
	}
	if err := syncPaperDir(p.root, filepath.Dir(final)); err != nil {
		return err
	}
	if err := p.transition("after:" + final); err != nil {
		return err
	}
	return s.snapshotInventory(p.root)
}

func (p *paperFactory) once(path string, b []byte) error {
	if !present(p.root, path) {
		return p.store(path, b, true)
	}
	old, err := document(p.root, path, maxDocument)
	if err != nil || !bytes.Equal(old, b) {
		return fmt.Errorf("conflicting immutable record: %s", path)
	}
	return nil
}

func (p *paperFactory) checkpoint(c int, event, waiver string) error {
	q := p.q
	if q.sequence == q.steps {
		if q.steps >= 6 || present(p.root, roundDir(p.round)+"round_receipt.json") || p.next < len(p.decisions) {
			return errors.New("missing or out-of-budget checkpoint")
		}
		all := []int{0, 1, 2, 3}
		b := q.build.bindings
		cp := paper.RoundCheckpoint{SchemaVersion: paper.RoundCheckpointSchema, RunID: p.problem.RunID, Round: p.round,
			Sequence: q.sequence + 1, Event: event, ExecutedContours: all[:c+1], UnexecutedContours: all[c+1:],
			PrevCheckpointSHA256: q.checkpointHash, BuildMetaSHA256: b.BuildMetaSHA256, C0AttemptSHA256: q.build.receipt.C0AttemptSHA256,
			Contour0ReceiptSHA256: b.Contour0ReceiptSHA256, AuthorizingWaiverSHA256: waiver}
		if c > 0 {
			cp.ReviewSHA256 = q.reviews[c].hash
		}
		var err error
		if cp.Signature, err = p.sign(novelty.V3RoundCheckpoint, cp); err != nil {
			return err
		}
		if err := p.storeJSON(fmt.Sprintf("%scheckpoint_%02d.json", roundDir(p.round), cp.Sequence), cp, true); err != nil {
			return err
		}
		q.steps++
	}
	return q.step(c, event, waiver)
}

func (p *paperFactory) closeRound(c int, action string) error {
	q := p.q
	name := roundDir(p.round) + "round_receipt.json"
	if q.sequence != q.steps {
		return errors.New("extra checkpoints after round closure")
	}
	if !present(p.root, name) {
		if p.next < len(p.decisions) {
			return errors.New("missing previously committed round receipt")
		}
		all := []int{0, 1, 2, 3}
		r := paper.RoundReceipt{SchemaVersion: paper.RoundReceiptSchema, RunID: p.problem.RunID, Round: p.round,
			PrevRoundReceiptSHA256: p.bindingsV2.PriorRoundReceiptSHA256, CheckpointSHA256: q.checkpointHash,
			BuildMetaSHA256: q.build.bindings.BuildMetaSHA256, ExecutedContours: all[:c+1], UnexecutedContours: all[c+1:],
			DowngradeAppliedInRound: action == "downgrade_redraft", NextAction: action}
		var err error
		if r.Signature, err = p.sign(novelty.V3RoundReceipt, r); err != nil {
			return err
		}
		if err := p.storeJSON(name, r, true); err != nil {
			return err
		}
	}
	q.files["round_receipt.json"] = true
	return q.closeRound(c, action)
}

func (p *paperFactory) decide(c int, outcome string, waivable bool, promoted map[string]string, html string) (signedDecision, error) {
	q := p.q
	var zero signedDecision
	all := []int{0, 1, 2, 3}
	d := paper.PCDecision{SchemaVersion: paper.PCDecisionSchema, RunID: p.problem.RunID, Sequence: p.next + 1, Round: p.round,
		Outcome: outcome, RejectedAtContour: -1, Waivable: waivable, ExecutedContours: all[:c+1], UnexecutedContours: all[c+1:],
		AuthorizingWaiverSHA256: p.authorization, CheckpointSHA256: q.checkpointHash, RoundReceiptSHA256: q.receiptHash,
		BuildMetaSHA256: q.build.bindings.BuildMetaSHA256, PromotedSHA256: promoted, ExplorerHTMLSHA256: html}
	if outcome == paperRejected {
		d.RejectedAtContour = c
	}
	if p.next > 0 {
		d.PrevDecisionSHA256 = p.decisions[p.next-1].hash
		if p.authorization == "" {
			return zero, errors.New("decision continuation requires an authenticated waiver")
		}
	}
	if p.next == len(p.decisions) {
		if d.Sequence > 7 || q.sequence != q.steps {
			return zero, errors.New("invalid decision budget or checkpoint frontier")
		}
		var err error
		if d.Signature, err = p.sign(novelty.V3PCDecision, d); err != nil {
			return zero, err
		}
		raw, err := novelty.Canonical(d)
		if err != nil {
			return zero, err
		}
		if err := p.store(decisionFile(d.Sequence), raw, true); err != nil {
			return zero, err
		}
		p.decisions = append(p.decisions, signedDecision{d, digest(raw)})
		if err := p.syncDecision(d.Sequence); err != nil {
			return zero, err
		}
	}
	// readDecisions authenticated the envelope and chain. Unlike the final
	// acceptance verifier we also replay permanent nonwaivable rejections.
	step := p.decisions[p.next]
	actual := step.value
	if actual.Round != d.Round || actual.Outcome != d.Outcome || actual.Waivable != d.Waivable || actual.RejectedAtContour != d.RejectedAtContour ||
		!contourOrder(c, actual.ExecutedContours, actual.UnexecutedContours) || actual.AuthorizingWaiverSHA256 != d.AuthorizingWaiverSHA256 ||
		actual.CheckpointSHA256 != d.CheckpointSHA256 || actual.RoundReceiptSHA256 != d.RoundReceiptSHA256 || actual.BuildMetaSHA256 != d.BuildMetaSHA256 ||
		actual.ExplorerHTMLSHA256 != html || !maps.Equal(actual.PromotedSHA256, promoted) {
		return zero, errors.New("decision inconsistent with signed frontier")
	}
	p.next++
	p.authorization = ""
	return step, nil
}

// The owner can optionally pin the exact rejection and finding set seen when
// deciding. Neither paths, classifications nor a proposed payload are inputs.
type PaperOverrideOptions struct {
	RunDir, PolicyPath, TargetOutcome, Rationale string
	Round                                        int
	TargetArtifactSHA256                         string
	FindingSHA256                                []string
}

func PaperOverrideSign(ctx context.Context, opts PaperOverrideOptions) (paper.OwnerOverrideEnvelope, error) {
	var zero paper.OwnerOverrideEnvelope
	if strings.TrimSpace(opts.Rationale) == "" || !slices.Contains([]string{paper.AdvanceToPC, paper.AdvanceToContour3, paper.ArchiveOnly, paper.ReadyForArXiv}, opts.TargetOutcome) {
		return zero, errors.New("a valid --target-outcome and --rationale are required")
	}
	p, release, err := openPaper(ctx, PaperOptions{RunDir: opts.RunDir, PolicyPath: opts.PolicyPath}, false)
	if err != nil {
		return zero, err
	}
	defer release()
	if err := p.restore(false); err != nil {
		return zero, err
	}
	if p.next == len(p.decisions) || present(p.root, ownerOverridePath) || opts.Round != 0 && opts.Round != p.round {
		return zero, errors.New("no matching pending owner decision")
	}
	last := p.decisions[len(p.decisions)-1]
	d := last.value
	if d.Outcome != paperRejected || !d.Waivable || d.Round != p.round || !slices.Contains([]int{0, 2, 3}, d.RejectedAtContour) {
		return zero, errors.New("AW-01: non-waivable decision")
	}
	q, err := p.overrideRound(d.RejectedAtContour)
	if err != nil {
		return zero, err
	}
	o, path, err := q.ownerRequest(last, opts)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	sig, err := p.sign(novelty.V3OwnerPaperOverride, o)
	if err != nil {
		return zero, err
	}
	env := paper.OwnerOverrideEnvelope{Override: o, OwnerSignature: sig}
	if err := p.storeJSON(path, env, true); err != nil {
		return zero, err
	}
	return env, nil
}

// Replay the exact closed prefix for the signing helper. It cannot invoke a
// reviewer, mint sweep evidence, repair a chain, or advance a checkpoint.
func (p *paperFactory) overrideRound(c int) (*roundReplay, error) {
	raw, err := document(p.root, buildPath, maxDocument)
	if err != nil {
		return nil, err
	}
	p.sealed, err = p.loadSealed(paperDir, raw)
	if err != nil {
		return nil, err
	}
	if p.sealed.receipt.Round != p.round || p.sealed.meta.SourceExtractsSHA256 != p.sourcesHash {
		return nil, errors.New("stale waiver build")
	}
	if c != 0 {
		if err := p.check(6); err != nil {
			return nil, err
		}
	}
	q, err := p.startRound(p.round)
	if err != nil {
		return nil, err
	}
	if err := q.verifyRejection(c); err != nil {
		return nil, err
	}
	if q.sequence != q.steps || p.next != len(p.decisions) || p.authorization != "" {
		return nil, errors.New("unconsumed history before override")
	}
	if c != 3 {
		delete(q.files, "round_receipt.json")
	}
	entries, err := fs.ReadDir(p.root.FS(), strings.TrimSuffix(roundDir(p.round), "/"))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !q.files[e.Name()] {
			return nil, fmt.Errorf("unexpected override history: %s", e.Name())
		}
	}
	for _, spec := range contours[1:] {
		for _, name := range []string{spec.report, spec.review, spec.structured} {
			if present(p.root, refDir+name) {
				return nil, errors.New("premature promotion before owner override")
			}
		}
	}
	return q, nil
}

func (q *roundReplay) verifyRejection(c int) error {
	if q.build.receipt.C0Status == paper.C0WaivableFatal {
		d, err := q.pause(0)
		if err != nil || c == 0 {
			return err
		}
		if err := q.advance(0, d); err != nil {
			return err
		}
	} else if c == 0 {
		return errors.New("AW-01: no disputed Contour 0 failure")
	} else if err := q.step(0, "c0_pass", ""); err != nil {
		return err
	}
	q.evidence.EffectivePass[0] = true
	if err := q.review(1); err != nil {
		return err
	}
	if q.reviews[1].env.Verdict != "APPROVE" {
		return errors.New("AW-01: formal review did not pass")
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
	case paperRejected:
		d, err := q.pause(2)
		if err != nil || c == 2 {
			return err
		}
		if err := q.advance(2, d); err != nil {
			return err
		}
	case paper.ReadyForArXiv:
		if err := q.step(2, "c2_pass", ""); err != nil {
			return err
		}
	default:
		return errors.New("AW-01: no eligible A* transition")
	}
	if c != 3 {
		return errors.New("AW-01: no disputed A* rejection")
	}
	q.evidence.EffectivePass[2] = true
	if err := q.review(3); err != nil {
		return err
	}
	q.evidence.Editor = q.reviews[3].editor
	if err := q.step(3, "c3_exhausted", ""); err != nil {
		return err
	}
	if err := q.closeRound(3, "terminal"); err != nil {
		return err
	}
	_, err := q.decision(3, paperRejected)
	return err
}

func (q *roundReplay) ownerRequest(last signedDecision, opts PaperOverrideOptions) (paper.OwnerOverride, string, error) {
	var zero paper.OwnerOverride
	d, s, e := last.value, q.build, q.evidence
	c := d.RejectedAtContour
	path, target := ownerOverridePath, last.hash
	switch opts.TargetOutcome {
	case paper.AdvanceToPC:
		path, target = roundDir(d.Round)+"c0_waiver.json", s.receipt.C0AttemptSHA256
	case paper.AdvanceToContour3:
		if c != 2 {
			return zero, "", errors.New("AW-01: cannot skip a contour")
		}
		path, target = roundDir(d.Round)+"c2_waiver.json", q.reviews[2].hash
	}
	if opts.TargetArtifactSHA256 != "" && opts.TargetArtifactSHA256 != target {
		return zero, "", errors.New("stale override target digest")
	}
	o := paper.OwnerOverride{SchemaVersion: paper.OwnerOverrideSchema, RunID: d.RunID, Round: d.Round,
		TargetArtifactSHA256: target, AuditReceiptSHA256: s.bindings.AuditReceiptSHA256, BuildMetaSHA256: d.BuildMetaSHA256,
		PaperTeXSHA256: s.meta.PaperTeXSHA256, PaperPDFSHA256: s.meta.PaperPDFSHA256, TargetOutcome: opts.TargetOutcome,
		Rationale: strings.TrimSpace(opts.Rationale), SignedAtUTC: time.Now().UTC().Format(time.RFC3339)}
	if c == 0 {
		for _, f := range s.attempt.Findings {
			raw, err := novelty.Canonical(f)
			if err != nil {
				return zero, "", err
			}
			o.OverriddenFindings = append(o.OverriddenFindings, paper.OverriddenFinding{Contour: c, FindingID: f.FindingID, FindingCode: string(f.Code), FindingSHA256: digest(raw)})
		}
	} else {
		for _, id := range slices.Sorted(maps.Keys(q.reviews[c].findings)) {
			f := q.reviews[c].findings[id]
			if f.severity == "FATAL" || f.severity == "MAJOR" {
				o.OverriddenFindings = append(o.OverriddenFindings, paper.OverriddenFinding{Contour: c, FindingID: id, FindingCode: f.category, FindingSHA256: f.hash})
			}
		}
	}
	if len(opts.FindingSHA256) > 0 {
		var hashes []string
		for _, f := range o.OverriddenFindings {
			hashes = append(hashes, f.FindingSHA256)
		}
		slices.Sort(hashes)
		if !slices.Equal(hashes, slices.Sorted(slices.Values(opts.FindingSHA256))) {
			return zero, "", errors.New("stale, duplicate or incomplete override finding digests")
		}
	}
	// Only called on the reconstructed, authenticated prefix above. AW-01
	// derives its own mandatory set and compares every canonical finding.
	e.Decision, e.TargetArtifactSHA256 = d, target
	e.AuditReceiptSHA256, e.PaperTeXSHA256, e.PaperPDFSHA256 = s.bindings.AuditReceiptSHA256, s.meta.PaperTeXSHA256, s.meta.PaperPDFSHA256
	e.Attempt, e.Lint = s.attempt, s.lint
	e.Stages1To5Verified, e.IndependenceVerified, e.SignaturesVerified, e.IntegrityVerified = true, true, true, true
	e.DefenseVerified, e.DraftSealed, e.SnapshotSealed = true, true, true
	if err := paper.CheckOverrideEligibility(o, e); err != nil {
		return zero, "", fmt.Errorf("AW-01: %w", err)
	}
	return o, path, nil
}

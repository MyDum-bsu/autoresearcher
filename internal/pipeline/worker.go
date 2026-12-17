package pipeline

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/v6/verifier"
)

// Each worker supplies cumulative, confirmed completions. In particular,
// hc-space --bg exiting successfully is NOT a completion of the Herdr task.
type worker struct {
	completed func(context.Context) (int, error)
	exited    <-chan struct{}
	stop      func() error
}

// Test workers publish this record by atomic rename. With no record, a
// long-running worker is still in its first wave regardless of poll count.
type WaveState struct {
	WavesCompleted int `json:"waves_completed"`
}

func waveRecord(root *os.Root) (int, error) {
	b, err := read(root, wavePath, 4096)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	var state WaveState
	if err != nil || novelty.Decode(b, &state) != nil || state.WavesCompleted < 0 {
		return 0, errors.New("invalid worker wave record")
	}
	return state.WavesCompleted, nil
}

func localWorker(root *os.Root, command string) (worker, error) {
	// Only the explicit CLI test override is a shell program. No run field,
	// path or metadata is interpolated into it.
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = root.Name()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return worker{}, err
	}
	exit := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exit)
	}()
	return worker{
		completed: func(context.Context) (int, error) { return waveRecord(root) },
		exited:    exit,
		stop: sync.OnceValue(func() error {
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if err != nil && !errors.Is(err, syscall.ESRCH) {
				return err
			}
			<-exit
			return nil
		}),
	}, nil
}

func shellArg(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// The goal verifier runs in the trusted repository so that novelty can find
// the local DND registry even for runs in a separate workspace. It cannot
// write the authoritative audit receipt; the controller verifies independently.
func goalCommand(r *run, o verifier.Options) (string, error) {
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		return "", err
	}
	args := append(o.Clearance.VerifyArgs(o.Track, o.ProblemID), "--challenge", o.ChallengePath, "--solution", o.SolutionPath, "--target", o.TargetDecl)
	if o.ChallengeDecl != "" {
		args = append(args, "--challenge-decl", o.ChallengeDecl)
	}
	if o.LeanRoot != "" {
		args = append(args, "--lean-root", o.LeanRoot)
	}
	cmd := "cd " + shellArg(repo) + " && " + shellArg(bin) + " verify"
	for _, arg := range args {
		cmd += " " + shellArg(arg)
	}
	if strings.ContainsAny(cmd, "\r\n\x00") {
		return "", errors.New("invalid worker argument")
	}
	// pi-persistent parses the double-quoted flag first, then a shell runs it.
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(cmd)
	cap := r.problem.BudgetCap
	return fmt.Sprintf(`/goal --wall %dm --waves %d --no-progress %d --verify "%s" Prove the immutable 01_intake/Challenge.lean target from 01_intake/problem.json. Edit only 04_proof/Solution/*.lean and 04_proof/BARRIER_REPORT.md.`,
		cap.MaxWallMinutes, cap.MaxWaves, cap.StallWaves, quoted), nil
}

func herdrWorker(ctx context.Context, r *run, o verifier.Options) (worker, error) {
	goal, err := goalCommand(r, o)
	if err != nil {
		return worker{}, err
	}
	hc, err := exec.LookPath("hc")
	if err != nil {
		return worker{}, err
	}
	name := "ar-proof-" + rand.Text()
	w := worker{
		completed: func(ctx context.Context) (int, error) { return herdrTurns(ctx, hc, name) },
		stop: sync.OnceValue(func() error {
			// Cleanup must outlive cancellation of the budget context. Always
			// attempt the kill, even if keep failed or timed out.
			return errors.Join(hcStop(hc, "keep", "--off", name), hcStop(hc, "kill", name))
		}),
	}
	start, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(start, "hc-space", "Autoresearcher", "--bg", "--name", name, "--cwd", r.root.Name(), r.problem.WorkerTemplate(), goal)
	if err := cmd.Run(); err != nil {
		return worker{}, errors.Join(errors.New("cannot launch Herdr proof worker"), w.stop())
	}
	return w, nil
}

func hcStop(hc string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, hc, args...).Run(); err != nil {
		return fmt.Errorf("hc %s failed", args[0])
	}
	return nil
}

// Herdr exposes terminal status via `hc get` (not `hc status`). Its turn
// number is the completed-turn watermark; a working/idle poll is not a wave.
func herdrTurns(ctx context.Context, hc, name string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, hc, "get", "--json", name).Output()
	var terminal struct {
		State string `json:"state"`
		Turn  *int   `json:"turn"`
	}
	// This is an external, extensible status API, not a research artifact.
	if err != nil || json.Unmarshal(data, &terminal, jsontext.AllowDuplicateNames(false)) != nil || terminal.State != "live" || terminal.Turn == nil || *terminal.Turn < 0 {
		return 0, errors.New("cannot confirm live Herdr worker status")
	}
	return *terminal.Turn, nil
}

func (r *run) verifierOptions(leanRoot string) verifier.Options {
	p := r.problem
	path := func(rel string) string { return filepath.Join(r.root.Name(), rel) }
	return verifier.Options{
		Clearance: novelty.Config{PolicyPath: r.policyPath, ClearancePath: path(admission.ClearancePath), ProverFamily: p.ProverFamily, Domain: p.DomainProfile},
		Track:     p.Track, ProblemID: p.ProblemID, TargetDecl: p.TargetDecl, ChallengeDecl: p.ChallengeDecl,
		ChallengePath: path(admission.ChallengePath), SolutionPath: path(solutionDir), LeanRoot: leanRoot,
	}
}

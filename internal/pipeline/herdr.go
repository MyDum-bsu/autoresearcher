package pipeline

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"autoresearcher/internal/v6/verifier"
)

type herdr struct {
	hc, name string
	baseline int
	session  *piSession
	exit     chan struct{}
}

func spaceCommand(home string) (string, error) {
	path, err := exec.LookPath("hc-space")
	if err == nil {
		return path, nil
	}
	fallback := filepath.Join(home, ".local", "bin", "hc-space")
	st, statErr := os.Lstat(fallback)
	if statErr != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return "", err
	}
	return fallback, nil
}

func herdrWorker(ctx context.Context, r *run, o verifier.Options) (worker, error) {
	goal, err := goalCommand(r, o)
	if err != nil {
		return worker{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return worker{}, err
	}
	space, err := spaceCommand(home)
	if err != nil {
		return worker{}, err
	}
	hc, err := exec.LookPath("hc")
	if err != nil {
		return worker{}, err
	}
	session, err := snapshotSessions(filepath.Join(home, ".pi", "agent", "sessions"), r.root.Name())
	if err != nil {
		return worker{}, err
	}
	h := &herdr{hc: hc, name: "ar-proof-" + strings.ToLower(rand.Text())[:16], session: session, exit: make(chan struct{})}
	w := worker{completed: h.completed, exited: h.exit, stop: sync.OnceValue(h.stop)}
	if err := h.launch(ctx, space, r, goal); err != nil {
		return worker{}, errors.Join(err, w.stop())
	}
	return w, nil
}

// A template prepends its own instructions to a launch task. Only a separate
// send after startup delivers '/' at byte zero to Pi's command dispatcher.
func (h *herdr) launch(ctx context.Context, space string, r *run, goal string) error {
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, space, "Autoresearcher", "--bg", "--name", h.name, "--cwd", r.root.Name(), r.problem.WorkerTemplate())
	if err := cmd.Run(); err != nil {
		return errors.New("cannot launch Herdr proof worker")
	}
	if err := exec.CommandContext(ctx, h.hc, "wait", "--timeout", "150", h.name).Run(); err != nil {
		return errors.New("Herdr proof worker startup failed")
	}
	t, err := h.get(ctx)
	if err != nil || t.gone() || (t.Status.State != "idle" && t.Status.State != "done") {
		return errors.New("Herdr proof worker not ready")
	}
	h.baseline = *t.Turn
	if err := exec.CommandContext(ctx, h.hc, "send", h.name, goal).Run(); err != nil {
		return errors.New("cannot deliver standalone proof goal")
	}
	return nil
}

type terminal struct {
	State  string `json:"state"`
	Turn   *int   `json:"turn"`
	Status struct {
		State string `json:"state"`
	} `json:"status"`
	Error struct {
		Kind string `json:"kind"`
	} `json:"error"`
}

func (t terminal) gone() bool {
	return t.State == "finished" || t.State == "exited" || t.State == "" && t.Error.Kind == "not_found"
}

func (t terminal) settled(baseline int) bool {
	if t.gone() {
		return true
	}
	switch t.Status.State {
	case "idle", "done", "error":
		return *t.Turn > baseline
	}
	return false
}

func (h *herdr) get(ctx context.Context) (terminal, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// hc reports not_found as JSON on stderr with a nonzero exit code.
	data, err := exec.CommandContext(ctx, h.hc, "get", "--json", h.name).CombinedOutput()
	var t terminal
	if json.Unmarshal(data, &t, jsontext.AllowDuplicateNames(false)) != nil {
		return terminal{}, errors.New("invalid Herdr terminal status")
	}
	if !t.gone() && (err != nil || t.State != "live" || t.Turn == nil || *t.Turn < 0) {
		return terminal{}, errors.New("cannot confirm Herdr terminal status")
	}
	return t, nil
}

// OSC 7501 stays working for the entire goal, including all rotations. Turn
// changes can confirm settlement, but only Pi's journal can charge a wave.
func (h *herdr) completed(ctx context.Context) (int, error) {
	t, err := h.get(ctx)
	if err != nil {
		return 0, err
	}
	if err := h.session.poll(); err != nil {
		return 0, err
	}
	if t.settled(h.baseline) || h.session.terminal {
		select {
		case <-h.exit:
		default:
			close(h.exit)
		}
	}
	return h.session.waves, nil
}

func (h *herdr) stop() error {
	// Always attempt both operations, even after budget cancellation. A
	// concurrent clean exit is success, not grounds to discard a kernel proof.
	err := errors.Join(h.stopCommand("keep", "--off"), h.stopCommand("kill"))
	if err == nil {
		return nil
	}
	t, checkErr := h.get(context.Background())
	if checkErr == nil && t.gone() {
		return nil
	}
	return errors.Join(err, checkErr)
}

func (h *herdr) stopCommand(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, h.hc, append(args, h.name)...).Run(); err != nil {
		return fmt.Errorf("hc %s failed", args[0])
	}
	return nil
}

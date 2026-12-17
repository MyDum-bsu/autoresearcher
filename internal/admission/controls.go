package admission

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"autoresearcher/internal/v6/tracks"
)

const (
	graveyard = "domains.ogu_aro.graveyard_witnesses.replay"
	battery   = "verification.falsifiers.battery_t1_t7"
	registry  = "domains/ogu_aro/graveyard_witnesses/registry.json"
)

// Controls belong to the operator checkout, never the run. Changes to these
// scientific inputs require a deliberate re-pin, not a new path from the author.
var controlPins = map[string]string{
	registry: "28bb7fc0d32208a3600b4ef6c49cad48bc054afb37866480dd7af4aadb407f95",
	"domains/ogu_aro/graveyard_witnesses/replay.py":            "426a67326ebf246e3b4dd8bb13b179e8ef6aadb2f85a9e1333112f191d6163c2",
	"domains/ogu_aro/domain_adapter.py":                        "18069c878cdb178223eca59ae5533f1aeefd87d979efc4106e2fe12f2596cbb7",
	"verification/falsifiers/battery_t1_t7.py":                 "e3c8235c8f37b1362df4619cc5d8f98a4120741164a0f1e860870109d1e5f2e0",
	"verification/oracles/exact_lp.py":                         "d4b9cd99b995ee216904821cfc242fdf4415bf2aac43655d373f4548431cdc08",
	"verification/falsifiers/sympy_counterexample_template.py": "b493ee50d5ddcfc5bfcb44a898a4ba636e6e7a69025c3c46c81d9c7a224990a2",
	"verification/falsifiers/tests/test_falsifiers.py":         "d10e4960cda4a80a6cfd291486a1f6d1ac12302854d3a2f307727a4f9b7b73aa",
}

type controls struct {
	repo string
	ids  map[string]bool
}

func pinnedControls(hint string) (controls, error) {
	// Layer1Challenge resolves its local registries from the working checkout.
	// Do not allow --repo-root to switch the signer to a different authority.
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		return controls{}, err
	}
	if hint != "" {
		if path, err := cleanPath(hint); err != nil || path != repo {
			return controls{}, errors.New("--repo-root must match local novelty registry root")
		}
	}
	root, err := openDir(repo)
	if err != nil {
		return controls{}, err
	}
	defer root.Close()
	var raw []byte
	for path, pin := range controlPins {
		data, err := read(root, path, maxInput)
		if err != nil || sha(data) != pin {
			return controls{}, fmt.Errorf("%w: repository control pin mismatch: %s", ErrCanned, path)
		}
		if path == registry {
			raw = data
		}
	}
	var r struct {
		Version   int `json:"schema_version"`
		Witnesses []struct {
			ID string `json:"id"`
		} `json:"witnesses"`
	}
	if json.Unmarshal(raw, &r, jsontext.AllowDuplicateNames(false)) != nil || r.Version != 1 || len(r.Witnesses) == 0 {
		return controls{}, ErrCanned
	}
	c := controls{repo: repo, ids: map[string]bool{}}
	for _, w := range r.Witnesses {
		if w.ID == "" || c.ids[w.ID] {
			return controls{}, ErrCanned
		}
		c.ids[w.ID] = true
	}
	return c, nil
}

func (c controls) validReplay(data []byte) bool {
	seen := make(map[string]bool)
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) != 2 || seen[f[0]] || !c.ids[f[0]] || !validSHA(f[1]) {
			return false
		}
		seen[f[0]] = true
	}
	return len(seen) > 0 && len(seen) == len(c.ids)
}

func validBattery(data []byte) bool {
	var b struct {
		Status string `json:"status"`
		Passed int    `json:"passed"`
		Total  int    `json:"total"`
		Cases  []struct {
			ID     string `json:"case_id"`
			Passed bool   `json:"passed"`
		} `json:"cases"`
	}
	if json.Unmarshal(data, &b, jsontext.AllowDuplicateNames(false)) != nil || b.Status != "ok" || b.Passed != 7 || b.Total != 7 || len(b.Cases) != 7 {
		return false
	}
	for i, test := range b.Cases {
		if !test.Passed || test.ID != fmt.Sprintf("T%d", i+1) {
			return false
		}
	}
	return true
}

func (c controls) paired(ctx context.Context, args ...string) ([]byte, error) {
	plain, err := python(ctx, pythonOptions{dir: c.repo}, args...)
	if err != nil {
		return nil, err
	}
	optimized, err := python(ctx, pythonOptions{dir: c.repo, optimized: true}, args...)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 || !bytes.Equal(plain, optimized) {
		return nil, ErrCanned
	}
	return plain, nil
}

// OGU-ARO is currently the only executable domain pack. The other profiles
// also use the repository's exact LP and general symbolic refutation controls;
// neither contract-only plugins nor candidate-authored checks can replace them.
const exactChecks = `import unittest
from verification.falsifiers.tests.test_falsifiers import TestExactLP, TestSymPyCounterexampleTemplate
suite = unittest.TestSuite(unittest.defaultTestLoader.loadTestsFromTestCase(c)
                           for c in (TestExactLP, TestSymPyCounterexampleTemplate))
r = suite.run(unittest.TestResult())
if not r.wasSuccessful() or r.skipped or r.testsRun != 8:
    raise SystemExit(1)
print("8/8")`

func (c controls) run(ctx context.Context, domain string) error {
	replay, err := c.paired(ctx, "-m", graveyard)
	if err != nil || !c.validReplay(replay) {
		return fmt.Errorf("%w: Graveyard replay failed", errors.Join(ErrCanned, err))
	}
	results, err := c.paired(ctx, "-m", battery, "--json")
	if err != nil || !validBattery(results) {
		return fmt.Errorf("%w: T1-T7 calibration failed", errors.Join(ErrCanned, err))
	}
	if domain != "bsu-control" {
		checks, err := c.paired(ctx, "-c", exactChecks)
		if err != nil || string(checks) != "8/8\n" {
			return fmt.Errorf("%w: exact falsifiers failed", errors.Join(ErrCanned, err))
		}
	}
	return nil
}

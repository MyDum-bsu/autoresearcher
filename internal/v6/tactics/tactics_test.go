package tactics

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFindRepoRootAndPython(t *testing.T) {
	root, py, err := FindRepoRootAndPython()
	if err != nil {
		t.Fatalf("FindRepoRootAndPython: %v", err)
	}
	if root == "" || py == "" {
		t.Fatalf("unexpected empty values: root=%q py=%q", root, py)
	}
}

func TestRepairSmoke(t *testing.T) {
	root, _, err := FindRepoRootAndPython()
	if err != nil {
		t.Fatalf("FindRepoRootAndPython: %v", err)
	}
	tmp := t.TempDir()
	res, err := Repair(context.Background(), RepairOptions{
		File:        filepath.Join(root, "verification", "v6_controls", "apollo_demo", "Broken.lean"),
		Out:         filepath.Join(tmp, "Repaired.lean"),
		TelemetryDB: filepath.Join(tmp, "tel.db"),
		RunID:       "go-tactics-test",
		Track:       "track0",
		ProblemID:   "apollo-demo",
	})
	if err != nil {
		t.Fatalf("Repair failed: %v", err)
	}
	if !res.CompiledOK || res.SorryAfter != 0 || res.TacticCascadeHits != 5 {
		t.Fatalf("unexpected repair result: %+v", res)
	}
}

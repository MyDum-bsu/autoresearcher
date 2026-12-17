package tracks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDoNotDuplicateGate(t *testing.T) {
	reg, err := LoadDNDRegistry("")
	if err != nil {
		t.Fatalf("LoadDNDRegistry: %v", err)
	}

	blockedCases := []string{
		"Riemann Hypothesis",
		"GRH",
		"abc conjecture",
		"Vojta",
		"Zilber-Pink",
		"Kakeya R3",
		"Sendov",
		"Lonely Runner n=8",
		"Lonely Runner n=9",
		"Lonely Runner n=10",
		"Polynomial Hirsch",
		"Erdos 728",
		"Erdos #397",
		"Matrix Multiplication omega=9/4",
		"Skolem decidability",
		"Lonely Runner n=10 and Lonely Runner n=11",
		"Kakeya R3 and Kakeya d=4",
		"Mahler conjecture",
		"Mahler's volume conjecture",
		"Hadwiger-Nelson 5 colors",
		"Hadwiger-Nelson 5-colorability",
		"Hadwiger-Nelson 5 colors and Hadwiger-Nelson 6 vs 7",
		"Mahler",
		"HN5",
		"Hadwiger–Nelson 5-colorability",
		"Hadwiger—Nelson 5-colorability",
		"Hadwiger−Nelson 5",
		"plane is not 5-colorable",
		"Chvatal",
		"Chvatal's conjecture",
		"Chvátal's conjecture",
		"Chvatal conjecture",
		"Erdos #36 <= 0.38085489",
		"Erdos #36 <= 0.3808556355",
		"Erdos #36 >= 0.38063623",
		"Erdos 36 Samar 0.38063623",
		"Frankl 0.38288525",
		"Frankl <= 0.38288526",
		"Frankl Costa-Sadhu",
		"tau_5 <= 43",
		"tau_6 <= 76",
		"tau_7 <= 132",
		"Tomar 4-point kissing",
	}
	for _, q := range blockedCases {
		m, err := reg.CheckDup(q)
		if err != nil {
			t.Fatalf("CheckDup(%q) error: %v", q, err)
		}
		if !m.Blocked {
			t.Errorf("expected %q to be BLOCKED by DND registry", q)
		}
	}

	allowedCases := []string{
		"P5Zonotope",
		"Kissing tau_5",
		"Frankl union-closed",
		"Ramsey R(5,5)",
		"Hadamard 668",
		"Lonely Runner n=11",
		"Kakeya d=4",
		"Erdos #36 Minimum Overlap",
		"Hadwiger-Nelson 6 vs 7",
		"Hadwiger–Nelson 6 vs 7",
		"Hadwiger—Nelson 6 vs 7",
		"Hadwiger-Nelson 6-colorable",
		"Hadwiger-Nelson 7-colorable",
		"Erdos #36 < 0.38085489",
		"Erdos #36 > 0.38063623",
		"Frankl > 0.38288526",
		"tau_5 <= 42",
		"tau_6 <= 75",
		"tau_7 <= 131",
	}
	for _, q := range allowedCases {
		m, err := reg.CheckDup(q)
		if err != nil {
			t.Fatalf("CheckDup(%q) error: %v", q, err)
		}
		if m.Blocked {
			t.Errorf("expected open target %q to be ALLOWED, blocked by %s (%s)", q, m.EntryID, m.MatchedBy)
		}
	}
}

func TestLoadCatalogAllTracksClean(t *testing.T) {
	cat, err := LoadCatalog("")
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	reg, err := LoadDNDRegistry("")
	if err != nil {
		t.Fatalf("LoadDNDRegistry: %v", err)
	}
	if len(cat.Tracks) < 5 {
		t.Fatalf("expected 5 tracks, got %d", len(cat.Tracks))
	}
	for _, id := range []string{"track1", "track2", "track3", "track4", "track5"} {
		tp, err := cat.GetTrack(id)
		if err != nil {
			t.Fatalf("missing %s: %v", id, err)
		}
		minProbs := 4
		if id == "track3" {
			minProbs = 15
		}
		if len(tp.Problems) < minProbs {
			t.Fatalf("%s has %d problems, expected >= %d", id, len(tp.Problems), minProbs)
		}
		for _, p := range tp.Problems {
			if p.Strategy != "evolutionary_witness" && p.Strategy != "lean_proof_search" {
				t.Errorf("track %s problem %s has invalid/missing strategy %q", id, p.ID, p.Strategy)
			}
			m, err := reg.CheckDup(p.ID + " " + p.Title)
			if err != nil {
				t.Fatalf("CheckDup(%s): %v", p.ID, err)
			}
			if m.Blocked {
				t.Errorf("track %s problem %s (%s) tripped DND entry %s", id, p.ID, p.Title, m.EntryID)
			}
		}
	}
}

func TestDNDParityVectors(t *testing.T) {
	root, err := FindRepoRoot("")
	if err != nil {
		t.Fatalf("FindRepoRoot: %v", err)
	}
	reg, err := LoadDNDRegistry(root)
	if err != nil {
		t.Fatalf("LoadDNDRegistry: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "research", "v6", "dnd_parity_vectors.json"))
	if err != nil {
		t.Fatalf("read dnd_parity_vectors.json: %v", err)
	}
	var doc struct {
		SchemaVersion string `json:"schema_version"`
		Vectors       []struct {
			Query   string `json:"query"`
			Blocked bool   `json:"blocked"`
			EntryID string `json:"entry_id"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse dnd_parity_vectors.json: %v", err)
	}
	if doc.SchemaVersion != "ar-v6.dnd-parity.v1" || len(doc.Vectors) == 0 {
		t.Fatalf("invalid parity vector fixture: %+v", doc)
	}
	for _, vec := range doc.Vectors {
		m, err := reg.CheckDup(vec.Query)
		if err != nil {
			t.Fatalf("CheckDup(%q): %v", vec.Query, err)
		}
		if m.Blocked != vec.Blocked {
			t.Errorf("CheckDup(%q): blocked=%v, want %v (entry=%q matched_by=%q)",
				vec.Query, m.Blocked, vec.Blocked, m.EntryID, m.MatchedBy)
		}
		if vec.Blocked && vec.EntryID != "" && m.EntryID != vec.EntryID {
			t.Errorf("CheckDup(%q): entry_id=%q, want %q", vec.Query, m.EntryID, vec.EntryID)
		}
	}
}

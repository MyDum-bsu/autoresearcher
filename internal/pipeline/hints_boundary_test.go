package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func hintRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	must(t, err)
	t.Cleanup(func() { root.Close() })
	must(t, root.Mkdir(proofDir, 0700))
	return root
}

func inbox(t *testing.T, root *os.Root) []HintEvent {
	t.Helper()
	b, err := root.ReadFile(hintInbox)
	must(t, err)
	var got []HintEvent
	must(t, json.Unmarshal(b, &got))
	return got
}

func TestBoundaryRetainsUnacknowledgedDeliveries(t *testing.T) {
	root := hintRoot(t)
	must(t, syncHintsAtBoundary(root, 0))
	must(t, AppendHint(root, HintEvent{HintID: "H1", Status: "queued", Body: "a\nb"}))
	must(t, syncHintsAtBoundary(root, 0))
	must(t, AppendHint(root, HintEvent{HintID: "H2", Status: "queued", Body: "c"}))
	must(t, syncHintsAtBoundary(root, 1))
	got := inbox(t, root)
	if len(got) != 2 || got[0].Body != "a\nb" || got[1].Body != "c" {
		t.Fatal(got)
	}
	must(t, root.WriteFile(hintACK, []byte(`{"hint_id":"H1","wave":1,"ts_utc":"2026-12-01T01:00:00Z"}
{"hint_id":"unknown"}
`), 0600))
	for range 2 {
		must(t, syncHintsAtBoundary(root, 2))
	}
	got = inbox(t, root)
	if len(got) != 1 || got[0].HintID != "H2" {
		t.Fatal(got)
	}
	checkHintHistory(t, root)
}

func checkHintHistory(t *testing.T, root *os.Root) {
	t.Helper()
	events, err := ReadHints(root)
	must(t, err)
	if len(events) != 5 || events[1].Status != "delivered" || events[4].Status != "acknowledged" || events[4].HintID != "H1" {
		t.Fatal(events)
	}
}

func TestBoundaryPreservesQueuedContextUntilAcknowledged(t *testing.T) {
	root := hintRoot(t)
	must(t, root.WriteFile(hintLog, []byte(`{"hint_id":"legacy","status":"queued","body":"first"}`), 0600))
	ctx := &HintContext{Stage: 4, DeclarationID: "Solution.result", Anchor: "Solution/Main.lean#L3", RevisionSHA256: digest([]byte("proof"))}
	queued := HintEvent{HintID: "H1", Status: "queued", Body: "use induction", Context: ctx}
	must(t, AppendHint(root, queued))
	want := []HintEvent{{HintID: "legacy", Status: "delivered", Body: "first"}, queued}
	want[1].Status = "delivered"
	for wave := range 2 {
		must(t, syncHintsAtBoundary(root, wave))
		if items := inbox(t, root); !reflect.DeepEqual(items, want) {
			t.Fatal(items)
		}
	}
	must(t, root.WriteFile(hintACK, []byte(`{"hint_id":"H1","wave":2}`), 0600))
	must(t, syncHintsAtBoundary(root, 2))
	if items := inbox(t, root); !reflect.DeepEqual(items, want[:1]) {
		t.Fatal(items)
	}
	events, err := ReadHints(root)
	must(t, err)
	if len(events) != 5 || !reflect.DeepEqual(events[1], queued) {
		t.Fatal(events)
	}
	for i, change := range []HintEvent{{HintID: "H1", Status: "delivered"}, {HintID: "H1", Status: "acknowledged", Wave: 2}} {
		change.Timestamp = events[3+i].Timestamp
		if events[3+i] != change {
			t.Fatal(events[3+i])
		}
	}
}

func TestHintLogUnterminatedFinalLineAndPrivateMode(t *testing.T) {
	root := hintRoot(t)
	must(t, root.WriteFile(hintLog, []byte(`{"hint_id":"a","status":"queued","body":"first"}`), 0600))
	must(t, syncHintsAtBoundary(root, 0))
	events, err := ReadHints(root)
	must(t, err)
	if len(events) != 2 || events[1].Status != "delivered" {
		t.Fatal(events)
	}
	must(t, root.Chmod(hintLog, 0644))
	if AppendHint(root, HintEvent{HintID: "b", Status: "queued"}) == nil {
		t.Fatal("appended to permissive file")
	}
	must(t, root.Chmod(hintLog, 0600))
	must(t, root.WriteFile(hintLog, []byte(`{"hint_id":"a","status":"invalid"}`), 0600))
	if syncHintsAtBoundary(root, 1) == nil {
		t.Fatal("unknown state accepted")
	}
}

func TestHintBoundaryRefusesCorruptOrAliasedRecords(t *testing.T) {
	root := hintRoot(t)
	must(t, root.WriteFile(hintLog, []byte(`{"hint_id":"H1","status":"delivered","body":"kept"}`+"\n"), 0600))
	must(t, syncHintsAtBoundary(root, 1))
	if got := inbox(t, root); len(got) != 1 || got[0].Body != "kept" {
		t.Fatal(got)
	}
	must(t, root.WriteFile(hintACK, []byte("broken"), 0600))
	if syncHintsAtBoundary(root, 2) == nil {
		t.Fatal("accepted bad ack")
	}
	must(t, os.Link(filepath.Join(root.Name(), hintLog), filepath.Join(root.Name(), "other")))
	if AppendHint(root, HintEvent{}) == nil || syncHintsAtBoundary(root, 2) == nil {
		t.Fatal("accepted hard link")
	}
}

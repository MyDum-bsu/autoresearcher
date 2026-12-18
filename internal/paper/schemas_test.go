package paper

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"autoresearcher/internal/novelty"
)

func TestCanonicalDTOs(t *testing.T) {
	for _, dto := range []any{
		ProofProfile{}, DeclarationCounts{}, DAGMetrics{}, TacticMetrics{}, DecisionBreakdown{}, LeanDecl{},
		ModeDecision{}, ProofAllocation{}, ModeDecisionEnvelope{},
		BibVerification{}, BibEntryResult{}, ExtractSourceBinding{}, CitationOccurrence{},
		PDFVisualLint{}, PageRender{}, Contour0Finding{}, BuildMetaV2{}, FigureInput{}, TableCheckV2{},
		Contour0Receipt{}, TableReplayRecord{}, Contour0Envelope{}, ReviewBindingsV2{}, PriorFindingResolution{},
		StatementAudit{}, StatementAuditEntry{}, CitationOccurrenceAudit{}, PageVisualCheck{},
		AStarFinding{}, AStarAudit{}, EditorFinding{}, EditorAudit{}, PCReviewEnvelope{},
		RebuttalDelta{}, RebuttalDeltaEntry{}, Contour0AttemptReceipt{}, RoundCheckpoint{}, RoundReceipt{},
		PCDecision{}, PaperState{}, OwnerOverride{}, OverriddenFinding{}, OwnerOverrideEnvelope{},
	} {
		typ := reflect.TypeOf(dto)
		t.Run(typ.Name(), func(t *testing.T) {
			raw, err := novelty.Canonical(dto)
			if err != nil {
				t.Fatal(err)
			}
			out := reflect.New(typ).Interface()
			if err := novelty.Decode(raw, out); err != nil {
				t.Fatal(err)
			}
			again, err := novelty.Canonical(out)
			if err != nil || !bytes.Equal(raw, again) {
				t.Fatalf("lossy round trip: %s -> %s (%v)", raw, again, err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			for i := range typ.NumField() {
				key := typ.Field(i).Tag.Get("json")
				if _, ok := fields[key]; !ok {
					t.Errorf("absent or optional field %q", key)
				}
			}
		})
	}
}

func TestMissingZeroesAndUnknownMembersRejected(t *testing.T) {
	raw, err := novelty.Canonical(PCDecision{SchemaVersion: PCDecisionSchema, UnexecutedContours: []int{1, 2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range [][2]string{
		{`"waivable":false`, `"waivable":null`},
		{`"rejected_at_contour":0,`, ``},
		{`"waivable":false`, `"waivable":false,"waivable":true`},
		{`"waivable":false`, `"waivable":false,"extra":true`},
	} {
		bad := bytes.Replace(raw, []byte(mutation[0]), []byte(mutation[1]), 1)
		if bytes.Equal(bad, raw) || novelty.Decode(bad, &PCDecision{}) == nil {
			t.Errorf("invalid control %s", bad)
		}
	}
	// The checker compares bindings by value, including the two history pins.
	if (ReviewBindingsV2{}) == (ReviewBindingsV2{PriorRebuttalDeltaSHA256: "different"}) {
		t.Fatal("unbound history")
	}
}

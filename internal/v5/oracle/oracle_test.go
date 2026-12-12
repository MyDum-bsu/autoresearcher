package oracle

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	type Envelope struct {
		Field int             `json:"field"`
		Value json.RawMessage `json:"value"`
	}
	const valid = `{"field":4,"value":{"ok":true}}`
	var result Envelope
	if err := Decode([]byte(valid), &result); err != nil || result.Field != 4 || string(result.Value) != `{"ok":true}` {
		t.Fatalf("valid record: %+v, %v", result, err)
	}
	for _, bad := range []string{
		"", valid + valid, `{"FIELD":1}`, `{"other":1}`, `{"field":"1"}`,
		`{"field":1,"\u0066ield":1}`, `{"field":null}`, `{"value":[null]}`,
		`{"value":{"x":true,"x":false}}`, `{"value":1.0}`, `{"value":1E500}`,
		`{"value":"\ud800"}`, "{\"value\":\"\xff\"}", strings.Repeat(" ", 8<<20) + valid,
		`{"value":` + strings.Repeat("[", 48) + strings.Repeat("]", 48) + "}",
	} {
		if err := Decode([]byte(bad), &result); err == nil {
			t.Errorf("unexpectedly accepted %.80q", bad)
		}
	}
}

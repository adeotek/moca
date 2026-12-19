package tools

import (
	"bytes"
	"encoding/json"
	"testing"
)

// topLevelKeys returns the keys of a JSON object in document order.
func topLevelKeys(t *testing.T, b []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		t.Fatalf("not a JSON object: %q (%v)", b, err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatalf("key: %v", err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatalf("value of %q: %v", k, err)
		}
	}
	return keys
}

// The value is the envelope's last field: a display that head-caps the JSON
// (the ACP content cap is 8 KiB) keeps the metadata, the guest text, the
// applied rows and the content-free effects ledger before the value — and the
// output it usually carries — is where the cut lands.
func TestCodemodeOutputPlacesValueLast(t *testing.T) {
	b, err := json.Marshal(codemodeOutput{
		Version: CodemodeEnvelopeVersion,
		Text:    []string{"done"},
		Log:     []string{"l1"},
		Calls:   2,
		MS:      28,
		Applied: []stageOutcome{{Path: "a.go", Bytes: 12}},
		Batch:   &stageBatch{Outcome: batchApplied, Staged: 1, Applied: 1},
		Effects: []effectRow{{Seq: 1, Op: "shell", Outcome: effectCompleted}},
		Value:   json.RawMessage(`{"exit_code":0,"output":"the output"}`),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	keys := topLevelKeys(t, b)
	if len(keys) == 0 || keys[len(keys)-1] != "value" {
		t.Fatalf("value must be the last envelope field, got key order %v", keys)
	}
	if !bytes.Contains(b, []byte(`"effects":[`)) {
		t.Fatalf("the effects ledger must be present: %s", b)
	}
}

// The outcome words are the display vocabulary the TUI and the ACP receipt
// share: a refused or unstarted operation says so, and an unknown settle is
// never summarized as a plain completion.
func TestCodemodeOutcomeWord(t *testing.T) {
	for _, c := range []struct{ outcome, want string }{
		{"completed", "completed"},
		{"outcome_unknown", "started · outcome unknown"},
		{"refused", "not run — refused"},
		{"not_started", "not run — refused"},
		{"", "unknown"},
		{"weird", "weird"},
	} {
		if got := CodemodeOutcomeWord(c.outcome); got != c.want {
			t.Errorf("CodemodeOutcomeWord(%q) = %q, want %q", c.outcome, got, c.want)
		}
	}
}

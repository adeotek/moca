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
// output it usually carries — is where the cut lands. The error envelope keeps
// the same order: its text and log precede a large partial value.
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

	eb, err := json.Marshal(codemodeError{
		Version: CodemodeEnvelopeVersion, Status: "stopped", Class: "cancelled", Message: "stopped",
		Calls: 1, MS: 9, Stop: "steer",
		Text:  []string{"partial"},
		Log:   []string{"l1"},
		Value: json.RawMessage(`{"partial":"a large value"}`),
	})
	if err != nil {
		t.Fatalf("marshal error envelope: %v", err)
	}
	ekeys := topLevelKeys(t, eb)
	if len(ekeys) == 0 || ekeys[0] != "version" || ekeys[len(ekeys)-1] != "value" {
		t.Fatalf("the error envelope must keep version first and value last, got %v", ekeys)
	}
	for _, before := range []string{"text", "log"} {
		if idx := indexOf(ekeys, before); idx < 0 || idx > len(ekeys)-1 {
			t.Fatalf("the error envelope lost %q: %v", before, ekeys)
		}
	}
}

func indexOf(keys []string, want string) int {
	for i, k := range keys {
		if k == want {
			return i
		}
	}
	return -1
}

// A notice appended to a codemode result (the meter, a hint, a subdir hint)
// must not re-order the envelope: the old map[string]json.RawMessage
// round-trip sorted the members and moved "version" behind "value" on every
// metered call.
func TestAppendNoticeKeepsCodemodeValueLast(t *testing.T) {
	out, err := json.Marshal(codemodeOutput{
		Version: CodemodeEnvelopeVersion, Text: []string{"done"}, Calls: 2, MS: 28,
		Value: json.RawMessage(`{"exit_code":0,"output":"big"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	er, err := json.Marshal(codemodeError{
		Version: CodemodeEnvelopeVersion, Status: "stopped", Class: "cancelled", Message: "stopped",
		Stop: "steer", Text: []string{"partial"}, Log: []string{"l1"},
		Value: json.RawMessage(`{"partial":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	meter := "[meter: batch 1/40 · ctx 1.0K/1.0K 100%]"
	cases := []struct {
		name string
		res  Result
		key  string
	}{
		{"output/meter", AppendNotice(Result{Content: string(out)}, "codemode", "meter", meter), "meter"},
		{"output/hint", appendHint(Result{Content: string(out)}, "codemode", "\n[hint: read the failing test]"), "hint"},
		{"error/hint", appendHint(Result{Content: string(er), IsError: true}, "codemode", "\n[hint: inspect the stop]"), "hint"},
	}
	for _, c := range cases {
		keys := topLevelKeys(t, []byte(c.res.Content))
		if len(keys) == 0 || keys[0] != "version" {
			t.Errorf("%s: version must stay first, got %v", c.name, keys)
			continue
		}
		if keys[len(keys)-1] != "value" {
			t.Errorf("%s: value must stay last, got %v", c.name, keys)
		}
		if idx := indexOf(keys, c.key); idx < 0 || idx >= len(keys)-1 {
			t.Errorf("%s: notice %q must sit before value, got %v", c.name, c.key, keys)
		}
	}
	// Replacing an existing notice keeps the order and the member count.
	again := AppendNotice(cases[0].res, "codemode", "meter", meter)
	before, after := topLevelKeys(t, []byte(cases[0].res.Content)), topLevelKeys(t, []byte(again.Content))
	if len(before) != len(after) || after[len(after)-1] != "value" {
		t.Errorf("replacing the meter changed the envelope shape: %v -> %v", before, after)
	}
}

// The shared envelope methods are the single-parse path the ACP receipt uses:
// the content-taking wrappers must agree with them.
func TestCodemodeEnvelopeMethodsAgreeWithWrappers(t *testing.T) {
	failed := `{"version":1,"status":"failed","class":"host","message":"boom","calls":1,"ms":2}`
	env, ok := ParseCodemodeEnvelope(failed)
	if !ok || env.FailureFacts() == "" || env.FailureFacts() != CodemodeFailureFacts(failed) {
		t.Fatalf("FailureFacts mismatch: %q vs %q", env.FailureFacts(), CodemodeFailureFacts(failed))
	}
	if (CodemodeEnvelope{Status: "failed"}).FailureFacts() == "" {
		t.Fatal("a failed envelope with no class/message must still state status")
	}
	if (CodemodeEnvelope{Status: "ok"}).FailureFacts() != "" {
		t.Fatal("a non-failed envelope must add no failure facts")
	}
	okEnv := `{"version":1,"text":["done"],"log":["l1"],"calls":1,"ms":2,"value":{"a":1}}`
	env, ok = ParseCodemodeEnvelope(okEnv)
	if !ok || env.ProgramReturn() == "" || env.ProgramReturn() != CodemodeProgramReturn(okEnv) {
		t.Fatalf("ProgramReturn mismatch: %q vs %q", env.ProgramReturn(), CodemodeProgramReturn(okEnv))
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

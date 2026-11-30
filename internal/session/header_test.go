package session

import (
	"encoding/json"
	"strings"
	"testing"
)

// The raw header is the only place the donor keys are visible: the typed
// decode drops them, which is exactly why resume reads the raw object.
func TestReadRawHeaderReturnsTheStoredObject(t *testing.T) {
	dir := t.TempDir()
	w, err := Create(dir, Header{Workdir: "/w"}, "rawhdr")
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	raw, err := ReadRawHeader(w.Path())
	if err != nil {
		t.Fatal(err)
	}
	var h Header
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatalf("raw header does not decode as this build's Header: %v", err)
	}
	if h.Workdir != "/w" {
		t.Fatalf("Workdir = %q, want /w", h.Workdir)
	}
	if keys := RawHeaderCodemodeKeys(raw); len(keys) != 0 {
		t.Fatalf("a main-written header carries codemode keys: %v", keys)
	}
}

func TestRawHeaderCodemodeKeysDetectsDonorKeys(t *testing.T) {
	raw := json.RawMessage(`{"workdir":"/w","codemode":{},"codemodeEdits":true}`)
	keys := RawHeaderCodemodeKeys(raw)
	want := []string{"codemode", "codemodeEdits"}
	if len(keys) != len(want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("keys = %v, want %v", keys, want)
		}
	}
	if got := RawHeaderCodemodeKeys(json.RawMessage(`{"workdir":"/w"}`)); len(got) != 0 {
		t.Fatalf("plain header flagged: %v", got)
	}
	if got := RawHeaderCodemodeKeys(json.RawMessage(`not json`)); got != nil {
		t.Fatalf("garbage header flagged: %v", got)
	}
}

// Off identity of the header encoding: a header this build writes must not
// carry a codemode key at all — absent field, absent bytes.
func TestHeaderMarshalOmitsCodemodeKeys(t *testing.T) {
	b, err := json.Marshal(Header{Workdir: "/w", SystemPrompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"codemode", "codemodeNetwork", "codemodeExposure", "codemodeEdits", "codemodeSurface"} {
		if strings.Contains(string(b), key) {
			t.Fatalf("an off header carries %q: %s", key, b)
		}
	}
}

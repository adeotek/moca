package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// A header line larger than bufio's 64 KiB default is still a valid session:
// the first line embeds the whole system prompt, project instructions
// included, and the raw check must not report it as an empty file.
func TestReadRawHeaderAcceptsALargePrompt(t *testing.T) {
	dir := t.TempDir()
	prompt := strings.Repeat("p", 70_000)
	w, err := Create(dir, Header{Workdir: "/w", SystemPrompt: prompt}, "bighdr")
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	if fi, err := os.Stat(w.Path()); err != nil || fi.Size() <= 64<<10 {
		t.Fatalf("fixture is not larger than 64 KiB: %v %v", fi, err)
	}
	raw, err := ReadRawHeader(w.Path())
	if err != nil {
		t.Fatalf("a 70 KiB header must read: %v", err)
	}
	var h Header
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	if h.SystemPrompt != prompt {
		t.Fatal("the raw header lost the prompt")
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

// The transcript reader and the journal's identity reader must accept the same
// header: a session whose prompt crosses the journal's old ~1 MiB limit opened
// (ReadRawHeader) and then failed every resume with "header line is too long".
func TestTheJournalAndHeaderAcceptTheSameLargePrompt(t *testing.T) {
	for _, n := range []int{70_000, 1_100_000} {
		p := filepath.Join(t.TempDir(), "session.jsonl")
		line := fmt.Sprintf(`{"id":"1","session":{"prompt":%q}}`, strings.Repeat("x", n))
		if err := os.WriteFile(p, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadRawHeader(p); err != nil {
			t.Fatalf("%d-byte prompt: ReadRawHeader: %v", n, err)
		}
		j, err := OpenChangesetJournal(p)
		if err != nil {
			t.Fatalf("%d-byte prompt: OpenChangesetJournal: %v", n, err)
		}
		if err := j.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

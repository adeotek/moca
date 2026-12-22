package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The transcript reader and the journal's identity reader must accept the same
// header: a session whose prompt crosses the journal's old ~1 MiB limit opened
// (ReadFile) and then failed every resume with "header line is too long".
func TestTheJournalAndHeaderAcceptTheSameLargePrompt(t *testing.T) {
	for _, n := range []int{70_000, 1_100_000} {
		p := filepath.Join(t.TempDir(), "session.jsonl")
		prompt := strings.Repeat("x", n)
		line := fmt.Sprintf(`{"id":"1","type":"session","session":{"systemPrompt":%q}}`, prompt)
		if err := os.WriteFile(p, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		entries, err := ReadFile(p)
		if err != nil {
			t.Fatalf("%d-byte prompt: ReadFile: %v", n, err)
		}
		if len(entries) != 1 || entries[0].Session == nil || len(entries[0].Session.SystemPrompt) != n {
			t.Fatalf("%d-byte prompt: ReadFile did not decode the session header", n)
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

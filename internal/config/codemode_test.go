package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An absent block or key is off: that is the "missing means off" contract, and
// every off-identity test downstream leans on it.
func TestCodemodeDefaultsToOff(t *testing.T) {
	for _, src := range []string{`{}`, `{"model":"opencode-go/m"}`, `{"codemode":{}}`} {
		c, err := Parse([]byte(src))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := c.CodemodeMode(); got != CodemodeOff {
			t.Fatalf("%s: CodemodeMode() = %q, want %q", src, got, CodemodeOff)
		}
	}
	if got := Default().CodemodeMode(); got != CodemodeOff {
		t.Fatalf("Default().CodemodeMode() = %q, want %q", got, CodemodeOff)
	}
}

func TestCodemodeModeParsesAllValues(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`{"codemode":{"mode":"off"}}`, CodemodeOff},
		{`{"codemode":{"mode":"on"}}`, CodemodeOn},
		{`{"codemode":{"mode":"mixed"}}`, CodemodeMixed},
	} {
		c, err := Parse([]byte(tc.src))
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		if got := c.CodemodeMode(); got != tc.want {
			t.Fatalf("%s: CodemodeMode() = %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestCodemodeModeRejectsOtherValues(t *testing.T) {
	for _, bad := range []string{"always", "true", "auto", "both"} {
		_, err := Parse([]byte(`{"codemode":{"mode":"` + bad + `"}}`))
		if err == nil {
			t.Fatalf("mode %q must be rejected", bad)
		}
		if !strings.Contains(err.Error(), `codemode.mode must be "off", "on", or "mixed"`) {
			t.Fatalf("mode %q: wrong error: %v", bad, err)
		}
	}
}

// The block is strict like every other config block: an unknown key inside it
// is a decode error with a position, not silence.
func TestCodemodeBlockRejectsUnknownKeys(t *testing.T) {
	_, err := Parse([]byte("{\"codemode\":{\"mode\":\"on\",\"exposure\":\"transport\"}}"))
	if err == nil {
		t.Fatal("codemode.exposure must be rejected")
	}
	if !strings.Contains(err.Error(), `unknown field "exposure"`) {
		t.Fatalf("wrong error: %v", err)
	}
	if !regexp.MustCompile(`^1:\d+: `).MatchString(err.Error()) {
		t.Fatalf("the unknown key's error carries no line:col: %v", err)
	}
}

// The switch is user-level by design: a repository must not turn code mode on
// for everyone who opens it, and the project decoder's "unknown field" error
// must say so instead of leaving the reader to guess.
func TestProjectCodemodeKeyIsRejected(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, ".moca")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	src := "{\n  \"codemode\": { \"mode\": \"on\" }\n}\n"
	if err := os.WriteFile(filepath.Join(sub, "config.jsonc"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadProject(dir)
	if err == nil {
		t.Fatal("a project codemode key must be rejected")
	}
	for _, want := range []string{`unknown field "codemode"`, "user-level switch"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}
}

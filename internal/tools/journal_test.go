package tools

// The journal remedy wording: a held lock is unbreakable from inside the
// session, so the message must never invite a retry.

import (
	"strings"
	"testing"
)

func TestJournalRemedyNeverInvitesARetry(t *testing.T) {
	lower := strings.ToLower(JournalRemedy)
	if !strings.Contains(lower, "retrying here cannot succeed") {
		t.Fatalf("the remedy must say a retry cannot succeed from this session: %q", JournalRemedy)
	}
	if strings.Contains(lower, "and retry") {
		t.Fatalf("the remedy invites a retry it cannot grant: %q", JournalRemedy)
	}
}

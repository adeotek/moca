package skills

import (
	"strings"
	"testing"
)

// TestOneRefusalNamesEveryProblem pins the batching. The validator used to
// return at the first defect, so one write with four of them took four round
// trips — the Windows harness watched six in a row on a single skill write,
// each fix revealing the next, with the whole conversation re-sent every time.
// The defects it can judge together now arrive in one numbered refusal.
func TestOneRefusalNamesEveryProblem(t *testing.T) {
	longWhen := strings.Repeat("w", SkillWhenCap+1)                                                // <when> over its cap
	longRule := "- **Slow tests**: " + strings.Repeat("r", SkillRuleLineCap) + " (×1, 2026-10-18)" // rule line over its cap
	body := "# Head\n\n" +                                                                         // fine
		"- **No text**: (×1, 2026-10-18)\n\n" + // problem 1: no rule text
		longRule + "\n\n" + // problem 2: line cap
		"- **" + longWhen + "**: a rule (×1, 2026-10-18)\n" // problem 3: <when> cap

	err := ValidateSkill(autoSkill("moca-testing", "How tests run", body), wc("moca-testing"))
	if err == nil {
		t.Fatal("a write with three rule defects must be refused")
	}
	msg := err.Error()
	for _, want := range []string{
		"refused: 3 problems",
		"1. ",
		"3. ",
		"needs text besides its provenance",
		"a rule line is",
		"a rule's <when> is",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("one refusal must name every problem, missing %q in:\n%s", want, msg)
		}
	}
	if n := strings.Count(msg, "\n"); n != 3 {
		t.Fatalf("three problems must render as three numbered lines, got %d newlines:\n%s", n, msg)
	}

	// The body-format phase batches too: every prose line is named at once.
	two := ValidateSkill(autoSkill("moca-testing", "How tests run", "# Head\nfirst prose\nsecond prose\n"), wc("moca-testing"))
	if two == nil || strings.Count(two.Error(), "is not a rule") != 2 {
		t.Fatalf("every offending line must be named, got %v", two)
	}

	// A single problem keeps the wording it always had — no count, no list.
	single := ValidateSkill(autoSkill("moca-testing", "How tests run", "# Head\na prose line\n"), wc("moca-testing"))
	if single == nil {
		t.Fatal("a prose line must be refused")
	}
	if strings.Contains(single.Error(), "problems —") {
		t.Fatalf("a single problem must not be rendered as a list: %q", single.Error())
	}
	if !strings.HasPrefix(single.Error(), "refused: line ") || !strings.Contains(single.Error(), "is not a rule") {
		t.Fatalf("single-problem wording changed: %q", single.Error())
	}

	// Precedence is part of the contract the agent-level guard tests pin: a
	// body over its own cap reports that first, not the line cap inside it.
	huge := autoSkill("moca-testing", "How tests run", "# Head\n- **Slow tests**: "+strings.Repeat("r", SkillBodyCap+1)+" (×1, 2026-10-18)\n")
	if capErr := ValidateSkill(huge, wc("moca-testing")); capErr == nil || !strings.Contains(capErr.Error(), "chars (cap 1500)") {
		t.Fatalf("the body cap must be reported first, got %v", capErr)
	}
}

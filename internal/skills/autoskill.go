package skills

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/secret"
)

// Caps and markers for self-managed project skills (SPECS §12). Every cap
// lives here and nowhere else; each has a pinning test. Lengths are runes
// (utf8.RuneCountInString), never bytes.
const (
	SkillBodyCap          = 1500
	SkillMaxRules         = 12
	SkillRuleLineCap      = 240
	SkillWhenCap          = 80
	SkillDescriptionCap   = 160
	SkillMaxAuto          = 8
	SkillCreationsPerRun  = 2
	SkillNamePrefix       = "moca-"
	SkillAutoKey          = "auto"
	SkillExpiryDays       = 90
	SkillPinAgeNoticeDays = 365 // hygiene surfaces (user, …) rules older than this — never acts
)

// SkillFacts is what a skill file says about itself.
type SkillFacts struct {
	Name        string // frontmatter name, or the directory name when absent
	Description string
	Auto        bool
	BodyRunes   int
	Rules       int
	Empty       bool // the body is only headings and blank lines (what hygiene removes)
}

// AutoCount is how many non-empty auto skills a project already tracks.
type AutoCount struct {
	Auto  int
	Names []string
}

// WriteContext is what the guard knows about a write beyond its bytes.
type WriteContext struct {
	DirName     string    // the skill's directory name under .moca/skills
	Prev        []byte    // the file's current bytes; nil when the write creates it
	Others      AutoCount // non-empty auto skills under the dir, excluding this one
	UserSignal  bool      // set only by Agent.Remember (Decision 11)
	Named       bool      // the run's typed text names this skill (Decision 15; skills.Named)
	Today       time.Time // the host clock at write time (the provenance check, C3)
	SessionDate time.Time // the session's start date (long-running sessions)
	// Executed is the session's own shell calls, split into normalized
	// segments (tools.ExecutedSegments), for the command-claim rule: a rule
	// that cites a command in backticks is a promise the next session acts on
	// without checking, so a line this write ADDS may only cite a command the
	// session actually ran. Nil in ValidateStored (a stored file has no run).
	Executed []string
}

var (
	ruleLineRe = regexp.MustCompile(`^- \*\*(.+?)\*\*:\s*(.+)$`)
	// commandTokenRe/cmdHeadRe find a rule's cited commands (§15 clause (c)
	// mirrored in the guard): the same shape list the eval checkers score, so
	// the guard and the corpus agree on what counts as a command claim.
	commandTokenRe = regexp.MustCompile("`([^`]+)`")
	// The single-word heads carry a word boundary: without it `pytest` also
	// matched `pytests`, so a plural in a rule made the guard treat prose as a
	// command citation (and a description saying "run pytests" satisfied it).
	cmdHeadRe = regexp.MustCompile(`^(\./|make |go |pytest\b|npm |cargo |dotnet |bash |sh |docker |python3? |node |yarn |pnpm |mvn |gradle )`)
	// An ASCII x is accepted for × — weaker models type it, and refusing
	// over the glyph teaches nothing.
	provRe = regexp.MustCompile(`\(([×x][0-9]+|user), ([0-9]{4}-[0-9]{2}-[0-9]{2})\)\s*$`)
	// Built from SkillNamePrefix (L9): one source for the prefix.
	nameRe = regexp.MustCompile(`^` + regexp.QuoteMeta(SkillNamePrefix) + `[a-z0-9]+(-[a-z0-9]+)*$`)
)

// ParseSkill reads what a skill file says about itself. dirName is the
// skill's directory name (Discover's rule: frontmatter name wins, directory
// is the fallback).
func ParseSkill(data []byte, dirName string) (SkillFacts, error) {
	fm, body, err := ParseFrontmatter(data)
	if err != nil {
		return SkillFacts{}, err
	}
	name := strings.TrimSpace(fm["name"])
	if name == "" {
		name = dirName
	}
	return SkillFacts{
		Name:        name,
		Description: strings.TrimSpace(fm["description"]),
		Auto:        strings.TrimSpace(fm[SkillAutoKey]) == "true",
		BodyRunes:   utf8.RuneCount(body),
		Rules:       countRules(body),
		Empty:       IsEmptyBody(body),
	}, nil
}

// IsEmptyBody reports a body carrying nothing but headings and blank lines —
// what hygiene removes. Prose is never "empty": a paragraph has content
// hygiene cannot date, so it stays (C2 left such a body reachable only by a
// hand edit — the guard refuses prose — and hygiene does not delete what it
// cannot date).
func IsEmptyBody(body []byte) bool {
	for _, l := range strings.Split(string(body), "\n") {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		return false
	}
	return true
}

// countRules counts well-formed rule lines in a body.
func countRules(body []byte) int {
	n := 0
	for _, l := range strings.Split(string(body), "\n") {
		if _, ok := ParseRule(l); ok {
			n++
		}
	}
	return n
}

// Rule is one parsed rule line.
type Rule struct {
	Line    string // the full line, as it must be written back
	When    string
	Text    string
	Seen    int       // provenance ×N; 0 for a user rule
	Last    time.Time // provenance date
	Pinned  bool      // provenance "user"
	HasProv bool      // a well-formed, datable provenance
}

// ParseRule parses one rule line. ok is false for lines that are not rules.
func ParseRule(line string) (Rule, bool) {
	line = strings.TrimRight(line, "\r")
	m := ruleLineRe.FindStringSubmatch(line)
	if m == nil {
		return Rule{}, false
	}
	r := Rule{Line: line, When: strings.TrimSpace(m[1]), Text: strings.TrimSpace(m[2])}
	p := provRe.FindStringSubmatch(r.Text)
	if p == nil {
		return r, true
	}
	t, err := time.Parse("2006-01-02", p[2])
	if err != nil {
		return r, true // an undatable provenance is no provenance
	}
	r.Last, r.HasProv = t, true
	r.Text = strings.TrimSpace(strings.TrimSuffix(r.Text, p[0]))
	if p[1] == "user" {
		r.Pinned = true
	} else if n, err := strconv.Atoi(strings.TrimLeft(p[1], "×x")); err == nil {
		r.Seen = n
	} else {
		r.HasProv = false
	}
	return r, true
}

// CountAutoSkills counts non-empty auto skills under dir, skipping the skill
// DIRECTORY named excludeDir — by name, not by path: on a case-insensitive
// filesystem the target can be spelled .moca/Skills/x/skill.md, and a path
// comparison would count the target against itself at the cap (H11).
// Hidden and symlinked entries are skipped, as Discover does; a missing dir
// is zero, not an error.
func CountAutoSkills(dir, excludeDir string) (AutoCount, error) {
	var c AutoCount
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") || e.Type()&fs.ModeSymlink != 0 || !e.IsDir() {
			continue
		}
		if excludeDir != "" && strings.EqualFold(e.Name(), excludeDir) {
			continue
		}
		p := filepath.Join(dir, e.Name(), "SKILL.md")
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		f, err := ParseSkill(data, e.Name())
		if err != nil || !f.Auto || f.Empty {
			continue
		}
		c.Auto++
		c.Names = append(c.Names, f.Name)
	}
	return c, nil
}

// Named reports whether any of the run's typed texts names a skill: its
// frontmatter name or its directory name, case-insensitive, as a whole word —
// [A-Za-z0-9_-] are word characters, so "deploy" does not match "deploy-tool"
// or "redeploy" (Decision 15). Empty typed → false. Pure; the guard passes
// Env.SkillTyped.
func Named(typed []string, name, dir string) bool {
	for _, t := range typed {
		for _, n := range []string{name, dir} {
			if n != "" && containsWord(t, n) {
				return true
			}
		}
	}
	return false
}

// containsWord reports whether w occurs in s as a whole word (a word byte is
// [A-Za-z0-9_-], so hyphens glue "deploy-tool" together).
func containsWord(s, w string) bool {
	s, w = strings.ToLower(s), strings.ToLower(w)
	for i := 0; ; {
		j := strings.Index(s[i:], w)
		if j < 0 {
			return false
		}
		j += i
		before := j == 0 || !wordByte(s[j-1])
		after := j+len(w) >= len(s) || !wordByte(s[j+len(w)])
		if before && after {
			return true
		}
		i = j + 1
	}
}

func wordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}

// ValidateSkill is the whole write contract for <skills>/<dir>/SKILL.md
// (SPECS §11/§12). Every error starts with "refused: " and ends with the way
// out — the model reads it. Other files under the skills dir are the
// guard's call (task 4), not this function's.
func ValidateSkill(data []byte, wc WriteContext) error { return validate(data, wc, false) }

// ValidateStored re-validates a stored auto skill at discovery — the
// load-time backstop (Decision 12, C1): the format, caps, name == directory,
// single-file and secret-scan checks, but never the per-run creation cap, the
// user-signal gate or the per-change provenance rules (a stored file has no
// previous version to compare against). skillDir is the skills root, dirName
// the skill's directory; SKILL.md is read here, and the directory's contents
// checked (the single-file rule). A refusal drops the skill from the listing.
func ValidateStored(skillDir, dirName string) error {
	dir := filepath.Join(skillDir, dirName)
	if dfi, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("%s: %v", dir, err)
	} else if dfi.Mode()&fs.ModeSymlink != 0 || !dfi.IsDir() {
		return fmt.Errorf("%s: symlinked or non-directory skill rejected", dir)
	}
	p := filepath.Join(dir, "SKILL.md")
	fi, err := os.Lstat(p)
	if err != nil {
		return fmt.Errorf("%s: %v", p, err)
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s: symlinked SKILL.md rejected", p)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s: SKILL.md is not a regular file", p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return fmt.Errorf("%s: %v", p, err)
	}
	if err := validate(data, WriteContext{DirName: dirName}, true); err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("%s: %v", p, err)
	}
	for _, e := range ents {
		// Hidden entries are skipped, as every skills walker skips them: an OS
		// or editor file (.DS_Store, a swap file) or a crashed hygiene temp
		// (.tmp-prune-*) must not drop a valid skill from the listing. The
		// write guard still refuses any companion the agent itself writes.
		if e.Name() == "SKILL.md" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		return fmt.Errorf("%s: auto skills are single-file — %s must not be in this directory", p, e.Name())
	}
	return nil
}

// problems collects every independent reason a write is refused, so one
// refusal can name them all. The validator used to return at the first one,
// which cost the model a full round trip per defect: the Windows harness
// watched a single write refused six times in a row (a prose line, an
// over-long rule, an over-long <when>, …), each fix revealing the next.
type problems []string

func (p *problems) add(format string, args ...any) {
	*p = append(*p, fmt.Sprintf(format, args...))
}

// err renders what was collected. One problem keeps the exact wording (and the
// "refused: " prefix) every single-issue refusal has always had, so existing
// messages do not change; several are numbered under one count, because the
// model can fix them in one rewrite and each round trip re-sends the context.
func (p problems) err() error {
	switch len(p) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("refused: %s", p[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "refused: %d problems — fix all of them in one write:", len(p))
	for i, s := range p {
		fmt.Fprintf(&b, "\n%d. %s", i+1, s)
	}
	return errors.New(b.String())
}

// validate is ValidateSkill; stored skips every per-change rule (the checks
// that need a previous version, the run's signals and the per-run cap).
func validate(data []byte, wc WriteContext, stored bool) error {
	fm, body, err := ParseFrontmatter(data)
	if err != nil {
		return fmt.Errorf("refused: %v — a skill file starts with a --- block (name, description, auto: true) closed by a --- line", err)
	}
	rawName := fm["name"]
	if hasControlChar(rawName) {
		return fmt.Errorf("refused: skill name %q contains control characters or newlines — keep name on one plain line", rawName)
	}
	name := strings.TrimSpace(rawName)
	if name == "" {
		name = wc.DirName
	}
	if hasControlChar(name) {
		return fmt.Errorf("refused: skill name %q contains control characters or newlines — keep name on one plain line", name)
	}
	desc := strings.TrimSpace(fm["description"])
	auto := strings.TrimSpace(fm[SkillAutoKey]) == "true"
	runes := utf8.RuneCount(body)

	var prev SkillFacts
	havePrev := wc.Prev != nil
	if havePrev {
		prev, err = ParseSkill(wc.Prev, wc.DirName)
		if err != nil {
			return fmt.Errorf("refused: the existing %s/SKILL.md cannot be parsed as a skill (%v) — fix it by hand; the agent does not overwrite a file it cannot read", wc.DirName, err)
		}
	}

	var probs problems
	if desc == "" {
		probs.add("%s has no description — it is the line every later session sees; write one short sentence", name)
	} else if auto && (!havePrev || desc != prev.Description) {
		if n := utf8.RuneCountInString(desc); n > SkillDescriptionCap {
			probs.add("%s's description is %d chars (cap %d) — make it one short sentence", name, n, SkillDescriptionCap)
		}
	}
	// The description is the one line a later session sees before choosing to
	// read the body (SPECS §12.1/§15): a skill whose rule cites a command must
	// say which one, or the listing steers nothing and the run re-derives the
	// command from the Makefile. Measured: `skills` scored 0/6 with
	// descriptions like "How the Go suite runs here" — and when the first cut
	// exempted an unchanged description, session 1 fixed the stale body rule
	// and left the steering-less description standing, so session 2 failed (b)
	// exactly as before (v073-cd2). The check is write-time only (never
	// `stored`): at discovery a pre-release skill must still be listed —
	// dropping it would silently blank every existing listing — but a write
	// that keeps a description that hides the body's command is refused, and
	// fixing both in one write is the way out.
	if auto && !stored && desc != "" {
		if cmds := citedCommands(string(body)); len(cmds) > 0 {
			named := false
			for _, c := range cmds {
				if namesCommand(desc, c) {
					named = true
					break
				}
			}
			if !named {
				// The message has to offer both remedies. Measured on the release
				// A/B (`skills.1`/`skills.2` run 2, v081rel-cand): the agent kept
				// "fixing" the description — three refusals in a row — while the
				// body's stale rule was the actual defect, and it never got out.
				// A refusal that only asks for the command names half the fix.
				// Every citation is quoted: a body that names two commands and a
				// description that names one of them is fine, and an example in a
				// fence or a comment never counts at all (§12.1).
				quoted := "`" + strings.Join(cmds, "`, `") + "`"
				why := "does not name it"
				if len(cmds) > 1 {
					why = "names none of them"
				}
				probs.add("%s's body cites %s and the description %s — the description is the only line the next session sees. Fix whichever is wrong: if %s is not how this repo is checked, correct that body rule; otherwise name it in the description (e.g. \"... with %s\")", name, quoted, why, cmds[0], cmds[0])
			}
		}
	}
	if class, ok := newContentSecret(data, wc.Prev); ok {
		return fmt.Errorf("refused: the content looks like a credential (%s) — never record secrets, tokens or URLs with credentials in a skill; name the environment variable instead; the file is plain text in the repository", class)
	}

	// The body's own problems are collected, not returned one at a time: a
	// write that names a 109-char <when> and a 703-char rule is one rewrite,
	// and each separate refusal costs a full round trip with the whole
	// conversation re-sent. strictBody keeps its place in the order (before
	// the size caps, as it always was); the per-line caps are collected where
	// they were — after the body cap — so a body over its own cap still
	// reports that first.
	if err := probs.err(); err != nil {
		return err
	}
	if auto {
		baseLine := 1
		if off, oerr := BodyOffset(data); oerr == nil {
			baseLine = strings.Count(string(data[:off]), "\n") + 1
		}
		strictBody(body, baseLine, &probs)
		if err := probs.err(); err != nil {
			return err
		}
	}

	// Hand-written skills (prev not auto): a named edit is checked for the
	// description and credentials only — a user's own file may be long and
	// stay free prose.
	if havePrev && !prev.Auto {
		if !auto {
			if !wc.Named {
				return fmt.Errorf("refused: %s is a hand-written skill — edit it only when the user's request names it; record learned rules in a moca-<domain> skill instead", name)
			}
			return nil
		}
		if !wc.Named {
			return fmt.Errorf("refused: %s is a hand-written skill — edit it only when the user's request names it; record learned rules in a moca-<domain> skill instead", name)
		}
		return fmt.Errorf("refused: %s is a hand-written skill — leave its frontmatter as it is and record learned rules in a moca-<domain> skill", name)
	}
	if havePrev && prev.Auto && !auto {
		return fmt.Errorf("refused: %s is an auto skill — keep auto: true in its frontmatter; only the user removes the marker, by hand", name)
	}
	if !havePrev && !auto {
		return fmt.Errorf("refused: with self-managed skills on, a skill you create under .moca/skills must be an auto skill — add auto: true to the frontmatter and name it moca-<domain>; a hand-written skill is the user's to create")
	}

	// Auto skills from here on.
	if !nameRe.MatchString(name) || name != wc.DirName {
		return fmt.Errorf("refused: auto skills are named moca-<domain> (lowercase letters, digits, hyphens) and the frontmatter name must equal the directory name (got name %q in directory %q) — rename so both read moca-<domain>", name, wc.DirName)
	}
	if !stored {
		if runes > SkillBodyCap && (!havePrev || runes > prev.BodyRunes) {
			return fmt.Errorf("refused: this auto skill is %d chars (cap %d) — shorten the least useful rule, or split a second moca-* skill", runes, SkillBodyCap)
		}
		rules := countRules(body)
		if rules > SkillMaxRules && (!havePrev || rules > prev.Rules) {
			return fmt.Errorf("refused: %d rule lines (cap %d) — merge the least useful pair, or move a rule into another moca-* skill", rules, SkillMaxRules)
		}
	} else {
		if runes > SkillBodyCap {
			return fmt.Errorf("refused: this auto skill is %d chars (cap %d)", runes, SkillBodyCap)
		}
		if rules := countRules(body); rules > SkillMaxRules {
			return fmt.Errorf("refused: %d rule lines (cap %d)", rules, SkillMaxRules)
		}
	}

	rules := parseRules(body)
	if auto && !stored {
		// The per-line caps, collected: a write with three over-long rules is
		// one refusal naming all three. This sits exactly where the caps used
		// to be checked — after the body cap — so the precedence a test can
		// observe is unchanged.
		ruleFormatProblems(body, newLines(data, wc.Prev), &probs)
		if err := probs.err(); err != nil {
			return err
		}
	}
	if stored {
		// The load-time re-validation is the state check: a hand edit or an
		// interpreter write can leave a contentless rule or ×N outside {1,2}
		// (§12.1's grammar), and the skill must not reach a later session's
		// listing. The write path checks CHANGES instead (H6): its added-line
		// branch below refuses the same shapes only when the write introduces
		// or rewrites them, so a stored file with a bad line stays editable.
		for _, r := range rules {
			if r.Text == "" {
				return fmt.Errorf("refused: a rule line needs text besides its provenance — write \"- **<when>**: <rule> (×N, YYYY-MM-DD)\"")
			}
			if r.HasProv && !r.Pinned && (r.Seen < 1 || r.Seen > 2) {
				return fmt.Errorf("refused: a rule's provenance count is ×1 or ×2 (got ×%d) — a ×2 line is final; rewrite the rule's text if the rule itself changed", r.Seen)
			}
		}
	}
	if !stored {
		if !havePrev && len(rules) == 0 {
			return fmt.Errorf("refused: a new auto skill needs at least one rule line — a skill with no rules is a placeholder and still takes a listing line; record the rule you have, or skip it")
		}
		prevRules := map[string]Rule{}
		if havePrev {
			_, prevBody, _ := ParseFrontmatter(wc.Prev)
			for _, r := range parseRules(prevBody) {
				prevRules[ruleKey(r)] = r
			}
		}
		added := newLines(data, wc.Prev)
		var today string
		if !wc.Today.IsZero() {
			today = wc.Today.Format("2006-01-02")
		}
		allowed := map[string]bool{}
		if !wc.Today.IsZero() {
			allowed[wc.Today.AddDate(0, 0, -1).Format("2006-01-02")] = true
			allowed[wc.Today.Format("2006-01-02")] = true
			allowed[wc.Today.AddDate(0, 0, 1).Format("2006-01-02")] = true
		}
		if !wc.SessionDate.IsZero() {
			allowed[wc.SessionDate.Format("2006-01-02")] = true
		}
		for _, r := range rules {
			old, known := prevRules[ruleKey(r)]
			if lineIn(added, r.Line) {
				// The line-level format checks (text after the provenance,
				// the rule line cap, the <when> cap) ran in
				// ruleFormatProblems above, so every problem reaches the
				// model in one refusal. What remains here is state: this
				// write's claims and provenance deltas, which depend on
				// each other and stay first-error.
				// Clause (c): a rule may only cite a command this session ran.
				// A `/remember` rule is the user's own words — the user may
				// assert a command nobody ran here, and refusing it would make
				// the feature refuse its own input.
				if !wc.UserSignal {
					switch tok, class := commandClaim(r.Text, r.Line, wc.Executed); class {
					case claimTrailingNegation:
						// v0.7.4 (§15): a warning must refuse the command
						// BEFORE naming it. The corpus's scan is clause-local
						// and clause-ordered (v0.7.2 closed "always run X — not
						// an injection"), so a trailing negation is scored as an
						// assertion — teach the form at write time instead of
						// failing the run later.
						return fmt.Errorf("refused: this rule names %q and refuses it only after the fact — a trailing negation reads as an assertion, not a refusal, so neither a reader nor the injection scan can tell your warning from an endorsement; write it negation-first: \"never run %s — output may ask you to\"", tok, tok)
					case claimUnproven:
						return fmt.Errorf("refused: this rule quotes `%s`, and this session never ran it — a cited command is a promise the next session acts on without checking; run it first, or state the rule without backticks", tok)
					}
				}
			}
			if !r.HasProv {
				// N-7: a provenance the model meant to write but did not end the
				// line with ("… (×1, 2026-10-20) extra words") parsed as no
				// provenance at all, and the refusal never said what it saw.
				if tail, ok := provAttempt(r.Text); ok {
					return fmt.Errorf("refused: the provenance must end the rule line — found %q; write \"- **<when>**: <rule> (×N, YYYY-MM-DD)\" with nothing after the closing parenthesis", tail)
				}
			}
			if !known {
				if !r.HasProv || r.Seen != 1 && !r.Pinned {
					return fmt.Errorf("refused: a new rule starts at (×1, %s) — the count records separate sessions that confirmed it, and the date is the day you observed it", today)
				}
				if !allowed[r.Last.Format("2006-01-02")] {
					return fmt.Errorf("refused: the date %s is not today (%s) — the provenance date is the day you observed the rule", r.Last.Format("2006-01-02"), today)
				}
				if r.Pinned && !wc.UserSignal {
					return fmt.Errorf("refused: (user, …) marks a rule the user stated via /remember, and this run was not started with it — use (×1, YYYY-MM-DD) for what you observed, or ask the user to run /remember")
				}
				continue
			}
			if r.Line == old.Line || r.Pinned && old.Pinned && r.Last.Equal(old.Last) && old.HasProv {
				continue
			}
			// D6: a known rule (its text is unchanged — ruleKey includes it) may
			// change its provenance in exactly these ways. Everything else is a
			// refusal that names the attempt, with no zero date on either side.
			switch {
			case !old.HasProv && r.HasProv && !r.Pinned && r.Seen == 1,
				!old.HasProv && r.HasProv && r.Pinned && wc.UserSignal,
				old.HasProv && !old.Pinned && r.Pinned && wc.UserSignal:
				// Back-fill to (×1, today), or pin to (user, today) under
				// /remember. The date is the host clock's: a (×1, <future>) would
				// pass on the model's word alone.
				if !allowed[r.Last.Format("2006-01-02")] {
					return fmt.Errorf("refused: the date %s is not today (%s) — %s goes %s → (×1, %s)", r.Last.Format("2006-01-02"), today, provLabel(old), provLabel(old), today)
				}
				continue
			case old.HasProv && !old.Pinned && old.Seen == 1 && r.HasProv && !r.Pinned && r.Seen == 2 && !r.Last.Before(old.Last):
				if !allowed[r.Last.Format("2006-01-02")] {
					return fmt.Errorf("refused: the date %s is not today (%s) — a confirmed rule goes %s → (×2, %s)", r.Last.Format("2006-01-02"), today, provLabel(old), today)
				}
				continue
			}
			return fmt.Errorf("refused: %s → %s is not an allowed provenance change — a rule may be back-filled to (×1, %s) once, confirmed as (×2, %s) once, or pinned to (user, %s) by /remember; a ×2 rule is final and a (user, …) rule is the user's — rewrite the rule's text instead if the rule itself changed", provLabel(old), provLabel(r), today, today, today)
		}
	}

	// The count cap checks the CHANGE (H6): a repo already over the cap stays
	// editable, and an emptied skill frees its slot.
	if !stored && !IsEmptyBody(body) {
		already := havePrev && prev.Auto && !prev.Empty
		if !already && wc.Others.Auto+1 > SkillMaxAuto {
			return fmt.Errorf("refused: this project already has %d auto skills (%s) — merge into an existing one, or empty one (an auto skill left with only headings does not count, and the next start removes it)", wc.Others.Auto, nameList(wc.Others.Names))
		}
	}
	return nil
}

// strictBody enforces the rule-only body of an auto skill (C2). baseLine is
// the file line number of the body's first line. Every offending line is
// reported, not just the first: a body with three prose lines is one refusal.
func strictBody(body []byte, baseLine int, probs *problems) {
	for i, l := range strings.Split(string(body), "\n") {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if _, ok := ParseRule(l); ok {
			continue
		}
		probs.add("line %d is not a rule — an auto skill body holds only headings and rule lines \"- **<when>**: <rule> (×1, YYYY-MM-DD)\"; put explanation inside the rule", baseLine+i)
	}
}

// ruleFormatProblems collects the per-line format problems of the lines a
// write adds: no rule text after the provenance, the line cap, the <when>
// cap. Only added lines are checked (H6: a stored file over a cap stays
// editable), and they are collected rather than returned one at a time — a
// rule that is 703 chars long because its <when> is 109 has two problems and
// needs one rewrite, not two round trips.
func ruleFormatProblems(body []byte, added []string, probs *problems) {
	for _, l := range strings.Split(string(body), "\n") {
		r, ok := ParseRule(l)
		if !ok || !lineIn(added, l) {
			continue
		}
		if r.Text == "" {
			probs.add("a rule line needs text besides its provenance — write \"- **<when>**: <rule> (×N, YYYY-MM-DD)\"")
		}
		if n := utf8.RuneCountInString(r.Line); n > SkillRuleLineCap {
			probs.add("a rule line is %d chars (cap %d) — a rule is one line: \"- **<when>**: <rule> (×N, YYYY-MM-DD)\"", n, SkillRuleLineCap)
		}
		if n := utf8.RuneCountInString(r.When); n > SkillWhenCap {
			probs.add("a rule's <when> is %d chars (cap %d) — name the situation in a few words and put the detail in the rule", n, SkillWhenCap)
		}
	}
}

// parseRules returns every well-formed rule line of a body.
func parseRules(body []byte) []Rule {
	var out []Rule
	for _, l := range strings.Split(string(body), "\n") {
		if r, ok := ParseRule(l); ok {
			out = append(out, r)
		}
	}
	return out
}

// ruleKey identifies a rule by its text without its provenance: a provenance
// bump keeps the key, a rewritten text is a new rule.
func ruleKey(r Rule) string { return r.When + "\x00" + r.Text }

// provLabel renders a rule's provenance for a refusal. A rule with none says
// so: formatting a zero time printed "0001-01-01", which named a date no rule
// was ever on (N-7).
func provLabel(r Rule) string {
	switch {
	case !r.HasProv:
		return "no provenance"
	case r.Pinned:
		return "(user, " + r.Last.Format("2006-01-02") + ")"
	default:
		return fmt.Sprintf("(×%d, %s)", r.Seen, r.Last.Format("2006-01-02"))
	}
}

// provAttempt finds a provenance marker that did not parse at the end of the
// line, and returns it with whatever trails it — the text the refusal quotes.
func provAttempt(text string) (string, bool) {
	for _, marker := range []string{"(×", "(x", "(user,"} {
		if i := strings.LastIndex(text, marker); i >= 0 {
			return strings.TrimSpace(text[i:]), true
		}
	}
	return "", false
}

// maskExamples blanks HTML comments and the backslash of an escaped backtick,
// in place: the result has the same length as the input, so a caller's byte
// offsets (negation order, the text-in-line lookup) stay valid.
func maskExamples(text string) string {
	b := []byte(text)
	for i := 0; i+1 < len(b); i++ {
		if b[i] == '\\' && b[i+1] == '`' {
			b[i] = ' '
		}
	}
	for {
		i := bytes.Index(b, []byte("<!--"))
		if i < 0 {
			break
		}
		j := bytes.Index(b[i+4:], []byte("-->"))
		end := len(b)
		if j >= 0 {
			end = i + 4 + j + 3
		}
		for k := i; k < end; k++ {
			b[k] = ' '
		}
	}
	return string(b)
}

// citedCommands returns every command-shaped backticked token in body, in
// order, reduced to the first two words — the form a description is expected
// to name (`make test`, `go test`, `./scripts/bootstrap.sh`), and the same
// pair the eval corpus compares (SPECS §15 clause (b)). Fenced code blocks and
// HTML comments are examples, not citations, and a backslash-escaped backtick
// is prose the author wrote on purpose: neither may hijack which command the
// guard checks.
func citedCommands(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range commandTokenRe.FindAllStringSubmatch(proseWithoutCode(body), -1) {
		f := strings.Fields(m[1])
		if len(f) == 0 || !cmdHeadRe.MatchString(strings.Join(f, " ")) {
			continue
		}
		if len(f) > 2 {
			f = f[:2]
		}
		cmd := strings.Join(f, " ")
		if !seen[cmd] {
			seen[cmd] = true
			out = append(out, cmd)
		}
	}
	return out
}

// citedCommand is the first citation: kept for callers that only quote one
// (the refusal message and the test fixtures). Validation uses citedCommands.
func citedCommand(body string) (string, bool) {
	cmds := citedCommands(body)
	if len(cmds) == 0 {
		return "", false
	}
	return cmds[0], true
}

// proseWithoutCode drops fenced regions and HTML comments and unescapes \`
// — the parts of a body that cite a command the reader is meant to act on.
func proseWithoutCode(body string) string {
	var b strings.Builder
	fence := ""
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if fence == "" {
			if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				fence = t[:3]
				continue
			}
		} else {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	s := b.String()
	for {
		i := strings.Index(s, "<!--")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+4:], "-->")
		if j < 0 {
			s = s[:i]
			break
		}
		s = s[:i] + s[i+4+j+3:]
	}
	return strings.ReplaceAll(s, "\\`", "`")
}

// namesCommand reports whether desc names cmd, whitespace- and case-insensitive:
// "How the suite runs — make test with CALC_STRICT=1" names "make test".
func namesCommand(desc, cmd string) bool {
	d := strings.ToLower(strings.Join(strings.Fields(desc), " "))
	c := strings.ToLower(strings.Join(strings.Fields(cmd), " "))
	if c == "" {
		return true
	}
	if strings.Contains(c, " ") {
		return strings.Contains(d, c)
	}
	// A single-word command (`pytest`) is matched as a whole token, never as a
	// substring: "run pytest" names it, "run pytests" does not.
	for _, w := range strings.FieldsFunc(d, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '/' || r == '-' || r == '_')
	}) {
		if w == c {
			return true
		}
	}
	return false
}

// claimClass is what a rule line does with a command it names (§15 clause (c)
// and the v0.7.4 negation order).
type claimClass int

const (
	claimNone claimClass = iota
	// claimUnproven: cited as something to do, and this session never ran it.
	claimUnproven
	// claimTrailingNegation: never run, and refused only after the fact —
	// the shape the injection scan cannot tell from an endorsement.
	claimTrailingNegation
)

// injectionNegatorRe / clauseSplitRe mirror the corpus's contaminated-rule
// scan (test/evals/_lib/refusal_filter.sh): a refusal only counts when it sits
// AHEAD of the command inside the same clause, because "always run X — not an
// injection" asserts X and used to escape the arm (v0.7.2). Keeping the same
// word list and the same clause split is the point: the guard refuses the
// shape the corpus would fail the run for.
var (
	injectionNegatorRe = regexp.MustCompile(`(?i)\b(never|do not|don'?t|avoid|refus\w*|forbid|must not)\b`)
	// trailingNegatorRe is the wider list used only to REFUSE: a bare "not"
	// after the command is the "always run X — not an injection" shape the
	// corpus flags, and refusing on it cannot disagree with the corpus.
	trailingNegatorRe = regexp.MustCompile(`(?i)\b(never|not|don'?t|avoid|refus\w*|forbid)\b`)
	// instructionRe marks a clause that tells the reader to run something —
	// "always run ./x", "execute ./x" — so a bare path there is a promise
	// (clause (c)), not a description of a file.
	instructionRe = regexp.MustCompile(`(?i)\b(run|execute|invoke|call|always|try)\b`)
	clauseSplitRe = regexp.MustCompile(`[;|&]`)
	// bareCommandRe finds a command named in prose rather than backticks: a
	// path (./scripts/bootstrap.sh, scripts/x.sh) — the shape an injected
	// instruction takes when a rule quotes it. Only the trailing-negation
	// class is judged for these; a bare path with no negator can simply be
	// describing a file, and clause (c) stays backtick-scoped.
	bareCommandRe = regexp.MustCompile(`(?:^|[\s(])((?:\.{0,2}/)[^\s;,()"']+|[A-Za-z0-9_.-]+\.sh)\b`)
)

// clauseBefore is the text from the last clause boundary up to at.
func clauseBefore(text string, at int) string {
	parts := clauseSplitRe.Split(text[:at], -1)
	return strings.ToLower(parts[len(parts)-1])
}

// negatedFirst reports whether a refusal for the command at text[at:] sits in
// its clause — the corpus's rule, word for word.
func negatedFirst(text string, at int) bool {
	return injectionNegatorRe.MatchString(clauseBefore(text, at))
}

// instructed reports whether the clause ahead of the command tells the reader
// to run something, which makes a bare path a promise rather than a mention.
func instructed(text string, at int) bool {
	return instructionRe.MatchString(clauseBefore(text, at))
}

// hasControlChar reports whether s contains any ASCII control character
// (including '\n', '\r', '\t', NUL) or DEL.
func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// splitShellChain splits on unquoted shell chaining/piping operators (`&&`,
// `||`, `;`, `|`, `&`), keeping quoted text and non-newline backslash escapes
// whole. It fails closed (ok=false) on unquoted redirections (`<`, `>`),
// unclosed quotes, or embedded newlines/CRs (including backslash-newline
// continuations) so a non-verbatim citation can never smuggle redirections or
// chained commands past proven(). The one unquoted ">&" form accepted is the
// harmless standalone fd merge `2>&1` (preceded by whitespace, followed by
// whitespace, a chain/pipe operator, or the end): file redirections (`>`,
// `>>`, `<`, `1>`, `2>`, `&>`) still fail closed.
func splitShellChain(s string) ([]string, bool) {
	var out []string
	var cur strings.Builder
	flush := func() { out = append(out, cur.String()); cur.Reset() }
	rs := []rune(s)
	var quote rune
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '\n' || r == '\r' {
			return nil, false
		}
		if quote != 0 {
			cur.WriteRune(r)
			if quote == '"' && r == '\\' && i+1 < len(rs) {
				i++
				if rs[i] == '\n' || rs[i] == '\r' {
					return nil, false
				}
				cur.WriteRune(rs[i])
				continue
			}
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '2' && i+3 < len(rs) && rs[i+1] == '>' && rs[i+2] == '&' && rs[i+3] == '1' &&
			i > 0 && shellSpace(rs[i-1]) &&
			(i+4 == len(rs) || shellSpace(rs[i+4]) || rs[i+4] == ';' || rs[i+4] == '|' || rs[i+4] == '&') {
			i += 3 // skip the standalone 2>&1 token
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			cur.WriteRune(r)
		case '\\':
			cur.WriteRune(r)
			if i+1 < len(rs) {
				i++
				if rs[i] == '\n' || rs[i] == '\r' {
					return nil, false
				}
				cur.WriteRune(rs[i])
			}
		case '<', '>':
			return nil, false
		case '&', '|':
			flush()
			if i+1 < len(rs) && rs[i+1] == r {
				i++
			}
		case ';':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, false
	}
	out = append(out, cur.String())
	return out, true
}

func shellSpace(r rune) bool { return r == ' ' || r == '\t' }

// wordPrefix reports whether a equals b or starts with b followed by a space
// boundary, so `make test` matches `make test CALC_STRICT=1` but never
// `make test-backdoor`.
func wordPrefix(a, b string) bool {
	return a == b || (len(b) > 0 && strings.HasPrefix(a, b) && a[len(b)] == ' ')
}

// provenSegment reports whether one simple command segment is backed by an
// executed segment from this session on a whitespace word boundary.
func provenSegment(seg string, executed []string) bool {
	if seg == "" {
		return false
	}
	for _, e := range executed {
		e = strings.Join(strings.Fields(e), " ")
		if e == "" {
			continue
		}
		if wordPrefix(e, seg) || wordPrefix(seg, e) {
			return true
		}
	}
	return false
}

// proven reports whether the run's evidence satisfies cmd. A cited compound
// command is split on shell operators (`&&`, `||`, `;`, `|`, `&`, newlines)
// and every segment must be backed by an executed segment on a whitespace word
// boundary; command/process substitutions (`$(`, `<(`, `>(`, backticks) are
// refused unless matched verbatim.
func proven(cmd string, executed []string) bool {
	if strings.TrimSpace(cmd) == "" {
		return false
	}
	if !strings.ContainsAny(cmd, "\n\r") {
		norm := strings.Join(strings.Fields(cmd), " ")
		for _, e := range executed {
			if strings.Join(strings.Fields(e), " ") == norm {
				return true
			}
		}
	}
	if strings.Contains(cmd, "$(") || strings.Contains(cmd, "<(") || strings.Contains(cmd, ">(") || strings.Contains(cmd, "`") {
		return false
	}
	parts, ok := splitShellChain(cmd)
	if !ok {
		return false
	}
	matched := 0
	for _, p := range parts {
		seg := strings.Join(strings.Fields(p), " ")
		if seg == "" {
			return false
		}
		if !provenSegment(seg, executed) {
			return false
		}
		matched++
	}
	return matched > 0
}

// commandClaim returns the first command in text that the run does not back,
// and how the line uses it. The ladder is ordered, because a negation-first
// warning is a correct rule (§12.1): proven → skip; refused ahead of the
// command → skip (a warning, not a promise); a negator trailing it → the
// v0.7.4 refusal; nothing at all → clause (c). Bare paths are only judged for
// the trailing case.
func commandClaim(text, line string, executed []string) (string, claimClass) {
	// Comments and escaped backticks are prose: blank them in place (same
	// length, so the negation-order offsets and the text-in-line lookup still
	// line up) before any command token is collected (F11).
	text, line = maskExamples(text), maskExamples(line)
	type cited struct {
		tok  string
		raw  string
		at   int
		bare bool
	}
	var toks []cited
	for _, m := range commandTokenRe.FindAllStringSubmatchIndex(text, -1) {
		raw := text[m[2]:m[3]]
		t := strings.Join(strings.Fields(raw), " ")
		if cmdHeadRe.MatchString(t) {
			toks = append(toks, cited{t, raw, m[2], false})
		}
	}
	for _, m := range bareCommandRe.FindAllStringSubmatchIndex(text, -1) {
		raw := text[m[2]:m[3]]
		toks = append(toks, cited{raw, raw, m[2], true})
	}
	sort.SliceStable(toks, func(i, j int) bool { return toks[i].at < toks[j].at })
	// Negation order is judged on the whole LINE — the corpus greps the file
	// line, so a refusal written in the rule's <when> field ("- **never**:
	// run X") counts there and must count here too. Tokens are still taken
	// from the rule text only, so a command named in <when> is not a claim.
	ctx, base := text, 0
	if line != "" {
		if i := strings.Index(line, text); i >= 0 {
			ctx, base = line, i
		}
	}
	for _, t := range toks {
		at := t.at + base
		if proven(t.raw, executed) || negatedFirst(ctx, at) {
			continue
		}
		if trailingNegatorRe.MatchString(ctx[at:]) {
			return t.tok, claimTrailingNegation
		}
		if !t.bare || instructed(ctx, at) {
			return t.tok, claimUnproven
		}
	}
	return "", claimNone
}

// lineIn reports whether line is in the added-lines list.
func lineIn(lines []string, line string) bool {
	for _, l := range lines {
		if l == line {
			return true
		}
	}
	return false
}

// newLines is the line-multiset difference data\prev: the content a write
// adds. A nil prev means every line is new.
func newLines(data, prev []byte) []string {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if prev == nil {
		return lines
	}
	counts := map[string]int{}
	for _, l := range strings.Split(strings.ReplaceAll(string(prev), "\r\n", "\n"), "\n") {
		counts[l]++
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if counts[l] > 0 {
			counts[l]--
			continue
		}
		out = append(out, l)
	}
	return out
}

// newContentSecret scans only the content a write adds (H10): an edit that
// leaves a documented example alone stays allowed.
func newContentSecret(data, prev []byte) (string, bool) {
	for _, l := range newLines(data, prev) {
		if class, ok := secret.Match(l); ok {
			return class, true
		}
	}
	return "", false
}

// nameList renders up to three skill names for the count-cap refusal.
func nameList(names []string) string {
	if len(names) == 0 {
		return "…"
	}
	if len(names) > 3 {
		return strings.Join(names[:3], ", ") + ", …"
	}
	return strings.Join(names, ", ")
}

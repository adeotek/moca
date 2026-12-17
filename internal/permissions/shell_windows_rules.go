package permissions

import (
	"fmt"
	"regexp"
	"strings"
)

// winSplit ends one statement and starts the next. A newline belongs in the
// class: PowerShell treats CR, LF and CRLF as statement separators, so leaving
// them out made every line after the first an *argument* of the first — a
// block whose head was a builtin or an allowlisted name was cleared whole.
var winSplit = regexp.MustCompile("&&|\\|\\||[;|\r\n]")

// winCommentFree drops block comments (<# ... #>) and whole-line comments
// starting with '#' before the command is split, tracking PowerShell single-
// and double-quote state so a `<#` or `#` inside a quoted string is never
// mistaken for a comment delimiter. Any ambiguous lexical construct (backtick
// escapes, typographic quotes, here-strings, subexpressions inside double
// quotes, or unterminated quotes/comments) fails closed by returning command
// unmodified so nothing executable can ever be stripped away.
func winCommentFree(command string) string {
	if !strings.ContainsRune(command, '#') {
		return command
	}
	// Bail out untouched on ambiguous PowerShell lexical constructs that our
	// simple quote tracker does not model (backticks, typographic quotes,
	// here-strings). Returning command unmodified removes nothing.
	if strings.ContainsAny(command, "`‘’‚‛“”„") {
		return command
	}
	var b strings.Builder
	b.Grow(len(command))
	quote := byte(0) // 0, '\'', or '"'
	lineStart := true
	n := len(command)
	for i := 0; i < n; i++ {
		c := command[i]
		if quote != 0 {
			if quote == '"' && c == '$' && i+1 < n && command[i+1] == '(' {
				return command // interpolated subexpression inside double quotes
			}
			b.WriteByte(c)
			if c == quote {
				if i+1 < n && command[i+1] == quote {
					// Doubled quote escape inside string literal.
					b.WriteByte(command[i+1])
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		// Outside quotes.
		if c == '@' && i+1 < n && (command[i+1] == '\'' || command[i+1] == '"') {
			return command // here-string
		}
		if c == '\'' || c == '"' {
			if i > 0 {
				switch command[i-1] {
				case ' ', '\t', '\r', '\n', ';', '|', '&', '(', '{', ',', '=', ':':
				default:
					return command // mid-word quote is literal in PS arg mode: fail closed
				}
			}
			quote = c
			lineStart = false
			b.WriteByte(c)
			continue
		}
		if c == '<' && i+1 < n && command[i+1] == '#' {
			// PowerShell block comment: scan to the matching #>.
			end := strings.Index(command[i+2:], "#>")
			if end < 0 {
				return command // unterminated block comment: fail closed
			}
			body := command[i+2 : i+2+end]
			if strings.ContainsAny(body, "\r\n") {
				b.WriteByte('\n')
				lineStart = true
			} else {
				b.WriteByte(' ')
			}
			i = i + 2 + end + 1 // loop increments past '>'
			continue
		}
		if lineStart && c == '#' {
			for i < n && command[i] != '\n' && command[i] != '\r' {
				i++
			}
			if i < n {
				if command[i] == '\r' && i+1 < n && command[i+1] == '\n' {
					i++
				}
				b.WriteByte('\n')
			}
			lineStart = true
			continue
		}
		b.WriteByte(c)
		switch c {
		case '\n', '\r':
			lineStart = true
		case ' ', '\t':
			// keep lineStart as-is
		default:
			lineStart = false
		}
	}
	if quote != 0 {
		return command // unterminated quote: fail closed
	}
	return b.String()
}

// winBlockOnly reports a segment that is nothing but block delimiters. Under
// the newline split every statement inside a block is its own segment, so a
// lone `{` or `}` runs nothing and must not prompt under a name like "}".
func winBlockOnly(fields []string) bool {
	for _, f := range fields {
		switch strings.Trim(f, `"'`) {
		case "{", "}", "(", ")":
		default:
			return false
		}
	}
	return true
}

var winAsk = map[string]bool{"remove-item": true, "rm": true, "ri": true, "del": true, "erase": true, "rd": true, "rmdir": true}

// Auto mode on Windows (the Unix risk table on best-effort words).
var (
	// winAutoNonLit: characters that make a PowerShell argument's value
	// unknowable for the table — wildcards, arrays, redirects, drive /
	// provider / stream / -Param:value colons, ~ (home and 8.3 short
	// names), and the typographic quotes and dashes PowerShell accepts.
	winAutoNonLit = "*?[],:<>&~!‘’‚‛“”„–—―"
	// winAlwaysAsk: code runners and system control with no Unix spelling
	// in the table — every invocation asks. `&` and `.` are PowerShell's call
	// and dot-source operators: `& $cmd` runs whatever the variable holds.
	winAlwaysAsk = map[string]bool{
		"&": true, ".": true,
		"iex": true, "invoke-expression": true, "invoke-command": true, "icm": true,
		"start-process": true, "saps": true, "start": true, "invoke-item": true, "ii": true,
		"cmd": true, "powershell": true, "pwsh": true, "wscript": true, "cscript": true, "mshta": true,
		"rundll32": true, "regsvr32": true, "reg": true, "sc": true, "net": true, "schtasks": true,
		"taskkill": true, "stop-process": true, "spps": true, "stop-computer": true, "restart-computer": true,
		"set-executionpolicy": true, "winget": true, "choco": true, "scoop": true,
		// PowerShell statement keywords and code runners with no Unix spelling:
		// the table cannot see what a block or a compiled type does, and the
		// classifier receives only text, so these ask every time.
		"for": true, "foreach": true, "while": true, "do": true, "switch": true,
		"start-job": true, "start-threadjob": true, "add-type": true,
		"register-objectevent": true, "register-engineevent": true, "register-scheduledjob": true,
		"install-module": true, "save-module": true, "import-module": true, "save-help": true,
		"get-credential": true, "new-service": true, "set-service": true, "stop-service": true,
		"new-itemproperty": true, "set-itemproperty": true, "remove-itemproperty": true,
		"rename-itemproperty": true, "copy-itemproperty": true, "move-itemproperty": true,
		// Destructive file content and machine state the table has no operand
		// model for: Clear-Content truncates a file and Set-Item writes any
		// provider (file, registry, env), so neither may reach the classifier.
		"clear-content": true, "clc": true, "clear-item": true, "cli": true,
		"set-item": true, "si": true,
		// Disk, boot, firewall and ACL tools. `format` and `diskpart` destroy
		// data irrecoverably and have no row; `format-volume` is hard-denied
		// already, the rest ask every time rather than being judged by a model.
		"format": true, "diskpart": true, "clear-disk": true, "initialize-disk": true,
		"bcdedit": true, "netsh": true, "wmic": true,
		"icacls": true, "cacls": true, "takeown": true,
		"unblock-file": true, "set-authenticodesignature": true,
		"invoke-webrequest": true, "iwr": true, "invoke-restmethod": true, "irm": true,
	}
	// winCd: commands after which the cwd is no longer the workdir.
	winCd = map[string]bool{"cd": true, "chdir": true, "sl": true, "set-location": true,
		"pushd": true, "push-location": true, "popd": true, "pop-location": true}
	// winDefines: commands that change how later names or values resolve,
	// tainting the rest of the command even when a rule allowed them.
	winDefines = map[string]bool{".": true, "&": true, "function": true, "filter": true,
		"set-alias": true, "sal": true, "new-alias": true, "nal": true, "set-variable": true, "sv": true,
		"new-variable": true, "nv": true, "set-item": true, "si": true, "new-item": true, "ni": true,
		"import-module": true, "ipmo": true, "set": true}
)

// winPathCheck narrows the Unix path check to what the best-effort Windows
// words can place: plain relative paths only. A rooted path (`\x`, `/x`),
// a drive or provider path (no ':' reaches here — it is non-literal), and a
// component with a trailing dot or space (Windows drops them: `.git.` is
// .git; a read of Go's `...` pattern excepted) are outside; separators are normalized for the shared guards.
func winPathCheck(inner pathFunc) pathFunc {
	return func(p string, write bool) pathClass {
		// Judge the value, not its quoted spelling: `'..\x'` is a traversal and
		// `'.moca/skills/x/SKILL.md'` is a skills write.
		p = strings.Trim(p, `"'`)
		if p == "" || strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/") || strings.ContainsAny(p, ":~") {
			return pathOut
		}
		if write && strings.ContainsAny(p, "*?[]") {
			return pathOut
		}
		for _, c := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
			if c == "." || c == ".." || (c == "..." && !write) { // `./...`: Go's package pattern, read only
				continue
			}
			if strings.TrimRight(c, ". ") != c {
				return pathOut
			}
		}
		return inner(strings.ReplaceAll(p, `\`, "/"), write)
	}
}

// checkWindows is best-effort (no PowerShell parser in v1, §7): the first
// token of every ;/|/&&/|| segment is checked, plus — for `rtk` — the
// wrapped command word on the same best-effort basis: no quoting model and
// no option tables, so a later `--shell <cmd-string>` shape is only
// approximated, never analysed (review F1/M4). Documented as weaker than
// Unix.
// winSkillWriters are the cmdlets whose literal argument names a file they
// write. The Windows parser is a word model by design (§7: no PowerShell
// parser, no quoting model), so the skills-dir test is textual on the
// normalised path rather than a filesystem resolution — the same class of
// check the Unix walk does, at the same (pattern-level) strength.
var winSkillWriters = map[string]bool{
	"set-content": true, "add-content": true, "out-file": true, "new-item": true,
	"set-item": true, "si": true, "sc": true, "copy-item": true, "move-item": true,
	"rename-item": true, "tee-object": true,
	"remove-item": true, "rm": true, "ri": true, "del": true, "erase": true,
	"rd": true, "rmdir": true, "clear-content": true, "clc": true,
	"clear-item": true, "cli": true,
}

func (s *Shell) checkWinSkillArgs(ws []Word) error {
	if s.skillDir == "" || len(ws) == 0 {
		return nil
	}
	if !winSkillWriters[winCanon(ws[0].Text)] {
		return nil
	}
	checkVal := func(val string) error {
		if val == "" {
			return nil
		}
		norm := strings.ReplaceAll(strings.Trim(val, `"'`), `\`, "/")
		if winSkillPath(val) || s.skillTarget(norm) {
			return errSkillWrite
		}
		return nil
	}
	for _, w := range ws[1:] {
		if !w.Literal {
			continue
		}
		trimmed := strings.Trim(w.Text, `"'`)
		if strings.HasPrefix(trimmed, "-") {
			if _, attached, ok := strings.Cut(trimmed, ":"); ok {
				if err := checkVal(attached); err != nil {
					return err
				}
			}
			continue
		}
		if err := checkVal(w.Text); err != nil {
			return err
		}
	}
	return nil
}

// unwrapWinRTK unwraps `rtk` on Windows (both word model and parsed AST),
// rejecting command-string flags (`-c`/`--command`/`--shell`) and unknown
// runner options just like Unix rtkRunTarget.
func (s *Shell) unwrapWinRTK(ws []Word, classify func([]Word) error) error {
	if len(ws) == 0 || ws[0].Text != "rtk" {
		return nil
	}
	j := 1
	for j < len(ws) && ws[j].Literal && strings.HasPrefix(ws[j].Text, "-") {
		j++
	}
	if j >= len(ws) {
		return nil
	}
	if !ws[j].Literal {
		return errNonLiteral
	}
	sub := winName(ws[j].Text)
	switch {
	case rtkSelf[sub]:
		return nil
	case rtkRun[sub]:
		j++
		for j < len(ws) {
			if !ws[j].Literal {
				return errNonLiteral
			}
			t := ws[j].Text
			switch {
			case t == "--":
				j++
				if j < len(ws) && ws[j].Literal && strings.HasPrefix(ws[j].Text, "-") {
					return fmt.Errorf("cannot analyse `rtk %s -- %s`: the word after `--` is option-shaped; run the command without the option", sub, ws[j].Text)
				}
				goto dispatch
			case t == "--ultra-compact" || t == "--skip-env" || t == "-h" || t == "--help":
				j++
			case rtkShellString(sub, t):
				return fmt.Errorf("cannot analyse `rtk %s %s`: it runs a shell command string; run the command without the option", sub, t)
			case strings.HasPrefix(t, "-"):
				return fmt.Errorf("cannot analyse `rtk %s` option %q; run the command without the option", sub, t)
			default:
				goto dispatch
			}
		}
	dispatch:
		if j < len(ws) {
			if !ws[j].Literal {
				return errNonLiteral
			}
			subWs := append([]Word{{Text: winName(ws[j].Text), Literal: true}}, ws[j+1:]...)
			return classify(subWs)
		}
		return nil
	default:
		subWs := append([]Word{{Text: sub, Literal: true}}, ws[j+1:]...)
		return classify(subWs)
	}
}

// winExtractRedirectTargets pulls file-write redirection targets (`>`, `>>`,
// `2>`, `*>`, ignoring stream merges like `2>&1`) out of a word-model segment
// so plan mode and skill guards can confine Windows redirections too.
func winExtractRedirectTargets(fields []string, nonLit string) []Word {
	var out []Word
	isDigits := func(s string) bool {
		return s != "" && strings.Trim(s, "0123456789") == ""
	}
	for k := 0; k < len(fields); k++ {
		f := fields[k]
		if winQuoted(f) {
			continue
		}
		pos := strings.IndexByte(f, '>')
		if pos < 0 {
			continue
		}
		after := pos
		for after < len(f) && f[after] == '>' {
			after++
		}
		rest := f[after:]
		if strings.HasPrefix(rest, "&") {
			if isDigits(rest[1:]) {
				continue // stream merge like 2>&1
			}
			if rest == "&" && k+1 < len(fields) && isDigits(fields[k+1]) {
				k++
				continue
			}
		}
		var target string
		if rest != "" {
			target = rest
		} else if k+1 < len(fields) {
			k++
			target = fields[k]
		} else {
			out = append(out, Word{Literal: false})
			continue
		}
		lit := !strings.ContainsAny(target, nonLit) || winQuoted(target)
		out = append(out, Word{Text: target, Literal: lit})
	}
	return out
}

// psPlainRedirectTarget checks a redirect target string when a parsedScript
// omitted the explicit Literal bit (legacy fixtures or synthetic tests).
func psPlainRedirectTarget(t string) bool {
	if winQuoted(t) {
		return true
	}
	return t != "" && !strings.ContainsAny(t, "$`(){}@%")
}

// psNullTarget reports PowerShell's null sink: `> $null` discards output and
// writes no file (the /dev/null of PowerShell). Quoted `'$null'` is a literal
// filename in PowerShell and is NOT a null sink.
func psNullTarget(t string) bool {
	return strings.EqualFold(strings.TrimSpace(t), "$null")
}

// winFields splits a PowerShell segment on unquoted whitespace, preserving a
// quoted substring (quotes included) as one field, so a `>` inside a quoted
// argument is never read as a redirection and a quoted target with spaces
// stays whole.
func winFields(seg string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	inTok := false
	rs := []rune(seg)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if quote != 0 {
			cur.WriteRune(r)
			switch {
			case r == quote && quote == '\'' && i+1 < len(rs) && rs[i+1] == '\'':
				i++
				cur.WriteRune(rs[i])
			case r == quote:
				quote = 0
			case r == '`' && quote == '"' && i+1 < len(rs):
				i++
				cur.WriteRune(rs[i])
			}
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote = r
			cur.WriteRune(r)
			inTok = true
		case r == ' ' || r == '	' || r == '\n' || r == '\r':
			if inTok {
				out = append(out, cur.String())
				cur.Reset()
				inTok = false
			}
		case r == '`' && i+1 < len(rs):
			cur.WriteRune(r)
			i++
			cur.WriteRune(rs[i])
			inTok = true
		default:
			cur.WriteRune(r)
			inTok = true
		}
	}
	if inTok {
		out = append(out, cur.String())
	}
	return out
}

// checkTeePlan enforces plan mode's write zone on Tee-Object: the same guard
// the word model applies, shared with the parsed path so an auto-mode parse
// cannot skip it.
func (s *Shell) checkTeePlan(ws []Word, cwdUnknown bool) error {
	if s.planDir == "" || len(ws) == 0 || winCanon(strings.Trim(ws[0].Text, `"'`)) != "tee-object" {
		return nil
	}
	teeParams := winCmdlets["tee-object"].params
	skipNext := false
	for _, w := range ws[1:] {
		if skipNext {
			skipNext = false
			if w.Literal {
				continue
			}
			return fmt.Errorf("non-literal tee target refused")
		}
		trimmed := strings.Trim(w.Text, `"'`)
		if w.Literal && strings.HasPrefix(trimmed, "-") && trimmed != "-" && trimmed != "--" {
			name, attached, has := winParamName(trimmed)
			_, p, known := winResolveParam(name, teeParams)
			if has {
				if known && (p == pSwitch || p == pValue) {
					continue
				}
				norm := strings.ReplaceAll(strings.Trim(attached, `"'`), `\`, "/")
				if err := s.checkTargetText(norm, cwdUnknown); err != nil {
					return err
				}
				continue
			}
			if known && p == pValue {
				skipNext = true
			}
			continue
		}
		if !w.Literal {
			return fmt.Errorf("non-literal tee target refused")
		}
		norm := strings.ReplaceAll(trimmed, `\`, "/")
		if err := s.checkTargetText(norm, cwdUnknown); err != nil {
			return err
		}
	}
	return nil
}

// winSkillPath reports whether a normalised Windows path names the project's
// skills dir. Backslashes fold to slashes and case is ignored, as the
// filesystem does; a bare SKILL.md under a skills/ component counts too.
func winSkillPath(p string) bool {
	f := strings.ToLower(strings.ReplaceAll(strings.Trim(p, `"'`), `\`, "/"))
	if strings.Contains(f, ".moca/skills") {
		return true
	}
	return strings.HasSuffix(f, "skill.md") && strings.Contains(f, "skills/")
}

func (s *Shell) checkWindows(command string) ([]string, []string, []string, error) {
	// Auto mode asks PowerShell's own parser first: it knows the quoting, the
	// parameter binding and the redirections the word model below guesses at.
	// Any failure — no interpreter, a broken sidecar, a script it could not parse
	// — falls through to the word model, never to an allow.
	if s.auto {
		parse := s.winParse
		if parse == nil {
			parse = winParse
		}
		if parsed, err := parse(command); err == nil {
			return s.checkParsed(parsed)
		}
	}
	var v verdictAcc
	var st cmdState
	nonLit := "$`\"'(){}@%"
	if s.auto {
		nonLit += winAutoNonLit
	}
	classifyWords := func(ws []Word) error {
		if err := s.checkWinSkillArgs(ws); err != nil {
			return err
		}
		if err := s.checkTeePlan(ws, st.cwdUnknown); err != nil {
			return err
		}
		asked := len(v.need) + len(v.every) + len(v.unsure)
		if err := s.classify(ws, &v, st); err != nil {
			return err
		}
		// Auto mode carries state across segments like the Unix walk: a cd
		// makes every later relative path unplaceable, and anything the
		// table did not clear (it may define a function or an alias, set a
		// variable, dot-source a script) taints what follows.
		if winCd[ws[0].Text] {
			st.cwdUnknown, st.tainted = true, true
		}
		if len(v.need)+len(v.every)+len(v.unsure) > asked || winDefines[ws[0].Text] {
			st.tainted = true
		}
		return nil
	}
	classify := func(fields []string) ([]Word, error) {
		ws := make([]Word, len(fields))
		for i, f := range fields {
			// A word that is one quoted string is literal (winQuoted): its quotes
			// stay in Text so a quoted `-Path` is not read as a parameter, while
			// winPathCheck and textForms see the value between them.
			ws[i] = Word{Text: f, Literal: i == 0 || !strings.ContainsAny(f, nonLit) || winQuoted(f)}
		}
		ws[0].Text = winName(fields[0])
		return ws, classifyWords(ws)
	}
	for _, seg := range winSplit.Split(winCommentFree(command), -1) {
		fields := strings.Fields(seg)
		if len(fields) == 0 || winBlockOnly(fields) {
			continue
		}
		if s.auto && strings.ContainsAny(seg, "<>") {
			// No redirect model on Windows: a segment that redirects is
			// never cleared by the table (builtins included), and it
			// taints what follows.
			v.add(&v.unsure, winName(fields[0]))
			st.tainted = true
		}
		if s.planDir != "" || s.skillDir != "" {
			for _, rt := range winExtractRedirectTargets(winFields(seg), nonLit) {
				if psNullTarget(rt.Text) {
					continue // `> $null` discards output, like /dev/null
				}
				if !rt.Literal {
					if s.planDir != "" {
						return nil, nil, nil, fmt.Errorf("non-literal redirect target %q refused", rt.Text)
					}
					return nil, nil, nil, fmt.Errorf("non-literal redirect target %q refused: cannot tell whether it writes a skill file", rt.Text)
				}
				target := strings.TrimSpace(strings.Trim(rt.Text, `"'`))
				if s.skillDir != "" && winSkillPath(target) {
					return nil, nil, nil, errSkillWrite
				}
				if s.planDir != "" {
					norm := strings.ReplaceAll(target, `\`, "/")
					if err := s.checkTargetText(norm, st.cwdUnknown); err != nil {
						return nil, nil, nil, err
					}
				}
			}
		}
		ws, err := classify(fields)
		if err != nil {
			return nil, nil, nil, err
		}
		if err := s.unwrapWinRTK(ws, classifyWords); err != nil {
			return nil, nil, nil, err
		}
	}
	return v.need, v.every, v.unsure, nil
}

// psExecDynamicKind reports AST element kinds that execute code directly inside
// a command argument (scriptblock, subexpression, array subexpression, member
// invocation).
func psExecDynamicKind(kind string) bool {
	switch kind {
	case "ScriptBlockExpressionAst", "SubExpressionAst", "ArrayExpressionAst", "InvokeMemberExpressionAst":
		return true
	}
	return false
}

// checkParsed judges a script that PowerShell parsed for us, with the same table,
// rules and state machine as the word model: the difference is that every command
// arrives with its parameters and values separated, and every file redirection is
// listed rather than guessed at from a `<`/`>` in the text.
func (s *Shell) checkParsed(ps parsedScript) ([]string, []string, []string, error) {
	var v verdictAcc
	var st cmdState
	if ps.Assign {
		st.tainted = true
	}
	if ps.Exec || (len(ps.Cmds) == 0 && ps.Dynamic) {
		v.add(&v.every, "powershell")
		st.tainted = true
	}
	classifyParsed := func(ws []Word) error {
		if err := s.checkWinSkillArgs(ws); err != nil {
			return err
		}
		if err := s.checkTeePlan(ws, st.cwdUnknown); err != nil {
			return err
		}
		asked := len(v.need) + len(v.every) + len(v.unsure)
		if err := s.classify(ws, &v, st); err != nil {
			return err
		}
		// Same state machine as the text path: a cd invalidates every relative
		// path after it, and anything that was not cleared — or that defines a
		// name — taints what follows.
		if winCd[ws[0].Text] {
			st.cwdUnknown, st.tainted = true, true
		}
		if len(v.need)+len(v.every)+len(v.unsure) > asked || winDefines[ws[0].Text] {
			st.tainted = true
		}
		return nil
	}
	for _, c := range ps.Cmds {
		ws := psWords(c)
		if c.Op == "&" || c.Op == "." {
			v.add(&v.every, c.Op)
			st.tainted = true
		}
		if !ws[0].Literal {
			// `& $cmd`: neither the command nor its arguments are knowable.
			v.add(&v.every, ws[0].Text)
			st.tainted = true
			continue
		}
		for _, a := range c.Args {
			if psExecDynamicKind(a.Dynamic) {
				v.add(&v.every, ws[0].Text)
				st.tainted = true
				break
			}
		}
		if err := classifyParsed(ws); err != nil {
			return nil, nil, nil, err
		}
		if err := s.unwrapWinRTK(ws, classifyParsed); err != nil {
			return nil, nil, nil, err
		}
	}
	// Redirections are writes. They are confined exactly like the Unix ones
	// (checkTargetText: the jail, `..`, a cd, and the plan zone) because the
	// analyser can see them at all only since the parse.
	for _, w := range ps.Writes {
		if (w.Literal == nil || !*w.Literal) && psNullTarget(w.Target) {
			continue // `> $null` discards output, like /dev/null
		}
		if (w.Literal != nil && !*w.Literal) || (w.Literal == nil && !psPlainRedirectTarget(w.Target)) {
			return nil, nil, nil, fmt.Errorf("non-literal redirect target %q refused", w.Target)
		}
		target := strings.TrimSpace(strings.Trim(w.Target, `"'`))
		if target == "" {
			return nil, nil, nil, fmt.Errorf("empty redirect target refused")
		}
		norm := strings.ReplaceAll(target, `\`, "/")
		if s.skillDir != "" && (winSkillPath(target) || s.skillTarget(norm)) {
			return nil, nil, nil, errSkillWrite
		}
		if err := s.checkTargetText(norm, st.cwdUnknown); err != nil {
			return nil, nil, nil, err
		}
		if s.auto && s.gitTarget(norm) {
			label := "redirect"
			if len(ps.Cmds) > 0 && ps.Cmds[0].Name != "" {
				label = winName(ps.Cmds[0].Name)
			}
			v.add(&v.every, label)
		}
	}
	return v.need, v.every, v.unsure, nil
}

// psWords turns a parsed command into the word slice the table takes: the name, then
// each parameter and its value (or the value alone), with an unknowable element left
// non-literal. PowerShell expands wildcards (`*?[]`) on -Path even when quoted, so
// values containing wildcard characters stay non-literal (preserving Text for
// relGlobOK/globsWithinRoot) unless bound to -LiteralPath/-lp. Constant arrays
// following a parameter repeat the parameter before each element so every element
// inherits the parameter's exact operand role.
func psWords(c psCmd) []Word {
	name := winName(c.Name)
	ws := make([]Word, 0, len(c.Args)+1)
	ws = append(ws, Word{Text: name, Literal: psPlainName(name)})
	wordFor := func(val string, literalPath bool) Word {
		lit := literalPath || !strings.ContainsAny(val, "*?[]")
		return Word{Text: val, Literal: lit}
	}
	isLitParam := func(p string) bool {
		return strings.EqualFold(p, "literalpath") || strings.EqualFold(p, "lp")
	}
	prevParam := ""
	for _, a := range c.Args {
		if a.Param != "" {
			lp := isLitParam(a.Param)
			pword := "-" + strings.ToLower(a.Param)
			ws = append(ws, Word{Text: pword, Literal: true})
			if a.Dynamic != "" {
				ws = append(ws, Word{Text: "", Literal: false})
				prevParam = ""
			} else if a.Value != nil {
				ws = append(ws, wordFor(*a.Value, lp))
				prevParam = ""
			} else {
				prevParam = pword
			}
			continue
		}
		if len(a.Arr) > 0 {
			lp := prevParam != "" && isLitParam(strings.TrimPrefix(prevParam, "-"))
			for idx, el := range a.Arr {
				if idx > 0 && prevParam != "" {
					ws = append(ws, Word{Text: prevParam, Literal: true})
				}
				if el.Value != nil {
					ws = append(ws, wordFor(*el.Value, lp))
				} else {
					ws = append(ws, Word{Text: "", Literal: false})
				}
			}
			prevParam = ""
			continue
		}
		lp := prevParam != "" && isLitParam(strings.TrimPrefix(prevParam, "-"))
		prevParam = ""
		if a.Dynamic != "" {
			ws = append(ws, Word{Text: "", Literal: false})
			continue
		}
		if a.Value != nil {
			ws = append(ws, wordFor(*a.Value, lp))
			continue
		}
		ws = append(ws, Word{Text: "", Literal: false})
	}
	return ws
}

// psPlainName reports a command name the parse resolved to a bare word: anything
// carrying an expansion is a name nobody can look up in the table.
func psPlainName(name string) bool {
	if name == "" {
		return false
	}
	return !strings.ContainsAny(name, "$`(){}@%")
}

// winName normalizes a best-effort token: lowercase, surrounding quotes
// trimmed, `.exe` stripped.
func winName(tok string) string {
	return strings.TrimSuffix(strings.Trim(strings.ToLower(tok), `'"`), ".exe")
}

// winQuoted reports a word PowerShell passes through unchanged: the whole word
// is one quoted string, so the quotes are its delimiters and its value is the
// text between them. SINGLE quotes never evaluate anything in PowerShell (the
// only escape is a doubled ”, which is rejected here as an interior quote), so
// `'$(rm x)'` and `'{"a":1}'` are data. DOUBLE quotes interpolate, so the word
// stays non-literal when it holds `$` or a backtick — the two things a
// double-quoted string resolves.
//
// Treating these as literal is what stops a quoted write target from dodging the
// path checks (`'..\x'`) and a quoted path from dodging the skills guard
// (`Set-Content '.moca/skills/x/SKILL.md'`), which the word model previously
// read as "unknowable" and handed to the classifier.
func winQuoted(f string) bool {
	if len(f) < 2 {
		return false
	}
	q := f[0]
	if q != '\'' && q != '"' || f[len(f)-1] != q {
		return false
	}
	inner := f[1 : len(f)-1]
	if strings.ContainsRune(inner, rune(q)) {
		return false
	}
	if q == '\'' {
		return true
	}
	return !strings.ContainsAny(inner, "$`")
}

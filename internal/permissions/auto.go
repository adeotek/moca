package permissions

import (
	"os"
	"path/filepath"
	"strings"
)

// Auto mode (task 5): a deterministic risk table decides what runs without
// asking. It runs after hard-deny/refused and after the layered rules — an
// explicit rule always decides first. Anything the table cannot judge as
// clearly read-only, clearly confined or clearly dangerous is "unsure" and
// goes to the classifier. The table never widens beyond its rows: a
// path-qualified or case-variant head, a non-literal word, or a tool
// missing from the table is never allowed.

// autoVerdict is the table's answer for one command. The zero value is
// autoUnsure, so a missed branch fails toward the classifier.
type autoVerdict int

const (
	autoUnsure autoVerdict = iota
	autoAllow
	autoAsk // every time, never learnable
)

// and combines two verdicts: ask beats unsure beats allow.
func (a autoVerdict) and(b autoVerdict) autoVerdict {
	switch {
	case a == autoAsk || b == autoAsk:
		return autoAsk
	case a == autoUnsure || b == autoUnsure:
		return autoUnsure
	}
	return autoAllow
}

// pathClass is where a literal path operand lands.
type pathClass int

const (
	pathOut  pathClass = iota // outside the confinement, an ancestor of the workdir, unresolvable, or relative after a cd
	pathOK                    // strictly inside the workdir or a writable temp root
	pathRoot                  // exactly the workdir or a writable root (never an ancestor: that is pathOut)
	pathGit                   // any path with a .git component, before or after resolution
)

// pathFunc classifies a literal path for a read (write=false) or a write.
type pathFunc func(p string, write bool) pathClass

// readOK: a read may touch anything confined, .git and the roots included.
func readOK(c pathClass) bool { return c != pathOut }

// alwaysAskNames: remote access, process/system control and system package
// managers. Every invocation asks.
var alwaysAskNames = map[string]bool{
	"ssh": true, "scp": true, "rsync": true, "sftp": true, "nc": true, "ncat": true, "socat": true,
	"kill": true, "pkill": true, "killall": true, "systemctl": true, "crontab": true,
	"brew": true, "dnf": true, "yum": true,
	// additions beyond the brief's table (stricter only: they never allow)
	"netcat": true, "telnet": true, "ftp": true,
	"shutdown": true, "reboot": true, "halt": true, "poweroff": true, "service": true, "launchctl": true,
	"pacman": true, "zypper": true, "snap": true, "flatpak": true,
	// fetch-and-run: download a package and execute it
	"npx": true, "bunx": true, "uvx": true,
}

// readOnlyCmds: tools that only read (their writing/executing options are
// handled in readOnlyVerdict).
var readOnlyCmds = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "grep": true, "rg": true,
	"sort": true, "uniq": true, "diff": true, "which": true, "jq": true, "stat": true, "file": true,
	"tree": true, "du": true, "df": true, "basename": true, "dirname": true, "realpath": true,
	"date": true, "find": true,
	// binary inspection: `read` refuses binaries, so these are the path the
	// prompt names for them (xxd's reverse mode is guarded in readOnlyVerdict).
	"xxd": true, "od": true, "hexdump": true,
}

// confinedCmds: mutators allowed when every operand is literal and confined.
// A guarded operand that is the workdir or a writable root itself asks
// every time; an operand with a .git component asks for all of them.
var confinedCmds = map[string]rootGuard{
	"rm": guardAll, "rmdir": guardAll, "chmod": guardAll, "mv": guardSources,
	"cp": guardNone, "ln": guardNone, "mkdir": guardNone, "touch": guardNone,
}

type rootGuard int

const (
	guardNone rootGuard = iota
	guardAll
	guardSources // every operand but the destination (mv)
)

// autoClassify judges one command (ws[0] is the command name) against the
// risk table. conf classifies literal path operands; it already accounts for
// a cd earlier in the command (relative paths are then pathOut).
func autoClassify(ws []Word, conf pathFunc) autoVerdict {
	head := ws[0].Text
	lower := strings.ToLower(filepath.Base(head))
	v := toolVerdict(ws, lower, conf)
	if v == autoAllow && (head != lower || anyUnplaceable(ws[1:])) {
		// Only the bare, exact-case name is the table's tool: `./ls` is
		// whatever the agent wrote there, and a word whose value is unknowable
		// has nothing to place.
		v = autoUnsure
	}
	return v
}

// anyUnplaceable reports a word the table cannot place: a non-literal word that
// is not a relative glob. A relative glob cannot leave the workdir — escaping
// needs `..`, a drive, a provider or a root, each of which relGlob refuses — so
// `grep x *.go` is as placeable as `grep x go.mod`, while `grep x ../*.go` is
// not.
func anyUnplaceable(ws []Word) bool {
	for _, w := range ws {
		if !w.Literal && !relGlob(w.Text) {
			return true
		}
	}
	return false
}

// relGlob reports a word that is a relative wildcard pattern: at least one `*`
// or `?`, and nothing that could anchor it outside the workdir (a root, a
// drive or provider colon, `..`, `~`, a variable `$`, a subexpression, a
// Windows `%var%`, backtick escape, or a bracket expression where Bash and Go
// filepath.Match disagree). The shell expands it against the cwd, so the set it
// can name is enclosed by the same rule that makes a literal relative path
// readable.
func relGlob(s string) bool {
	s = strings.Trim(s, `"'`)
	if s == "" || strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return false
	}
	if strings.ContainsAny(s, ":~$`%{}()@") || !bracketSafe(s) {
		return false
	}
	if !strings.ContainsAny(s, "*?[") {
		return false
	}
	for _, c := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '\\' }) {
		if c == ".." || (c != "" && strings.TrimRight(c, ". ") != c) {
			return false
		}
	}
	return true
}

// bracketSafe accepts only plain ASCII bracket classes whose meaning matches
// between Bash and Go filepath.Match. Bash's negation `[!...]`, POSIX classes
// `[[:...:]]`, collating/equivalence classes and `^` negation differ from Go's
// matcher; a mismatch would let globMatchesWithinRoot see no match for a word
// Bash expands to an outside symlink. Anything not provably shared fails closed.
func bracketSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '[' {
			continue
		}
		j := strings.IndexByte(s[i+1:], ']')
		if j < 0 {
			return false
		}
		body := s[i+1 : i+1+j]
		if body == "" {
			return false
		}
		for k := 0; k < len(body); k++ {
			c := body[k]
			if c == '-' {
				if k == 0 || k == len(body)-1 {
					return false
				}
				continue
			}
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_') {
				return false
			}
		}
		i += j + 1
	}
	return true
}

// relGlobOK reports whether s is a relative wildcard pattern whose static
// directory prefix before the first glob component resolves inside the
// confinement for reading. A symlinked prefix pointing outside (e.g.
// `/work/sub -> /etc` with `cat sub/passw?`) fails closed.
func relGlobOK(s string, conf pathFunc) bool {
	if !relGlob(s) {
		return false
	}
	trimmed := strings.Trim(s, `"'`)
	comps := strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' })
	var static []string
	for _, c := range comps {
		if strings.ContainsAny(c, "*?[") {
			break
		}
		static = append(static, c)
	}
	prefix := "."
	if len(static) > 0 {
		prefix = strings.Join(static, "/")
	}
	return readOK(conf(prefix, false))
}

// globsWithinRoot reports whether every relative wildcard word in ws expands
// only to paths that still resolve inside the jail. relGlobOK checks the static
// prefix, but a glob component can match a symlink that points outside the
// workdir: expansion here is against the workdir root (a relative glob after a
// cd is never placed by pathCheck), and every match — including intermediate
// matched directories — resolves through the jail. On case-folding platforms,
// matching folds component case so `ESC?PE\secret` catches `escape`.
func (s *Shell) globsWithinRoot(ws []Word) bool {
	root := s.jail.Root()
	fold := caseFolds(s.goos)
	for _, w := range ws {
		if w.Literal || !relGlob(w.Text) {
			continue
		}
		p := strings.Trim(w.Text, `"'`)
		if s.goos == "windows" {
			p = strings.ReplaceAll(p, `\`, "/")
		}
		if !s.globMatchesWithinRoot(root, p, fold) {
			return false
		}
	}
	return true
}

func (s *Shell) globMatchesWithinRoot(root, pat string, fold bool) bool {
	const maxMatches = 10000
	rawComps := strings.FieldsFunc(pat, func(r rune) bool { return r == '/' })
	comps := make([]string, 0, len(rawComps))
	for _, c := range rawComps {
		if c != "" && c != "." {
			comps = append(comps, c)
		}
	}
	cur := []string{root}
	for idx, comp := range comps {
		final := idx == len(comps)-1
		var next []string
		isWild := strings.ContainsAny(comp, "*?[")
		lowComp := strings.ToLower(comp)
		for _, dir := range cur {
			if !isWild && !fold {
				cand := filepath.Join(dir, comp)
				if _, err := os.Lstat(cand); err == nil {
					if final {
						if _, err := s.jail.Resolve(cand, false); err != nil {
							return false
						}
					}
					next = append(next, cand)
				}
				continue
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				name := e.Name()
				var matched bool
				var merr error
				if !isWild {
					matched = strings.EqualFold(name, comp)
				} else if fold {
					matched, merr = filepath.Match(lowComp, strings.ToLower(name))
				} else {
					matched, merr = filepath.Match(comp, name)
				}
				if merr != nil {
					return false
				}
				if !matched {
					continue
				}
				cand := filepath.Join(dir, name)
				if final {
					if _, err := s.jail.Resolve(cand, false); err != nil {
						return false
					}
				}
				next = append(next, cand)
				if len(next) > maxMatches {
					return false
				}
			}
		}
		cur = next
		if len(cur) == 0 {
			break
		}
	}
	return true
}

// makeFilesWithinWorkdir verifies that every makefile (-f/--file/--makefile),
// working directory (-C/--directory), and include dir (-I/--include-dir) passed
// to `make` resolves strictly inside the workdir root (never a writable temp
// root like /tmp or an external read-only root).
func (s *Shell) makeFilesWithinWorkdir(ws []Word, cwdUnknown bool) bool {
	inWorkdir := func(p string) bool {
		if p == "" || innerDotDot(p) {
			return false
		}
		if cwdUnknown && !filepath.IsAbs(p) && p != "~" && !strings.HasPrefix(p, "~/") {
			return false
		}
		res, err := s.jail.Resolve(p, true)
		if err != nil {
			return false
		}
		return within(s.jail.Root(), res)
	}
	afterDash := false
	for i := 1; i < len(ws); i++ {
		w := ws[i]
		if !w.Literal {
			return false
		}
		t := w.Text
		if !afterDash && t == "--" {
			afterDash = true
			continue
		}
		if !afterDash && strings.HasPrefix(t, "--") {
			name, val, eq := strings.Cut(t, "=")
			if longIs(name, "--file") || longIs(name, "--makefile") || longIs(name, "--directory") || longIs(name, "--include-dir") {
				if eq {
					if !inWorkdir(val) {
						return false
					}
				} else if i+1 < len(ws) {
					i++
					if !ws[i].Literal || !inWorkdir(ws[i].Text) {
						return false
					}
				}
			}
			continue
		}
		if !afterDash && strings.HasPrefix(t, "-") && len(t) > 1 {
			cluster := t[1:]
			for k := 0; k < len(cluster); k++ {
				c, rest := cluster[k], cluster[k+1:]
				switch c {
				case 'f', 'C', 'I':
					if rest != "" {
						if !inWorkdir(rest) {
							return false
						}
					} else if i+1 < len(ws) {
						i++
						if !ws[i].Literal || !inWorkdir(ws[i].Text) {
							return false
						}
					}
					k = len(cluster)
				case 'E', 'o', 'W':
					if rest == "" && i+1 < len(ws) {
						i++
					}
					k = len(cluster)
				}
			}
		}
	}
	return true
}

func makeVerdict(ws []Word, conf pathFunc) autoVerdict {
	v := autoAllow
	afterDash := false
	for i := 1; i < len(ws); i++ {
		w := ws[i]
		t := w.Text
		if !w.Literal {
			v = v.and(autoUnsure)
			continue
		}
		switch {
		case !afterDash && t == "--":
			afterDash = true
			continue
		case !afterDash && strings.HasPrefix(t, "--"):
			name, val, eq := strings.Cut(t, "=")
			switch {
			case longIs(name, "--file") || longIs(name, "--makefile"):
				var f Word
				if eq {
					f = Word{Text: val, Literal: true}
				} else if i+1 < len(ws) {
					i++
					f = ws[i]
				}
				if !f.Literal || f.Text == "-" {
					return autoAsk
				}
				if !readOK(conf(f.Text, false)) {
					v = v.and(autoUnsure)
				}
			case longIs(name, "--eval"):
				v = v.and(autoUnsure)
				if !eq && i+1 < len(ws) {
					i++
				}
			case longIs(name, "--directory"):
				var d Word
				if eq {
					d = Word{Text: val, Literal: true}
				} else if i+1 < len(ws) {
					i++
					d = ws[i]
				}
				if !d.Literal || d.Text == "" || !readOK(conf(d.Text, false)) {
					v = v.and(autoUnsure)
				}
			case longIn(name, makeArgLong):
				if eq {
					if val == "" || !readOK(conf(val, false)) {
						v = v.and(autoUnsure)
					}
				} else if i+1 < len(ws) {
					i++
					if !ws[i].Literal || !readOK(conf(ws[i].Text, false)) {
						v = v.and(autoUnsure)
					}
				}
			}
		case !afterDash && strings.HasPrefix(t, "-") && len(t) > 1:
			cluster := t[1:]
			for k := 0; k < len(cluster); k++ {
				c, rest := cluster[k], cluster[k+1:]
				switch c {
				case 'f':
					var f Word
					if rest != "" {
						f = Word{Text: rest, Literal: true}
					} else if i+1 < len(ws) {
						i++
						f = ws[i]
					}
					if !f.Literal || f.Text == "-" {
						return autoAsk
					}
					if !readOK(conf(f.Text, false)) {
						v = v.and(autoUnsure)
					}
					k = len(cluster)
				case 'E':
					v = v.and(autoUnsure)
					if rest == "" && i+1 < len(ws) {
						i++
					}
					k = len(cluster)
				case 'C':
					var d Word
					if rest != "" {
						d = Word{Text: rest, Literal: true}
					} else if i+1 < len(ws) {
						i++
						d = ws[i]
					}
					if !d.Literal || d.Text == "" || !readOK(conf(d.Text, false)) {
						v = v.and(autoUnsure)
					}
					k = len(cluster)
				case 'I', 'o', 'W':
					if rest != "" {
						if !readOK(conf(rest, false)) {
							v = v.and(autoUnsure)
						}
					} else if i+1 < len(ws) {
						i++
						if !ws[i].Literal || !readOK(conf(ws[i].Text, false)) {
							v = v.and(autoUnsure)
						}
					}
					k = len(cluster)
				}
			}
		case strings.Contains(t, "="):
			name, val, _ := strings.Cut(t, "=")
			op := name
			name = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(name), ":+?!"))
			if strings.Contains(op, "!") || makeCodeVars[name] || strings.Contains(val, "$(") || strings.Contains(val, "${") {
				return autoAsk
			}
			if !plainMakeValue(val, false) {
				v = v.and(autoUnsure)
			}
		}
	}
	return v.and(readCheck(ws, 1, conf))
}

func toolVerdict(ws []Word, lower string, conf pathFunc) autoVerdict {
	switch {
	case isInterpreter(lower):
		return interpVerdict(ws, lower, conf)
	case alwaysAskNames[lower] || strings.HasPrefix(lower, "apt"):
		return autoAsk
	case lower == "pipx" && askIfAnyWord(ws, "run") == autoAsk:
		return autoAsk // fetch-and-run
	case strings.HasPrefix(lower, "pip"):
		return pipVerdict(ws, 1, conf)
	}
	switch lower {
	case "git":
		return gitVerdict(ws, conf)
	case "curl":
		return curlVerdict(ws, conf)
	case "wget":
		return wgetVerdict(ws, conf)
	case "sed":
		return sedVerdict(ws, conf)
	case "tar":
		return tarVerdict(ws, conf)
	case "unzip":
		return unzipVerdict(ws, conf)
	case "go":
		return goVerdict(ws, conf)
	case "make":
		return makeVerdict(ws, conf)
	case "pytest", "py.test":
		return buildWithWrites(ws, 1, conf, "", []string{"--basetemp", "--junitxml", "--junit-xml", "--result-log", "--report-log"})
	case "cargo":
		return cargoVerdict(ws, conf)
	case "mise":
		if len(ws) > 1 && ws[1].Text == "run" {
			return readCheck(ws, 2, conf)
		}
		return autoUnsure
	case "npm", "yarn", "pnpm":
		return npmVerdict(ws, lower, conf)
	case "docker", "podman":
		return askIfAnyWord(ws, "run", "push")
	case "kubectl":
		return askIfAnyWord(ws, "apply", "delete")
	case "terraform", "tofu":
		return askIfAnyWord(ws, "apply", "destroy")
	case "rtk":
		return rtkVerdict(ws, conf)
	case "tee":
		// Addition beyond the brief's table: the Unix walk already refuses
		// a tee target outside the confinement (as a redirect), Windows has
		// no such walk — so the table places targets itself; .git asks.
		_, args := splitArgs(ws, 1)
		for _, a := range args {
			if !a.Literal {
				return autoAsk // a value the table cannot place asks (on Unix the walk refuses it)
			}
			if c := conf(a.Text, true); c == pathGit || c == pathOut {
				return autoAsk
			}
		}
		return autoAllow
	case "chmod":
		if shortFlag(ws, 1, 'R') || hasOpt(ws, 1, "", "--recursive") {
			return autoAsk
		}
	}
	if g, ok := confinedCmds[lower]; ok {
		if _, ok := specMutators[lower]; !ok {
			return mutatorVerdict(ws, 1, conf, g, false) // positional-only (rm, rmdir, chmod)
		}
		v, p, paths := specMutatorVerdict(ws, lower, conf, g)
		recursive := p.has("-r", "-R", "-a", "--recursive", "--archive")
		if v == autoAllow && (lower == "mv" || (lower == "cp" && recursive)) && anyRoot(paths, conf) {
			// A tree merged into the workdir root may carry a .git (`cp -r
			// evil/. .`): the classifier judges it.
			return autoUnsure
		}
		return v
	}
	if readOnlyCmds[lower] {
		return readOnlyVerdict(ws, lower, conf)
	}
	return autoUnsure
}

// askIfAnyWord asks when any literal word is one of names (the risky
// subcommands of tools with no allow form): over-matching only turns an
// unsure into an ask.
func askIfAnyWord(ws []Word, names ...string) autoVerdict {
	for _, w := range ws[1:] {
		for _, n := range names {
			if w.Text == n {
				return autoAsk
			}
		}
	}
	return autoUnsure
}

// readOnlyVerdict: the read-only tools, minus their writing or executing
// options.
func readOnlyVerdict(ws []Word, lower string, conf pathFunc) autoVerdict {
	v := autoAllow
	switch lower {
	case "find":
		for _, w := range ws[1:] {
			switch t := w.Text; {
			case t == "-exec" || t == "-execdir" || t == "-ok" || t == "-okdir" || t == "-delete" ||
				t == "-fls" || strings.HasPrefix(t, "-fprint"):
				return autoAsk
			}
		}
	case "rg":
		// --pre and --hostname-bin run a program; --pre-glob only filters.
		if hasOpt(ws, 1, "", "--pre", "--hostname-bin") {
			return autoAsk
		}
	case "sort":
		if hasOpt(ws, 1, "", "--compress-program") {
			return autoAsk
		}
		v = writeTargets(optValues(ws, 1, "o", []string{"--output"}), conf, false).
			and(writeTargets(optValues(ws, 1, "T", []string{"--temporary-directory"}), conf, true))
	case "tree":
		if shortFlag(ws, 1, 'R') {
			return autoUnsure
		}
		v = writeTargets(optValues(ws, 1, "o", nil), conf, false)
	case "uniq":
		_, args := splitArgs(ws, 1)
		if len(args) > 1 {
			v = writeTargets(args[1:], conf, false)
		}
	case "date":
		if shortFlag(ws, 1, 's') || hasOpt(ws, 1, "", "--set") {
			return autoAsk
		}
	case "file":
		if shortFlag(ws, 1, 'C') || hasOpt(ws, 1, "", "--compile") {
			return autoUnsure
		}
	case "xxd":
		// -r (reverse) writes a file from the dump; plain xxd only reads.
		if shortFlag(ws, 1, 'r') || hasOpt(ws, 1, "", "--revert") {
			return autoAsk
		}
		// `xxd [opts] infile outfile` writes outfile: the second operand is a
		// write target, judged like uniq's (a third is a usage error; checking
		// it too only adds checks).
		if ops := xxdOperands(ws); len(ops) > 1 {
			v = writeTargets(ops[1:], conf, false)
		}
	}
	return v.and(readCheck(ws, 1, conf))
}

// xxdValueLong are the long spellings of xxd's value options; xxd matches
// them by prefix (`-group` is -groupsize), so they are prefixes here too.
var xxdValueLong = []string{"-cols", "-group", "-len", "-name", "-offset", "-seek", "-skip"}

// xxdOperands returns xxd's operands, `[infile [outfile]]`, under xxd's own
// parser rather than getopt's: options come first and end at the first
// operand (no permutation), `--x` reads as `-x`, `--` ends them, and a value
// option given bare (`-c 16`, `-len 64`) consumes the next word while an
// attached one (`-c16`) does not. Treating `16` as an operand would make it
// the infile and the real infile the outfile — an every-time ask for a plain
// read outside the workdir. A non-literal word ends the options; readCheck
// judges it.
func xxdOperands(ws []Word) []Word {
	i := 1
	for ; i < len(ws); i++ {
		t := ws[i].Text
		if !ws[i].Literal || t == "-" || !strings.HasPrefix(t, "-") {
			break
		}
		if t == "--" {
			i++
			break
		}
		if strings.HasPrefix(t, "--") {
			t = t[1:]
		}
		takesValue := len(t) == 2 && strings.IndexByte("cglnosR", t[1]) >= 0
		for _, p := range xxdValueLong {
			takesValue = takesValue || strings.HasPrefix(t, p)
		}
		if takesValue {
			i++
		}
	}
	if i >= len(ws) {
		return nil
	}
	return ws[i:]
}

// rtkVerdict: rtk's own read-only subcommands get the read check on their
// operands; for the runner and tool forms the wrapped command is classified
// on its own by unwrap, so rtk itself adds nothing (addition beyond the
// brief's table, see the task report).
func rtkVerdict(ws []Word, conf pathFunc) autoVerdict {
	i := 1
	for i < len(ws) && strings.HasPrefix(ws[i].Text, "-") {
		i++
	}
	if i < len(ws) && rtkSelf[strings.ToLower(ws[i].Text)] {
		return readCheck(ws, i+1, conf)
	}
	return autoAllow
}

// anyRoot reports whether a literal path is the workdir or a writable root
// itself.
func anyRoot(paths []Word, conf pathFunc) bool {
	for _, a := range paths {
		if a.Literal && conf(a.Text, true) == pathRoot {
			return true
		}
	}
	return false
}

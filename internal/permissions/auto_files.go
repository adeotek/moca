package permissions

import (
	"slices"
	"strings"
)

// Auto risk table: sed programs and archive extraction. Every parser fails
// toward unsure (cannot place a word) or ask (a risky form is present); none
// of them can turn an unknown form into an allow.

func sedVerdict(ws []Word, conf pathFunc) autoVerdict {
	inPlace, bareInPlace, fromOpt := false, false, false
	var scripts []string
	var pos []Word // positionals in order; getopt permutes them after the options
	dd := false
	for i := 1; i < len(ws); i++ {
		w := ws[i]
		t := w.Text
		if !w.Literal {
			return autoUnsure // cannot tell a script from a file
		}
		switch {
		case dd || t == "-" || !strings.HasPrefix(t, "-"):
			pos = append(pos, w)
		case t == "--":
			dd = true
		case strings.HasPrefix(t, "--"):
			name, val, eq := strings.Cut(t, "=")
			switch {
			case longIs(name, "--in-place"):
				inPlace = true
				if strings.Contains(val, "/") {
					return autoAsk // a backup written elsewhere (GNU `*` with a directory)
				}
			case longIs(name, "--expression"):
				fromOpt = true
				if !eq {
					if i+1 >= len(ws) || !ws[i+1].Literal {
						return autoUnsure
					}
					i++
					val = ws[i].Text
				}
				scripts = append(scripts, val)
			case name == "--line-length":
				if !eq {
					i++
				}
			case name == "--quiet" || name == "--silent" || name == "--regexp-extended" || name == "--separate" ||
				name == "--null-data" || name == "--unbuffered" || name == "--posix" || name == "--debug" ||
				name == "--sandbox" || name == "--follow-symlinks" || name == "--binary":
			default:
				return autoUnsure // --file and anything unknown
			}
		default:
			for k := 1; k < len(t); k++ {
				switch ch := t[k]; ch {
				case 'n', 'E', 'r', 's', 'z', 'u', 'b':
					continue
				case 'i':
					inPlace = true
					if strings.Contains(t[k+1:], "/") {
						return autoAsk
					}
					if t[k+1:] == "" {
						bareInPlace = true
					}
				case 'e':
					fromOpt = true
					s := t[k+1:]
					if s == "" {
						if i+1 >= len(ws) || !ws[i+1].Literal {
							return autoUnsure
						}
						i++
						s = ws[i].Text
					}
					scripts = append(scripts, s)
				case 'l':
					if k+1 == len(t) {
						i++
					}
				default:
					return autoUnsure // -f (script file) and unknown flags
				}
				break
			}
		}
	}
	files := pos
	if !fromOpt { // without -e/--expression the first positional is the script
		if len(pos) == 0 {
			return autoUnsure
		}
		scripts, files = []string{pos[0].Text}, pos[1:]
	}
	v := autoAllow
	for _, s := range scripts {
		v = v.and(sedScript(s))
	}
	// BSD/macOS `sed -i` takes the backup extension as a separate positional
	// (`sed -i '' 'w /outside' file` or `sed -i .bak 'w /outside' file`),
	// shifting the real script to pos[1]. Evaluate the BSD parse as well and
	// combine both verdicts so neither GNU nor BSD sed can slip past.
	if bareInPlace && !fromOpt && (len(pos) >= 3 || (len(pos) == 2 && pos[0].Text == "")) {
		if strings.Contains(pos[0].Text, "/") {
			v = v.and(autoAsk)
		}
		v = v.and(sedScript(pos[1].Text))
		if len(pos) < 3 {
			v = v.and(autoUnsure)
		} else {
			v = v.and(mutatorArgs(pos[2:], conf, guardNone, false))
		}
	}
	if v == autoAsk {
		return v
	}
	if inPlace {
		return v.and(mutatorArgs(files, conf, guardNone, false))
	}
	for _, f := range files {
		if f.Text != "-" && !readOK(conf(f.Text, false)) {
			return autoUnsure
		}
	}
	return v
}

// sedAllWriteTargets collects every file target named by a sed w/W or s///w
// command across literal script words (used by the shell skill-write guard).
func sedAllWriteTargets(args []Word) []string {
	var out []string
	afterDash := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.Literal {
			continue
		}
		t := a.Text
		if !afterDash && t == "--" {
			afterDash = true
			continue
		}
		var cand string
		switch {
		case !afterDash && strings.HasPrefix(t, "--"):
			name, val, eq := strings.Cut(t, "=")
			if longIs(name, "--expression") {
				if eq {
					cand = val
				} else if i+1 < len(args) && args[i+1].Literal {
					i++
					cand = args[i].Text
				}
			} else {
				continue
			}
		case !afterDash && t == "-e":
			if i+1 < len(args) && args[i+1].Literal {
				i++
				cand = args[i].Text
			}
		case !afterDash && strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && len(t) > 1:
			// Short-option cluster: scan letter by letter for an `e` script
			// (`-Ee'w …'`, `-ne'w …'`); `f`, `i` and `l` take a value that
			// ends the cluster (`-i.bak`, `-f script`, `-l 10`).
			cluster := t[1:]
			for k := 0; k < len(cluster); k++ {
				switch cluster[k] {
				case 'e':
					if k+1 < len(cluster) {
						cand = cluster[k+1:]
					} else if i+1 < len(args) && args[i+1].Literal {
						i++
						cand = args[i].Text
					}
					k = len(cluster)
				case 'f', 'i', 'l':
					k = len(cluster)
				}
			}
		case !afterDash && strings.HasPrefix(t, "-") && len(t) > 1:
			continue
		default:
			cand = t
		}
		if cand == "" {
			continue
		}
		_, ws := sedScriptScan(cand)
		out = append(out, ws...)
	}
	return out
}

// sedScript scans a sed program: e/w/W commands and the s///e and s///w
// flags execute or write (ask); r/R read a file and anything the scanner
// cannot follow (including a bracket expression in a regex, where GNU and
// BSD sed split delimiters differently) is unsure.
func sedScript(s string) autoVerdict {
	v, _ := sedScriptScan(s)
	return v
}

func sedScriptScan(s string) (autoVerdict, []string) {
	n := len(s)
	// skip returns the index after the closing delimiter d starting at i.
	// When a bracket expression `[` appears in a regex, GNU and BSD sed can
	// split delimiters differently, so skip returns bracket=true (caller marks
	// unsure) while still scanning past the bracket class to locate any
	// following `w`/`W`/`e` flags or commands.
	skip := func(i int, d byte, regex bool) (next int, ok, bracket bool) {
		inBracket := false
		for j := i; j < n; j++ {
			if inBracket {
				switch s[j] {
				case '\\':
					j++
				case ']':
					inBracket = false
				case '\n':
					return j, false, bracket
				}
				continue
			}
			switch {
			case s[j] == '\\':
				j++
			case s[j] == d:
				return j + 1, true, bracket
			case regex && s[j] == '[':
				bracket = true
				inBracket = true
			case s[j] == '\n':
				return j, false, bracket
			}
		}
		return n, false, bracket
	}
	toEOL := func(i int) int {
		for i < n && s[i] != '\n' {
			if s[i] == '\\' {
				i++
			}
			i++
		}
		return i
	}
	v := autoAllow
	var writes []string
	i := 0
	for i < n {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == ';' || c == '{' || c == '}' || c == '!' ||
			(c >= '0' && c <= '9') || c == '$' || c == ',' || c == '~' || c == '+':
			i++
			continue
		case c == '/' || c == '\\':
			d := byte('/')
			if c == '\\' {
				if i+1 >= n {
					return v.and(autoUnsure), writes
				}
				i++
				d = s[i]
			}
			j, ok, bracket := skip(i+1, d, true)
			if bracket {
				v = v.and(autoUnsure)
			}
			if !ok {
				v = v.and(autoUnsure)
				i = j
				continue
			}
			i = j
			for i < n && (s[i] == 'I' || s[i] == 'M') {
				i++
			}
			continue
		}
		i++
		switch c {
		case 's', 'y':
			if i >= n || s[i] == '\n' || s[i] == '\\' {
				v = v.and(autoUnsure)
				continue
			}
			d := s[i]
			j, ok, bracket := skip(i+1, d, c == 's')
			if bracket {
				v = v.and(autoUnsure)
			}
			if !ok {
				v = v.and(autoUnsure)
				i = j
				continue
			}
			if j, ok, _ = skip(j, d, false); !ok {
				v = v.and(autoUnsure)
				i = j
				continue
			}
			for ; j < n && s[j] != ';' && s[j] != '\n' && s[j] != '}'; j++ {
				switch f := s[j]; {
				case f == 'w' || f == 'W':
					end := j + 1
					for end < n && s[end] != '\n' {
						end++
					}
					if target := strings.TrimSpace(s[j+1 : end]); target != "" {
						writes = append(writes, target)
					}
					v = v.and(autoAsk)
					j = end - 1
				case f == 'e':
					v = v.and(autoAsk)
				case c == 's' && (f == 'g' || f == 'p' || f == 'i' || f == 'I' || f == 'm' || f == 'M' ||
					(f >= '0' && f <= '9') || f == ' ' || f == '\t'):
				case f == ' ' || f == '\t':
				default:
					v = v.and(autoUnsure)
				}
			}
			i = j
		case 'w', 'W':
			end := i
			for end < n && s[end] != '\n' {
				end++
			}
			if target := strings.TrimSpace(s[i:end]); target != "" {
				writes = append(writes, target)
			}
			v = v.and(autoAsk)
			i = end
		case 'e':
			v = v.and(autoAsk)
		case 'a', 'i', 'c':
			i = toEOL(i)
		case '#':
			// GNU sed never continues # comments across newlines via '\'.
			for i < n && s[i] != '\n' {
				i++
			}
		case ':', 'b', 't', 'T':
			for i < n && s[i] != ';' && s[i] != '\n' {
				i++
			}
		case 'r', 'R':
			// r/R reads a file (unsure), and terminates at ';' or newline.
			// Keep scanning after it so a trailing `w`/`e` is never missed.
			v = v.and(autoUnsure)
			for i < n && s[i] != ';' && s[i] != '\n' {
				i++
			}
		case 'q', 'Q', 'l', 'L':
			for i < n && (s[i] == ' ' || (s[i] >= '0' && s[i] <= '9')) {
				i++
			}
		case 'p', 'd', 'D', 'n', 'N', 'g', 'G', 'h', 'H', 'x', 'P', '=', 'z', 'F':
		default:
			// Unknown command: mark unsure, skip to the next command boundary
			// so later w/W/e commands on the same or following lines still run.
			v = v.and(autoUnsure)
			for i < n && s[i] != ';' && s[i] != '\n' && s[i] != '}' {
				i++
			}
		}
	}
	return v, writes
}

// Archives.

func isLetters(t string) bool {
	if t == "" {
		return false
	}
	for _, r := range t {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

var tarAskLong = []string{"--absolute-names", "--to-command", "--use-compress-program", "--checkpoint-action",
	"--info-script", "--new-volume-script", "--rsh-command", "--rmt-command"}

// tarVerdict: only extraction is a confined mutator; -P (absolute names),
// program options and remote archives (host:file) ask; create/list are
// unsure.
func tarVerdict(ws []Word, conf pathFunc) autoVerdict {
	extract := false
	from := 1
	if len(ws) > 1 && ws[1].Literal && isLetters(ws[1].Text) {
		cl := ws[1].Text // old-style bundled options: `tar xzf a.tgz`
		if strings.ContainsAny(cl, "PIF") {
			return autoAsk
		}
		extract = strings.Contains(cl, "x")
		from = 2
	}
	opts, args := splitArgs(ws, from)
	for _, o := range opts {
		t := o.Text
		if strings.HasPrefix(t, "--") {
			name, _, _ := strings.Cut(t, "=")
			switch {
			case slices.ContainsFunc(tarAskLong, func(full string) bool { return longIs(name, full) }):
				return autoAsk
			case longIs(name, "--transform") || longIs(name, "--xform"):
				return autoUnsure
			case name == "--extract" || name == "--get":
				extract = true
			}
			continue
		}
		if strings.ContainsAny(t[1:], "PIF") {
			return autoAsk
		}
		if strings.Contains(t, "x") {
			extract = true
		}
	}
	if !extract {
		return autoUnsure
	}
	for _, w := range append(opts, args...) {
		if w.Literal && strings.Contains(w.Text, ":") {
			return autoAsk // host:archive goes over rsh
		}
	}
	if conf(".", true) == pathOut {
		return autoAsk // extracts into a cwd that a cd made unknown
	}
	return archiveVerdict(mutatorVerdict(ws, from, conf, guardNone, false))
}

// archiveVerdict: an unconfined target asks; otherwise extraction is
// unsure, never allowed — archive members can plant .git, hooks or
// symlinks the table cannot see.
func archiveVerdict(v autoVerdict) autoVerdict {
	if v == autoAsk {
		return autoAsk
	}
	return autoUnsure
}

func unzipVerdict(ws []Word, conf pathFunc) autoVerdict {
	opts, _ := splitArgs(ws, 1)
	for _, o := range opts {
		if strings.Contains(o.Text, ":") {
			return autoAsk // -: keeps ../ components
		}
	}
	if conf(".", true) == pathOut {
		return autoAsk
	}
	return archiveVerdict(mutatorVerdict(ws, 1, conf, guardNone, false))
}

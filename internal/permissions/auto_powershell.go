package permissions

// The PowerShell risk table (SPECS §11.2). The Unix table in auto.go classifies
// Unix spellings; PowerShell's cmdlets are `Verb-Noun`, so none of them ever
// matched a row there and every one of them reached the classifier — measured
// before this file existed: `Get-ChildItem`, `Get-Content`, `Select-String`,
// `Test-Path`, `dir`, `type` and `copy` were all unsure (auto) or a prompt
// (ask). This table is CURATED, never verb-derived: a `Get-*` cmdlet from a
// third-party module runs arbitrary code, so only a named cmdlet may be
// allowed, and each row's justification is "no side effect outside the
// confinement" — a read may leave the workdir (it lands in the unsure tier,
// as on Unix), a write may not.
//
// The parser is the same best-effort word model the rest of checkWindows uses:
// no quoting model, no parameter binding. A parameter the table does not know
// is `unsure` (fail closed, exactly like an unmodelled getopt option on the
// Unix side), and an operand whose value cannot be known is judged by
// winOperand, which never allows one.

import (
	"strings"
)

// winKind is what a cmdlet can do to the filesystem.
type winKind int

const (
	winKindRead     winKind = iota // reads only
	winKindConfined                // writes, judged by its operands
	winKindFilter                  // runs a scriptblock; allowed only without one
)

// winPos says which positional operands are path operands (and on which side).
type winPos int

const (
	posNone             winPos = iota // every positional is data (a property name, a pattern)
	posReadAll                        // every positional is a path read
	posPatternThenPaths               // positional 0 is data, the rest are path reads
	posSrcsDst                        // every positional but the last reads; the last writes
	posFirstWrite                     // positional 0 writes; the rest are data
)

// winParam is what a parameter does to the word after it.
type winParam int

const (
	pSwitch   winParam = iota // takes no value
	pValue                    // takes a value that is not a path
	pPath                     // takes a path operand it reads
	pDst                      // takes a path operand it writes
	pSrcWrite                 // takes a source path operand that is modified/moved (guarded write)
	pNewName                  // takes a Rename-Item -NewName leaf name
)

// winSpec is one cmdlet's row.
type winSpec struct {
	kind     winKind
	guard    rootGuard           // confined only: which operands are guarded
	pos      winPos              // positional operand roles
	srcWrite bool                // sources are mutated (Move-Item, Rename-Item)
	params   map[string]winParam // parameter names, lowercased, without '-'
}

// winCommonParams are the parameters every cmdlet accepts. The switches are
// here because a missing row makes an ordinary command unsure; the value ones
// are only the ones that never name a path.
var winCommonParams = map[string]winParam{
	"verbose": pSwitch, "debug": pSwitch, "whatif": pSwitch, "confirm": pSwitch,
	"passthru": pSwitch, "force": pSwitch,
	"erroraction": pValue, "warningaction": pValue, "informationaction": pValue,
	"errorvariable": pValue, "warningvariable": pValue, "informationvariable": pValue,
	"outvariable": pValue, "outbuffer": pValue, "pipelinevariable": pValue,
}

// wp merges a cmdlet's own parameters over the common set. It runs at package
// initialization; a map is never written after that.
func wp(own map[string]winParam) map[string]winParam {
	out := make(map[string]winParam, len(winCommonParams)+len(own))
	for k, v := range winCommonParams {
		out[k] = v
	}
	for k, v := range own {
		out[k] = v
	}
	return out
}

// winAlias maps a PowerShell alias to its cmdlet. Only aliases whose meaning is
// fixed across Windows PowerShell 5.1 and 7 are here, and `sc` is deliberately
// absent: `sc.exe` is the service-control binary and `sc` is also Set-Content's
// alias, so one word cannot mean both — it stays in winAlwaysAsk.
var winAlias = map[string]string{
	"gci": "get-childitem", "dir": "get-childitem", "ls": "get-childitem",
	"gc": "get-content", "cat": "get-content", "type": "get-content",
	"gi": "get-item", "sls": "select-string", "gl": "get-location",
	"select": "select-object", "sort": "sort-object", "measure": "measure-object",
	"group": "group-object", "compare": "compare-object",
	"ft": "format-table", "fl": "format-list", "fw": "format-wide", "fc": "format-custom",
	"write": "write-output", "tee": "tee-object",
	"copy": "copy-item", "cp": "copy-item", "cpi": "copy-item",
	"move": "move-item", "mv": "move-item", "mi": "move-item",
	"ren": "rename-item", "rni": "rename-item",
	"ni": "new-item", "md": "new-item", "mkdir": "new-item",
	"ac": "add-content", "where": "where-object", "?": "where-object",
	// No `foreach` here: it is both ForEach-Object's alias and PowerShell's
	// loop keyword, and the keyword (a code block) is the dangerous reading —
	// it stays in winAlwaysAsk.
	"%": "foreach-object",
}

// winCmdlets is the table. A cmdlet missing from it falls through to the Unix
// table (which still decides the aliases that spell a Unix tool: ls, cat, mkdir)
// or to the classifier.
var winCmdlets = map[string]winSpec{
	// Reads. Every one of these may read outside the confinement — that lands
	// in the unsure tier (readOK, as on Unix), never in an allow.
	"get-childitem": {kind: winKindRead, pos: posReadAll, params: wp(map[string]winParam{
		"path": pPath, "literalpath": pPath, "lp": pPath,
		"filter": pValue, "include": pValue, "exclude": pValue, "depth": pValue, "attributes": pValue,
		"recurse": pSwitch, "name": pSwitch, "file": pSwitch, "directory": pSwitch,
		"hidden": pSwitch, "readonly": pSwitch, "system": pSwitch, "followsymlink": pSwitch,
	})},
	"get-item": {kind: winKindRead, pos: posReadAll, params: wp(map[string]winParam{
		"path": pPath, "literalpath": pPath, "lp": pPath, "stream": pValue,
	})},
	"get-content": {kind: winKindRead, pos: posReadAll, params: wp(map[string]winParam{
		"path": pPath, "literalpath": pPath, "lp": pPath,
		"readcount": pValue, "totalcount": pValue, "tail": pValue, "head": pValue,
		"delimiter": pValue, "encoding": pValue, "stream": pValue,
		"raw": pSwitch, "wait": pSwitch, "asbytestream": pSwitch,
	})},
	"select-string": {kind: winKindRead, pos: posPatternThenPaths, params: wp(map[string]winParam{
		"pattern": pValue, "path": pPath, "literalpath": pPath, "lp": pPath,
		"include": pValue, "exclude": pValue, "context": pValue, "encoding": pValue,
		"simplematch": pSwitch, "casesensitive": pSwitch, "notmatch": pSwitch,
		"quiet": pSwitch, "list": pSwitch, "allmatches": pSwitch, "raw": pSwitch,
	})},
	"test-path": {kind: winKindRead, pos: posReadAll, params: wp(map[string]winParam{
		"path": pPath, "literalpath": pPath, "lp": pPath,
		"type": pValue, "filter": pValue, "isvalid": pValue, "pathtype": pValue,
		"olderthan": pValue, "newerthan": pValue,
	})},
	"resolve-path": {kind: winKindRead, pos: posReadAll, params: wp(map[string]winParam{
		"path": pPath, "literalpath": pPath, "lp": pPath, "relative": pValue, "relativebasepath": pValue,
	})},

	// Object-and-pipeline cmdlets: positional words are property names or
	// objects, never paths, so they carry no filesystem side effect at all.
	"get-location": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"psprovider": pValue, "pscurrentlocation": pSwitch, "stack": pSwitch,
	})},
	"get-date": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"date": pValue, "format": pValue, "uformat": pValue, "displayhint": pValue,
	})},
	"get-help": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"name": pValue, "category": pValue, "component": pValue, "functionality": pValue,
		"parameter": pValue, "detailed": pSwitch, "full": pSwitch, "examples": pSwitch,
		"online": pSwitch, "showwindow": pSwitch,
	})},
	"get-command": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"name": pValue, "module": pValue, "commandtype": pValue, "verb": pValue, "noun": pValue,
		"all": pSwitch, "totalcount": pSwitch, "syntax": pSwitch,
	})},
	"get-module": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"name": pValue, "listavailable": pSwitch, "all": pSwitch,
	})},
	"get-host": {kind: winKindRead, pos: posNone, params: wp(nil)},
	"get-psdrive": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"name": pValue, "psprovider": pValue, "scope": pValue,
	})},
	"measure-object": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue,
		"sum":      pSwitch, "average": pSwitch, "maximum": pSwitch, "minimum": pSwitch,
		"standarddeviation": pSwitch, "line": pSwitch, "word": pSwitch, "character": pSwitch,
	})},
	"sort-object": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue, "top": pValue, "bottom": pValue,
		"descending": pSwitch, "unique": pSwitch, "stable": pSwitch, "casesensitive": pSwitch,
	})},
	"group-object": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property":      pValue,
		"casesensitive": pSwitch, "asstring": pSwitch, "ashashtable": pSwitch, "noelement": pSwitch,
	})},
	"compare-object": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"referenceobject": pValue, "differenceobject": pValue, "property": pValue, "syncwindow": pValue,
		"casesensitive": pSwitch, "includeequal": pSwitch, "excludedifferent": pSwitch,
	})},
	"select-object": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue, "excludeproperty": pValue, "first": pValue, "last": pValue,
		"skip": pValue, "index": pValue, "expandproperty": pValue, "inputobject": pValue, "wait": pValue,
		"unique": pSwitch,
	})},
	"format-table": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue, "groupby": pValue, "wrap": pValue, "view": pValue,
		"autosize": pSwitch, "hidetableheaders": pSwitch, "repeatheader": pSwitch,
	})},
	"format-list": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue, "groupby": pValue, "view": pValue,
	})},
	"format-wide": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue, "column": pValue, "groupby": pValue, "view": pValue, "autosize": pSwitch,
	})},
	"format-custom": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"property": pValue, "depth": pValue, "view": pValue,
	})},
	"out-string": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"stream": pValue, "width": pValue,
	})},
	"write-output": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"inputobject": pValue, "noenumerate": pSwitch,
	})},
	"convertto-json": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"depth": pValue, "compress": pSwitch, "enumsasstrings": pSwitch, "asarray": pSwitch,
	})},
	"convertfrom-json": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"depth": pValue, "ashashtable": pSwitch,
	})},
	"convertto-csv": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"delimiter": pValue, "useculture": pSwitch, "notypeinformation": pSwitch,
	})},
	"convertfrom-csv": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"delimiter": pValue, "useculture": pSwitch,
	})},
	"convertto-xml": {kind: winKindRead, pos: posNone, params: wp(map[string]winParam{
		"depth": pValue, "as": pValue, "inputobject": pValue, "notypeinformation": pSwitch,
	})},
	"convertfrom-xml": {kind: winKindRead, pos: posNone, params: wp(nil)},

	// Pipeline filters. A filter with no scriptblock only selects, sorts or
	// renames properties; one with a block runs arbitrary code, which
	// winVerdict has already turned into an ask before this row is reached.
	"where-object": {kind: winKindFilter, pos: posNone, params: wp(map[string]winParam{
		"filterscript": pValue, "property": pValue, "value": pValue, "inputobject": pValue,
		"eq": pValue, "ne": pValue, "gt": pValue, "lt": pValue, "ge": pValue, "le": pValue,
		"like": pValue, "notlike": pValue, "match": pValue, "notmatch": pValue,
		"contains": pValue, "notcontains": pValue, "in": pValue, "notin": pValue, "replace": pValue,
	})},
	"foreach-object": {kind: winKindFilter, pos: posNone, params: wp(map[string]winParam{
		"process": pValue, "begin": pValue, "end": pValue, "membersetname": pValue,
		"inputobject": pValue, "throttlelimit": pValue, "parallel": pSwitch, "asjob": pSwitch,
	})},

	// Writers. Every destination must be literal and confined; a destination
	// that is the workdir root itself is ordinary for the copy/create family
	// (Unix guardNone) and asks for the ones that write into a file (the Unix
	// tee/set-content shape, writeTargets allowRoot=false).
	"new-item": {kind: winKindConfined, guard: guardNone, pos: posFirstWrite, params: wp(map[string]winParam{
		"path": pDst, "name": pDst, "itemtype": pValue, "type": pValue, "value": pValue, "target": pValue,
	})},
	"copy-item": {kind: winKindConfined, guard: guardNone, pos: posSrcsDst, params: wp(map[string]winParam{
		"path": pPath, "literalpath": pPath, "lp": pPath, "destination": pDst,
		"container": pSwitch, "recurse": pSwitch,
		"filter": pValue, "include": pValue, "exclude": pValue,
	})},
	"move-item": {kind: winKindConfined, guard: guardSources, pos: posSrcsDst, srcWrite: true, params: wp(map[string]winParam{
		"path": pSrcWrite, "literalpath": pSrcWrite, "lp": pSrcWrite, "destination": pDst, "recurse": pSwitch,
		"filter": pValue, "include": pValue, "exclude": pValue,
	})},
	"rename-item": {kind: winKindConfined, guard: guardSources, pos: posSrcsDst, srcWrite: true, params: wp(map[string]winParam{
		"path": pSrcWrite, "literalpath": pSrcWrite, "lp": pSrcWrite, "destination": pDst, "newname": pNewName,
	})},
	"set-content": {kind: winKindConfined, guard: guardAll, pos: posFirstWrite, params: wp(map[string]winParam{
		"path": pDst, "literalpath": pDst, "lp": pDst, "value": pValue, "encoding": pValue, "stream": pValue,
		"nonewline": pSwitch, "append": pSwitch, "asbytestream": pSwitch,
	})},
	"add-content": {kind: winKindConfined, guard: guardAll, pos: posFirstWrite, params: wp(map[string]winParam{
		"path": pDst, "literalpath": pDst, "lp": pDst, "value": pValue, "encoding": pValue, "stream": pValue,
		"nonewline": pSwitch, "append": pSwitch, "asbytestream": pSwitch,
	})},
	"out-file": {kind: winKindConfined, guard: guardAll, pos: posFirstWrite, params: wp(map[string]winParam{
		"path": pDst, "literalpath": pDst, "lp": pDst, "filepath": pDst,
		"encoding": pValue, "width": pValue,
		"append": pSwitch, "nonewline": pSwitch, "noclobber": pSwitch,
	})},
	"tee-object": {kind: winKindConfined, guard: guardAll, pos: posFirstWrite, params: wp(map[string]winParam{
		"path": pDst, "literalpath": pDst, "lp": pDst, "filepath": pDst,
		"variable": pValue, "encoding": pValue, "append": pSwitch,
	})},
}

// winOp is one operand and what it may do. set records that a parameter
// already decided the role: the positional sequence must not overwrite it, or
// `Copy-Item -Destination C:\Windows\x -Path a.txt` would judge the
// destination as a read (a parameter's role is the only one that knows which
// word is the target).
type winOp struct {
	w    Word
	role int // opData, opRead, opWrite
	set  bool
}

const (
	opData = iota
	opRead
	opWrite
	opSrcWrite
	opNewName
	opMaybeWrite
)

// winPathLike reports a literal extra positional word that could be a path
// (an array destination element flattened by the parser): it carries a
// separator, a drive letter, or a path-relative spelling. Plain content strings
// (a positional -Value) are not path-like.
func winPathLike(text string) bool {
	t := strings.TrimSpace(strings.Trim(text, `"'`))
	if t == "" {
		return false
	}
	if strings.ContainsAny(t, `/\`) || (len(t) >= 2 && t[1] == ':') {
		return true
	}
	return strings.HasPrefix(t, ".") || strings.HasPrefix(t, "~") || strings.HasPrefix(t, "$")
}

// winCanon resolves an alias to its cmdlet.
func winCanon(name string) string {
	if c, ok := winAlias[name]; ok {
		return c
	}
	return name
}

// winVerdict judges a PowerShell cmdlet the Unix table cannot. ok=false means
// the table has no row — the caller falls through to autoClassify.
func winVerdict(ws []Word, conf pathFunc) (autoVerdict, bool) {
	if len(ws) == 0 {
		return autoUnsure, false
	}
	name := winCanon(strings.ToLower(strings.Trim(ws[0].Text, `"'`)))
	spec, ok := winCmdlets[name]
	if !ok {
		return autoUnsure, false
	}
	if winDynamic(ws[1:]) {
		return autoAsk, true // a scriptblock or a subexpression runs anything
	}
	if winRedirect(ws[1:]) {
		// The word model has no redirect model (SPECS §11.2): the caller adds
		// its own unsure for a segment with `<`/`>`, and this table must not
		// pretend to place the target. Fall through with no row.
		return autoUnsure, false
	}
	switch spec.kind {
	case winKindRead:
		return winReadVerdict(ws[1:], spec, conf), true
	case winKindConfined:
		return winConfinedVerdict(name, ws[1:], spec, conf), true
	case winKindFilter:
		// Reached only when the args carry no literal scriptblock syntax,
		// but any non-literal argument (e.g. a parsed scriptblock or `$sb`
		// variable) may still carry executable code: ask every time.
		for _, a := range ws[1:] {
			if !a.Literal {
				return autoAsk, true
			}
		}
		return autoAllow, true
	default:
		return autoUnsure, false
	}
}

// winReadVerdict judges a read cmdlet: every path operand must be readable,
// and a read outside the confinement is the classifier's call (as on Unix).
func winReadVerdict(args []Word, spec winSpec, conf pathFunc) autoVerdict {
	ops, _, v := winOperands(args, spec)
	for _, op := range ops {
		if op.role != opRead {
			continue
		}
		v = v.and(winOperand(op.w, conf, false, false))
	}
	return v
}

// winResolveParam matches a PowerShell parameter name against spec.params:
// exact match first, then an unambiguous prefix abbreviation (matching
// PowerShell's own parameter binder).
func winResolveParam(name string, params map[string]winParam) (string, winParam, bool) {
	if p, ok := params[name]; ok {
		return name, p, true
	}
	if name == "" {
		return "", 0, false
	}
	var match string
	var mp winParam
	n := 0
	for full, p := range params {
		if strings.HasPrefix(full, name) {
			match, mp, n = full, p, n+1
		}
	}
	if n == 1 {
		return match, mp, true
	}
	return "", 0, false
}

// winOperands splits a cmdlet's arguments into positional operands (with their
// roles) and a verdict for the parameters it could not model. A parameter is
// consumed with its value; an attached value (`-Path:x`) is judged on its raw
// text, because a non-literal word still says whether it is absolute.
func winOperands(args []Word, spec winSpec) ([]winOp, bool, autoVerdict) {
	var ops []winOp
	v := autoAllow
	hasPattern, hasDst, recursive, afterDash := false, false, false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !afterDash && a.Literal && a.Text == "--" {
			afterDash = true
			continue
		}
		if !afterDash && strings.HasPrefix(a.Text, "-") && a.Text != "-" {
			name, _, has := winParamName(a.Text)
			full, p, known := winResolveParam(name, spec.params)
			if !known {
				v = v.and(autoUnsure)
				continue
			}
			if full == "pattern" {
				hasPattern = true
			}
			if full == "recurse" {
				recursive = true
			}
			if p == pDst || p == pNewName {
				hasDst = true
			}
			if has {
				// `-Name:value`: the value rides in the word, so it cannot be
				// placed — but a write target still asks.
				switch p {
				case pPath:
					v = v.and(autoUnsure)
				case pDst, pSrcWrite, pNewName:
					v = v.and(autoAsk)
				}
				continue
			}
			switch p {
			case pSwitch:
			case pValue:
				if i+1 < len(args) {
					i++
				}
			case pPath, pDst, pSrcWrite, pNewName:
				if i+1 < len(args) {
					i++
					var role int
					switch p {
					case pDst:
						role = opWrite
					case pSrcWrite:
						role = opSrcWrite
					case pNewName:
						role = opNewName
					default:
						role = opRead
					}
					ops = append(ops, winOp{w: args[i], role: role, set: true})
				}
			}
			continue
		}
		ops = append(ops, winOp{w: a})
	}
	winRoles(ops, spec.pos, spec.srcWrite, hasPattern, hasDst)
	return ops, recursive, v
}

// winRoles assigns each positional operand its role from the row's winPos. An
// operand a parameter already placed keeps that role: `Select-String -Path *.go
// -Pattern x` must judge the glob, not relabel the pattern as the path, and
// `Select-String -Pattern x C:\etc\hosts` knows the pattern was already supplied.
func winRoles(ops []winOp, pos winPos, srcWrite, hasPattern, hasDst bool) {
	lastUnset := -1
	for i := range ops {
		if !ops[i].set {
			lastUnset = i
		}
	}
	unsetIdx := 0
	for i := range ops {
		if ops[i].set {
			continue
		}
		switch pos {
		case posReadAll:
			ops[i].role = opRead
		case posPatternThenPaths:
			if !hasPattern && unsetIdx == 0 {
				ops[i].role = opData
			} else {
				ops[i].role = opRead
			}
		case posSrcsDst:
			if !hasDst && i == lastUnset {
				ops[i].role = opWrite
			} else if srcWrite {
				ops[i].role = opSrcWrite
			} else {
				ops[i].role = opRead
			}
		case posFirstWrite:
			if !hasDst && unsetIdx == 0 {
				ops[i].role = opWrite
			} else {
				// A PowerShell array argument is flattened by the parser into
				// separate plain values (`-Path a,b` → `-Path a b`), so an
				// extra positional may be another destination element or a
				// positional -Value; judge the path-like ones as writes.
				ops[i].role = opMaybeWrite
			}
		default: // posNone
			ops[i].role = opData
		}
		unsetIdx++
	}
}

// winParamName splits a parameter word into its name and, for the attached
// `-Name:value` form, the value.
func winParamName(text string) (name, attached string, hasValue bool) {
	name = strings.TrimPrefix(text, "-")
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return strings.ToLower(name[:i]), name[i+1:], true
	}
	return strings.ToLower(name), "", false
}

// winOperand judges one operand. A non-literal word is `unsure` — unless it is
// a WRITE target whose raw text is an absolute/provider path: the word model
// can still read that much, and a write outside the confinement must ask
// rather than be handed to the classifier (`Set-Content C:\Windows\x`). A read
// follows Unix: outside the confinement is the classifier's call.
func winOperand(w Word, conf pathFunc, write, guarded bool) autoVerdict {
	if !w.Literal {
		if write {
			// On Windows this table is the only gate for a write target — there
			// is no redirect walk to fall back on — so a destination the words
			// cannot place asks every time rather than reaching the classifier
			// (which cannot place it either). This is the existing `tee` rule.
			return autoAsk
		}
		if relGlobOK(w.Text, conf) {
			// A relative wildcard read: `dir *.go`, `Get-ChildItem *.go`,
			// `Select-String -Path *.go`. Its static prefix resolved inside
			// the confinement and relGlob refuses `..`, drives, providers, roots.
			return autoAllow
		}
		return autoUnsure
	}
	if write {
		switch conf(strings.Trim(w.Text, `"'`), true) {
		case pathOK:
			return autoAllow
		case pathRoot:
			// Writing AT the workdir root is ordinary for cp/mkdir-shaped
			// cmdlets (Unix guardNone) and asks for the ones that write INTO
			// a file (tee, set-content — Unix writeTargets allowRoot=false).
			if !guarded {
				return autoAllow
			}
		}
		return autoAsk // .git, outside, unresolvable, or a guarded root
	}
	if readOK(conf(w.Text, false)) {
		return autoAllow
	}
	return autoUnsure
}

// winNewNameOperand validates a Rename-Item -NewName value: it must be a
// literal single path component (no separators, drive colons, `..`, or `.git`).
func winNewNameOperand(w Word, conf pathFunc) autoVerdict {
	if !w.Literal {
		return autoAsk
	}
	t := strings.Trim(w.Text, `"'`)
	if t == "" || t == "." || t == ".." || strings.ContainsAny(t, `/\:`) || gitComponent(t) {
		return autoAsk
	}
	if conf(t, true) != pathOK {
		return autoAsk
	}
	return autoAllow
}

// winConfinedVerdict judges a writer: every source must be readable (or a
// confined guarded write for Move-Item/Rename-Item), every destination must be
// a literal path inside the workdir or a temp root, and a recursive copy or
// any move onto the workdir root is the classifier's call — a tree merged into
// the root may carry a .git (the Unix `cp -r evil/. .` / `mv evil .` rule).
func winConfinedVerdict(name string, args []Word, spec winSpec, conf pathFunc) autoVerdict {
	if name == "new-item" && winNewItemLinks(args, spec.params) {
		return autoAsk
	}
	ops, recursive, v := winOperands(args, spec)
	mergeRoot := name == "move-item" || (name == "copy-item" && (recursive || winRecursive(args)))
	for _, op := range ops {
		switch op.role {
		case opData:
			continue
		case opNewName:
			v = v.and(winNewNameOperand(op.w, conf))
		case opSrcWrite:
			// Source of Move-Item/Rename-Item: write-checked and root-guarded.
			v = v.and(winOperand(op.w, conf, true, true))
		case opWrite:
			guarded := spec.guard == guardAll
			ov := winOperand(op.w, conf, true, guarded)
			if mergeRoot && op.w.Literal && conf(strings.Trim(op.w.Text, `"'`), true) == pathRoot {
				ov = autoUnsure // the classifier judges it, as on Unix
			}
			v = v.and(ov)
		case opMaybeWrite:
			// Extra positional operand: an array destination element (literal
			// values from a flattened all-constant array) or ordinary data
			// (a positional -Value). A non-literal one may be a wildcard or a
			// dynamic array destination (e.g. Set-Content safe,..\* — the
			// wildcard marks the element non-literal), so it cannot be waved
			// through as data. A path-like one is write-checked; after a cd
			// every relative spelling is path-like too (conf("") is pathOut).
			if !op.w.Literal {
				v = v.and(autoAsk)
				continue
			}
			t := strings.Trim(op.w.Text, `"'`)
			if !winPathLike(op.w.Text) && conf(".", true) != pathOut && (strings.ContainsRune(t, ':') || conf(t, true) == pathOK) {
				continue // plain content value (not a bare symlink/outside/.git path)
			}
			v = v.and(winOperand(op.w, conf, true, spec.guard == guardAll))
		default: // opRead
			v = v.and(winOperand(op.w, conf, false, false))
		}
	}
	return v
}

// winNewItemLinks reports whether a New-Item call requests a filesystem link
// (HardLink, SymbolicLink, Junction) or an unknowable -ItemType/-Type: creating
// a link with -Value/-Target pointing outside the workdir escapes the jail.
func winNewItemLinks(args []Word, params map[string]winParam) bool {
	isLinkType := func(val string) bool {
		switch strings.ToLower(strings.Trim(val, `"'`)) {
		case "hardlink", "symboliclink", "junction":
			return true
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.Literal && a.Text == "--" {
			break
		}
		if !strings.HasPrefix(a.Text, "-") || a.Text == "-" {
			continue
		}
		pname, attached, has := winParamName(a.Text)
		full, _, known := winResolveParam(pname, params)
		if !known || (full != "itemtype" && full != "type") {
			continue
		}
		if has {
			if !a.Literal || isLinkType(attached) {
				return true
			}
			continue
		}
		if i+1 < len(args) {
			i++
			if !args[i].Literal || isLinkType(args[i].Text) {
				return true
			}
		}
	}
	return false
}

// winRecursive reports a recursive cmdlet invocation (-Recurse / -r).
func winRecursive(args []Word) bool {
	for _, a := range args {
		name, _, _ := winParamName(a.Text)
		if name == "recurse" || name == "r" {
			return true
		}
	}
	return false
}

// winRedirect reports a segment that redirects. The word model cannot tell a
// redirect from a string containing the character, so a row that placed the
// target would be guessing; the caller's own redirect rule stays the one that
// decides, and P3's parse replaces both.
func winRedirect(args []Word) bool {
	for _, a := range args {
		t := strings.TrimLeft(a.Text, "0123456789*")
		if strings.HasPrefix(t, ">") || strings.HasPrefix(t, "<") {
			return true
		}
	}
	return false
}

// winDynamic reports an argument that runs or builds a command: a scriptblock,
// a subexpression, or a subexpression-array. The judge cannot see what such an
// argument does either — the command is text to it too — so these ask. A word
// that is one quoted string is data (winQuoted): `'{"a":1}'` is a brace inside a
// literal, and `Set-Content out.json '{"a":1}'` must not ask for it.
func winDynamic(args []Word) bool {
	for _, a := range args {
		if a.Literal {
			continue
		}
		if strings.Contains(a.Text, "{") || strings.Contains(a.Text, "$(") || strings.Contains(a.Text, "@(") {
			return true
		}
	}
	return false
}

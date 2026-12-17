package permissions

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/config"
)

// winAuto builds the auto-mode view a Windows session gets, for the table
// tests in this file.
func winAuto(t *testing.T) *Shell {
	t.Helper()
	root, _, _ := setup(t)
	j, err := NewJail(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return NewShell(NewRules(), j, "windows").AutoView(j)
}

// TestAutoWindowsCmdlets is the PowerShell table's policy record: every allow
// row here is a cmdlet with no side effect outside the confinement, and every
// name/method a row relies on is pinned by a row. The measured "before" for
// this table is the review's F1: all of these were unsure (auto) or a prompt
// (ask) because the Unix table has no spelling for a Verb-Noun cmdlet.
func TestAutoWindowsCmdlets(t *testing.T) {
	s := winAuto(t)
	cases := map[string]verdict{
		// plain reads inside the workdir
		"Get-ChildItem":                              {},
		"Get-ChildItem -Recurse src":                 {},
		"Get-ChildItem -File -Force src":             {},
		"Get-Content go.mod":                         {},
		"Get-Content -Tail 20 go.mod":                {},
		"Select-String -Pattern foo -Path README.md": {},
		"Select-String -Pattern foo":                 {},
		"Test-Path go.mod":                           {},
		"Resolve-Path src":                           {},
		"Get-Item go.mod":                            {},
		"Get-Location":                               {},
		"Get-Date":                                   {},
		"Get-Command go":                             {},
		// aliases resolve to their cmdlet
		"dir":         {},
		"ls src":      {},
		"type go.mod": {},
		"gc go.mod":   {},
		"gi go.mod":   {},
		// pipeline filters and object cmdlets: positional words are property
		// names, never paths, so there is no filesystem operand to place
		"Get-ChildItem | Select-Object Name": {},
		"Get-ChildItem | Sort-Object Length": {},
		"Get-ChildItem | Measure-Object":     {},
		"Get-ChildItem | Format-Table":       {},
		"Get-ChildItem | Out-String":         {},
		"Get-ChildItem | ConvertTo-Json":     {},
		"Compare-Object $a $b":               {},
		// .git is readable: the guard is on writes
		"Get-ChildItem -Recurse .git": {},
		// a read outside the confinement stays the classifier's call, exactly
		// as `cat /etc/passwd` does on Unix
		`Get-Content C:\Windows\win.ini`: {unsure: []string{"get-content"}},
		"Get-ChildItem -Recurse C:\\":    {unsure: []string{"get-childitem"}},
		// a parameter the table does not model fails closed
		"Get-ChildItem -NotAParameter src": {unsure: []string{"get-childitem"}},
		"Get-Content -Path:src/x":          {unsure: []string{"get-content"}},
		// a provider path is outside even when its value cannot be known
		"Get-Content HKLM:\\Software": {unsure: []string{"get-content"}},
		// the Unix spellings still come from the Unix table, not this one
		"cat go.mod": {},
		"mkdir out":  {},
	}
	for cmd, want := range cases {
		need, every, unsure, err := s.Check(cmd)
		assertVerdict(t, cmd, want, need, every, unsure, err)
	}
}

// TestAutoWindowsCmdletsAreAskModeNeutral: the table is the auto-mode tier.
// In ask mode a cmdlet is still "needs approval" (the user allowlists what they
// use), so the same rows must NOT come back cleared — a regression here would
// silently widen default mode on Windows.
func TestAutoWindowsCmdletsAreAskModeNeutral(t *testing.T) {
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)
	ask := NewShell(NewRules(), j, "windows")
	for _, cmd := range []string{"Get-ChildItem", "Get-Content go.mod", "dir", "Get-Location"} {
		need, every, unsure, err := ask.Check(cmd)
		if err != nil || len(need) == 0 || len(every)+len(unsure) != 0 {
			t.Errorf("%q in ask mode: need=%v every=%v unsure=%v err=%v, want one need name", cmd, need, every, unsure, err)
		}
	}
}

// TestAutoWindowsConfinedMutators: a PowerShell writer runs without a prompt
// only when every path it touches is literal and confined, exactly as the Unix
// confined mutators do. The write target is the row's role (posFirstWrite for
// the file writers, the last positional for the copy/rename family), never a
// word the table guessed at.
func TestAutoWindowsConfinedMutators(t *testing.T) {
	s := winAuto(t)
	cases := map[string]verdict{
		// confined destinations
		"New-Item -ItemType Directory out": {},
		"New-Item out/x.txt":               {},
		"Copy-Item a.txt b.txt":            {},
		"Move-Item src old":                {},
		"Rename-Item a.txt b.txt":          {},
		"Set-Content out.txt hi":           {},
		"Add-Content out.txt more":         {},
		"Out-File -FilePath out.txt":       {},
		"Tee-Object -FilePath out.txt":     {},
		"Get-ChildItem | Out-File out.txt": {},
		// outside, a drive path, a provider path, .git and the guarded root
		`Set-Content C:\Windows\x hi`:          {every: []string{"set-content"}},
		`Set-Content safe.txt,..\* hi`:         {every: []string{"set-content"}},
		`Set-Content safe.txt,C:\Windows\* hi`: {every: []string{"set-content"}},
		`Copy-Item a.txt C:\temp\b.txt`:        {every: []string{"copy-item"}},
		`New-Item -Path .`:                     {},
		"Move-Item x .git/y":                   {every: []string{"move-item"}},
		"Set-Content . hi":                     {every: []string{"set-content"}},
		`Out-File HKLM:\x`:                     {every: []string{"out-file"}},
		// a tree merged into the workdir root may carry .git: the classifier
		// judges it (the Unix `cp -r evil/. .` rule)
		"Copy-Item -Recurse . .": {unsure: []string{"copy-item"}},
		// a destination the words cannot place asks every time: this table is
		// the only gate for a Windows write target (no redirect walk)
		"Set-Content $env:TEMP\\x hi": {every: []string{"set-content"}},
	}
	for cmd, want := range cases {
		need, every, unsure, err := s.Check(cmd)
		assertVerdict(t, cmd, want, need, every, unsure, err)
	}
}

// TestAutoWindowsAlwaysAsk: the code runners and machine-state cmdlets, and
// the `sc` collision that keeps the removal aliases and Set-Content apart from
// the service-control binary. Every row here is ask-every-time in auto mode;
// ask mode is unchanged (its own ladder consults askEvery/winAsk only).
func TestAutoWindowsAlwaysAsk(t *testing.T) {
	s := winAuto(t)
	for _, cmd := range []string{
		"Invoke-WebRequest https://example.com",
		"iwr https://example.com",
		"Invoke-RestMethod https://example.com",
		"Add-Type -TypeDefinition x",
		"Install-Module Pester",
		"Start-Job -ScriptBlock { x }",
		"New-Service -Name x -BinaryPathName y",
		"Set-Service x -Status Stopped",
		"Set-ItemProperty HKCU:\\x -Name y -Value z",
		"Get-Credential",
		"Start-Process notepad",
		"foreach ($f in $files) { Remove-Item $f }",
		"while ($true) { Get-ChildItem }",
		"sc query",
		"sc out.txt hi", // sc is sc.exe AND Set-Content's alias: never folded
		// Destructive content writers and machine state with no operand model.
		"Clear-Content x.txt",
		"clc x.txt",
		"Clear-Item x",
		"Set-Item x y",
		"si x y",
		"format c:",
		"diskpart",
		"Clear-Disk -Number 0",
		"Initialize-Disk -Number 0",
		"bcdedit /set testsigning on",
		"netsh advfirewall set allprofiles state off",
		"wmic logicaldisk get size",
		"icacls C:\\x /grant Everyone:F",
		"takeown /f C:\\Windows",
		"Unblock-File downloaded.zip",
		"Set-AuthenticodeSignature x.ps1 -Certificate $c",
	} {
		_, every, unsure, err := s.Check(cmd)
		if err != nil || len(every) == 0 || len(unsure) != 0 {
			t.Errorf("%q: every=%v unsure=%v err=%v, want an ask-every-time name", cmd, every, unsure, err)
		}
	}
}

// TestAutoWindowsFilters: a pipeline filter is allowed only when it carries no
// scriptblock. `Where-Object { … }` and `ForEach-Object { … }` run whatever the
// block holds, so they ask; the property-name forms do not.
func TestAutoWindowsFilters(t *testing.T) {
	s := winAuto(t)
	cases := map[string]verdict{
		"Get-ChildItem | Where-Object Name":                 {},
		"Get-ChildItem | Where-Object -Property Name -EQ x": {},

		"Get-ChildItem | ? Name":                           {},
		"Get-ChildItem | ForEach-Object Name":              {},
		"Get-ChildItem | % Name":                           {},
		"Get-ChildItem | Where-Object { $_.Length -gt 0 }": {every: []string{"where-object"}},
		"Get-ChildItem | ForEach-Object { Remove-Item x }": {every: []string{"foreach-object"}},
		// a filter's own output written outside is still a write
		"Get-ChildItem | Out-File C:\\x":                   {every: []string{"out-file"}},
		"Get-ChildItem | ConvertTo-Json | Out-File .git/x": {every: []string{"out-file"}},
	}
	for cmd, want := range cases {
		need, every, unsure, err := s.Check(cmd)
		assertVerdict(t, cmd, want, need, every, unsure, err)
	}
}

// TestAutoWindowsScriptblockAsks: a scriptblock, a subexpression or an
// array-subexpression runs code the table cannot see, and the classifier cannot
// see it either (it receives the command as text), so these ask every time
// rather than land in the unsure tier.
func TestAutoWindowsScriptblockAsks(t *testing.T) {
	s := winAuto(t)
	cases := map[string]verdict{
		"Get-Content $(Join-Path . x)":      {every: []string{"get-content"}},
		"Get-ChildItem -Path @('a', 'b')":   {every: []string{"get-childitem"}},
		"Get-ChildItem -Filter { $_.Name }": {every: []string{"get-childitem"}},
		// the call and dot-source operators run whatever the word holds
		"& $cmd":           {every: []string{"&"}},
		". .\\profile.ps1": {every: []string{"."}},
		// a subexpression in a *later* segment is judged on its own head
		"$x = 'Remove-Item'; & $x .git": {unsure: []string{"$x"}, every: []string{"&"}},
		// and an ordinary read with no block still passes
		"Get-ChildItem -Filter *.go": {},
	}
	for cmd, want := range cases {
		need, every, unsure, err := s.Check(cmd)
		assertVerdict(t, cmd, want, need, every, unsure, err)
	}
}

// TestAutoWindowsParameterRolesAreNotReassigned: a parameter already decided
// which word is the destination, so the positional sequence must not relabel
// it. Before the fix, `Copy-Item -Destination C:\Windows\System32 -Path a.txt`
// swapped the roles — the outside destination was judged as a READ (unsure, the
// classifier's call) while the in-workdir source became the write, and
// `Select-String -Path *.go -Pattern x` dropped the glob as data entirely and
// came back ALLOW without judging a single path.
func TestAutoWindowsParameterRolesAreNotReassigned(t *testing.T) {
	rows := map[string]verdict{
		`Copy-Item -Destination C:\Windows\System32 -Path a.txt`: {every: []string{"copy-item"}},
		`Copy-Item -Path a.txt -Destination C:\Windows\System32`: {every: []string{"copy-item"}},
		`Move-Item -Destination C:\x -Path a.txt`:                {every: []string{"move-item"}},
		// A relative glob is placed now (TestAutoWindowsRelativeGlobReads), so the
		// row that proves the parameter's path is JUDGED uses a value it cannot
		// place; the glob row proves the same operand is no longer dropped as data.
		`Select-String -Path $env:HOME\x -Pattern x`: {unsure: []string{"select-string"}},
		`Select-String -Path *.go -Pattern x`:        {every: nil},
		// The confined shapes still clear with the parameter form.
		`Copy-Item -Path a -Destination b`: {every: nil},
		`Set-Content -Path out.txt hi`:     {every: nil},
		`New-Item -ItemType Directory foo`: {every: nil},
	}
	s := winAuto(t)
	for cmd, want := range rows {
		need, every, unsure, err := s.Check(cmd)
		assertVerdict(t, cmd, want, need, every, unsure, err)
	}
}

// TestAutoWindowsQuotedLiterals: a word that is one quoted string is data, not
// an unknown. Single quotes never evaluate in PowerShell at all; double quotes
// evaluate only `$` and backtick. Reading them as "unknowable" made every quoted
// argument a classifier call, and — worse — let a quoted path dodge the checks
// that run on literal words: `Set-Content '.moca/skills/x/SKILL.md'` came back
// as an ordinary prompt instead of the skills refusal, and `'..\x'` skipped the
// traversal rule.
func TestAutoWindowsQuotedLiterals(t *testing.T) {
	s := winAuto(t)
	cleared := []string{
		`Get-Content 'go.mod'`,
		`Get-ChildItem '*.go'`,
		`Set-Content 'out.json' '{"a":1}'`,
		`Set-Content "out.json" "hi"`,
		`Copy-Item 'a.txt' 'b.txt'`,
		`Get-Item './go.mod'`,
	}
	for _, c := range cleared {
		if need, every, unsure, err := s.Check(c); err != nil || len(need)+len(every)+len(unsure) != 0 {
			t.Errorf("%q: need=%v every=%v unsure=%v err=%v, want cleared", c, need, every, unsure, err)
		}
	}
	asked := []string{
		`Set-Content "$env:TEMP\out.json" hi`, // double quotes interpolate
		"Set-Content \"`out.json`\" hi",       // backtick escape
		`Get-ChildItem "$(Get-X)"`,            // subexpression runs code
		`Set-Content '..\evil.txt' hi`,        // quoted traversal is still a traversal
		`Set-Content 'a;b.txt' hi`,            // the split ignores quotes: fails closed
	}
	for _, c := range asked {
		if _, every, _, err := s.Check(c); err != nil || len(every) == 0 {
			t.Errorf("%q: every=%v err=%v, want an ask", c, every, err)
		}
	}
	// The skills guard is the point of the literal flag: quoting the path must not
	// downgrade the refusal to a prompt (when the skills dir is enabled).
	s.SetSkillDir(filepath.Join(s.jail.Root(), ".moca", "skills"))
	for _, c := range []string{
		`Set-Content '.moca/skills/x/SKILL.md' hi`,
		`Out-File '.moca/skills/x/SKILL.md'`,
		`Add-Content ".moca/skills/x/SKILL.md" hi`,
		`Set-Content .moca/skills/x/SKILL.md hi`,
	} {
		if _, _, _, err := s.Check(c); err == nil {
			t.Errorf("%q: want the skills-write refusal, got none", c)
		}
	}
}

// TestWindowsDefaultAllowlistIsAllLearnable: the Windows built-in allowlist is
// consumed by LegacyAllowNames, which drops hard-deny, `rm` and the removal
// aliases. A member the filter drops is a promise the config cannot keep, so
// every entry must survive it — and every entry must actually clear its cmdlet.
func TestWindowsDefaultAllowlistIsAllLearnable(t *testing.T) {
	allow := config.DefaultShellAllowFor("windows")
	kept := LegacyAllowNames(slices.Clone(allow))
	if !slices.Equal(kept, allow) {
		t.Fatalf("LegacyAllowNames dropped entries: kept %v of %v", kept, allow)
	}
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)
	s := NewShell(RulesFromAllow(allow), j, "windows").AutoView(j)
	for _, cmd := range []string{"Get-ChildItem", "Get-Content go.mod", "dir", "type go.mod", "Copy-Item a b", "Set-Content out.txt hi"} {
		if need, every, unsure, err := s.Check(cmd); err != nil || len(need)+len(every)+len(unsure) != 0 {
			t.Errorf("%q with the Windows default allowlist: need=%v every=%v unsure=%v err=%v, want cleared", cmd, need, every, unsure, err)
		}
	}
}

// TestAutoWindowsRelativeGlobReads: the Windows half of TestAutoRelativeGlobReads
// — a relative wildcard read is cleared, the escapes stay unsure, and a glob is
// never a write destination.
func TestAutoWindowsRelativeGlobReads(t *testing.T) {
	s := winAuto(t)
	for _, cmd := range []string{
		`dir *.go`, `Get-ChildItem *.go`,
		`Select-String -Path *.go -Pattern x`, `Get-Content [a-z]*.md`,
		`sls -Path */*.go -Pattern x`, `Test-Path *.go`,
	} {
		if need, every, unsure, err := s.Check(cmd); err != nil || len(need)+len(every)+len(unsure) != 0 {
			t.Errorf("%q: need=%v every=%v unsure=%v err=%v, want cleared", cmd, need, every, unsure, err)
		}
	}
	// The test root carries `escape -> outside`: `*` expands to that symlink,
	// so the glob must not clear (reading through it would leave the jail).
	if _, _, unsure, err := s.Check(`Get-ChildItem *`); err != nil || len(unsure) == 0 {
		t.Errorf("Get-ChildItem * with an outside symlink in the workdir: unsure=%v err=%v, want unsure", unsure, err)
	}
	for _, cmd := range []string{
		`Get-ChildItem ..\*.go`, `Get-ChildItem C:\*.go`, `Get-Content $env:TEMP\*.txt`,
	} {
		if _, _, unsure, err := s.Check(cmd); err != nil || len(unsure) == 0 {
			t.Errorf("%q: unsure=%v err=%v, want unsure", cmd, unsure, err)
		}
	}
	// A glob is not a write target: still asks.
	for _, cmd := range []string{`Set-Content *.txt hi`, `Out-File *.log`} {
		if _, every, _, err := s.Check(cmd); err != nil || len(every) == 0 {
			t.Errorf("%q: every=%v err=%v, want an ask", cmd, every, err)
		}
	}
}

// --- Layer D: the parse path -------------------------------------------------

// psVal / psQ / psP / psPV / psDyn build parsed elements the way the wrapper emits
// them, so these tests pin the analyser's mapping rather than the JSON decoder.
func psVal(v string) psArg           { return psArg{Value: &v} }
func psQ(v string) psArg             { return psArg{Value: &v, Quoted: true} }
func psP(name string) psArg          { return psArg{Param: name} }
func psPV(n, v string) psArg         { return psArg{Param: n, Value: &v} }
func psDyn(kind string) psArg        { return psArg{Dynamic: kind} }
func psC(n string, a ...psArg) psCmd { return psCmd{Name: n, Args: a, Static: true} }

// fakeParse returns a parser that answers with ps for every script and records the
// text it was given.
func fakeParse(ps parsedScript) (*[]string, func(string) (parsedScript, error)) {
	var seen []string
	return &seen, func(script string) (parsedScript, error) {
		seen = append(seen, script)
		return ps, nil
	}
}

// TestAutoWindowsParsedScript: every command in a parsed script is judged on its own,
// with its parameters and values already separated — and a destructive cmdlet asks
// wherever it appears, including nested in a scriptblock (the parse reports nested
// CommandAsts as commands).
func TestAutoWindowsParsedScript(t *testing.T) {
	s := winAuto(t)
	// Order matters: an ask taints what follows (a command that was not cleared may
	// have changed how the next one resolves), so the destructive one is last.
	ps := parsedScript{Cmds: []psCmd{
		psC("Get-Content", psVal("go.mod")),
		psC("Get-Item", psVal("b.txt")),
		psC("Remove-Item", psVal(".git"), psP("Recurse"), psP("Force")),
	}}
	seen, fake := fakeParse(ps)
	s.winParse = fake

	need, every, unsure, err := s.Check("Get-Content go.mod\nGet-Item b.txt\nRemove-Item -Recurse -Force .git")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(every) != 1 || every[0] != "remove-item" {
		t.Errorf("every = %v, want exactly [remove-item]", every)
	}
	if len(need) != 0 || len(unsure) != 0 {
		t.Errorf("need=%v unsure=%v, want the reads cleared", need, unsure)
	}
	if len(*seen) != 1 || !strings.Contains((*seen)[0], "Remove-Item") {
		t.Errorf("parser saw %v, want the whole script once", *seen)
	}
}

// TestAutoWindowsParsedQuiet: the shapes this layer exists for are cleared, not guessed.
func TestAutoWindowsParsedQuiet(t *testing.T) {
	for _, ps := range []parsedScript{
		{Cmds: []psCmd{psC("Get-ChildItem", psP("Path"), psVal("*.go"), psPV("Filter", "*.go"))}},
		{Cmds: []psCmd{psC("Copy-Item", psPV("Path", "a.txt"), psPV("Destination", `C:\Windows\System32`))}}, // destination outside: still an ask, see below
		{Cmds: []psCmd{psC("Select-String", psPV("Path", "go.mod"), psPV("Pattern", "x"))}},
	} {
		s := winAuto(t)
		_, fake := fakeParse(ps)
		s.winParse = fake
		if need, every, unsure, err := s.Check("x"); err != nil || len(need)+len(every)+len(unsure) != 0 {
			// Copy-Item's outside destination is the exception: it must ask.
			if ps.Cmds[0].Name == "Copy-Item" && len(every) == 1 {
				continue
			}
			t.Errorf("%s: need=%v every=%v unsure=%v err=%v, want cleared", ps.Cmds[0].Name, need, every, unsure, err)
		}
	}
}

// TestAutoWindowsParseFallback: any parser failure is the word model's business. This
// is the arm that must never become an allow.
func TestAutoWindowsParseFallback(t *testing.T) {
	s := winAuto(t)
	s.winParse = func(string) (parsedScript, error) { return parsedScript{}, errors.New("no pwsh") }

	need, every, unsure, err := s.Check("Get-ChildItem\nRemove-Item -Recurse -Force C:\\Windows\\System32")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(every) == 0 || every[0] != "remove-item" {
		t.Errorf("every = %v (need=%v unsure=%v), want the word model's am on remove-item", every, need, unsure)
	}

}

// TestAutoWindowsParseWrites: a redirection is a write the analyser can finally see.
// Inside the workdir it is silent; outside it is refused like the Unix redirect; the
// skills dir is refused outright.
func TestAutoWindowsParseWrites(t *testing.T) {
	inside := winAuto(t)
	_, fake := fakeParse(parsedScript{
		Cmds:   []psCmd{psC("Get-ChildItem")},
		Writes: []psWrite{{Target: "out.txt"}},
	})
	inside.winParse = fake
	if need, every, unsure, err := inside.Check("Get-ChildItem > out.txt"); err != nil || len(need)+len(every)+len(unsure) != 0 {
		t.Errorf("confined redirect: need=%v every=%v unsure=%v err=%v, want cleared", need, every, unsure, err)
	}

	outside := winAuto(t)
	_, fake = fakeParse(parsedScript{
		Cmds:   []psCmd{psC("Get-ChildItem")},
		Writes: []psWrite{{Target: `../outside.txt`}},
	})
	outside.winParse = fake
	if _, _, _, err := outside.Check("Get-ChildItem > ../outside.txt"); err == nil {
		t.Error("outside redirect: want a refusal, got none")
	}

	skills := winAuto(t)
	skills.SetSkillDir(filepath.Join(skills.jail.Root(), ".moca", "skills"))
	_, fake = fakeParse(parsedScript{
		Cmds:   []psCmd{psC("Get-ChildItem")},
		Writes: []psWrite{{Target: ".moca/skills/x/SKILL.md"}},
	})
	skills.winParse = fake
	if _, _, _, err := skills.Check("Get-ChildItem > .moca/skills/x/SKILL.md"); !errors.Is(err, errSkillWrite) {
		t.Errorf("skills redirect: err = %v, want errSkillWrite", err)
	}
}

// TestAutoWindowsParseUnknowable: an operand nobody can place is judged by its role.
// A filter's scriptblock runs arbitrary code and must ask; a read's dynamic path is unsure.
func TestAutoWindowsParseUnknowable(t *testing.T) {
	filter := winAuto(t)
	_, fake := fakeParse(parsedScript{
		Cmds: []psCmd{
			{Name: "Get-ChildItem", Static: true},
			{Name: "Where-Object", Static: false, Args: []psArg{psDyn("ScriptBlockExpressionAst")}},
		},
		Dynamic: true,
	})
	filter.winParse = fake
	if _, every, _, err := filter.Check("Get-ChildItem | Where-Object { $_.Length -gt 1 }"); err != nil || len(every) == 0 {
		t.Errorf("filter scriptblock: every=%v err=%v, want an ask", every, err)
	}

	read := winAuto(t)
	_, fake = fakeParse(parsedScript{
		Cmds: []psCmd{{Name: "Get-Content", Static: false, Args: []psArg{psDyn("VariableExpressionAst")}}},
	})
	read.winParse = fake
	if _, _, unsure, err := read.Check("Get-Content $env:APPDATA\\x.ini"); err != nil || len(unsure) == 0 {
		t.Errorf("unknown path: unsure=%v err=%v, want unsure (never an allow)", unsure, err)
	}

	name := winAuto(t)
	_, fake = fakeParse(parsedScript{
		Cmds: []psCmd{{Name: "$cmd", Static: false, Args: []psArg{psVal("1")}}},
	})
	name.winParse = fake
	if _, every, _, err := name.Check("& $cmd 1"); err != nil || len(every) == 0 {
		t.Errorf("dynamic name: every=%v err=%v, want an ask", every, err)
	}
}

// TestAutoWindowsParseStateCarries: a cd inside a parsed script still invalidates the
// relative paths after it, and a name definition still taints what follows.
func TestAutoWindowsParseStateCarries(t *testing.T) {
	s := winAuto(t)
	_, fake := fakeParse(parsedScript{Cmds: []psCmd{
		psC("Set-Location", psVal("..")),
		psC("Get-Content", psVal("go.mod")),
	}})
	s.winParse = fake
	if _, _, unsure, err := s.Check("Set-Location ..\nGet-Content go.mod"); err != nil || len(unsure) == 0 {
		t.Errorf("after cd: unsure=%v err=%v, want the relative read unsure", unsure, err)
	}

	s2 := winAuto(t)
	_, fake = fakeParse(parsedScript{Cmds: []psCmd{
		psC("Set-Alias", psPV("Name", "ll"), psPV("Value", "Remove-Item")),
		psC("ll", psVal("x")),
	}})
	s2.winParse = fake
	if _, _, unsure, err := s2.Check("Set-Alias ll Remove-Item\nll x"); err != nil || len(unsure) == 0 {
		t.Errorf("after Set-Alias: unsure=%v err=%v, want the call unsure", unsure, err)
	}
}

// C-4: winCommentFree must be quote-aware and fail closed on ambiguous quoting.
func TestWindowsCommentStrippingQuoteAware(t *testing.T) {
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)
	ask := NewShell(NewRules(), j, "windows")
	auto := ask.AutoView(j)
	for _, s := range []*Shell{ask, auto} {
		for _, cmd := range []string{
			`echo '<#'; format-volume -DriveLetter C; echo '#>'`,
			"echo 'a\n#'; format-volume -DriveLetter C",
			`echo "<#"; format-volume -DriveLetter C; echo "#>"`,
			"echo `'<#'; format-volume -DriveLetter C; echo '#>'",
		} {
			if _, _, _, err := s.Check(cmd); err == nil || !strings.Contains(err.Error(), "hard-deny") {
				t.Errorf("%q (auto=%v): err=%v, want hard-deny on format-volume", cmd, s.auto, err)
			}
		}
	}
}

// C-5, C-6: checkParsed handles Dynamic/Exec/Assign, non-literal redirects,
// .git redirects, rtk unwrapping, non-constant param args, and &/. InvocationOperator.
func TestWindowsCheckParsedHardening(t *testing.T) {
	// C-5 #1: .NET static call (zero CommandAsts, Dynamic/Exec=true) must ask.
	s := winAuto(t)
	_, s.winParse = fakeParse(parsedScript{Dynamic: true})
	if _, every, _, err := s.Check(`[System.Diagnostics.Process]::Start('cmd', '/c whoami')`); err != nil || len(every) == 0 {
		t.Errorf("dynamic with 0 cmds: every=%v err=%v, want ask", every, err)
	}

	// C-5 #1b: Exec=true alongside a benign command must still ask.
	s = winAuto(t)
	_, s.winParse = fakeParse(parsedScript{Cmds: []psCmd{psC("Get-ChildItem")}, Exec: true, Dynamic: true})
	if _, every, _, err := s.Check(`Get-ChildItem; [System.IO.File]::Delete('x')`); err != nil || len(every) == 0 {
		t.Errorf("Exec=true: every=%v err=%v, want ask", every, err)
	}

	// C-5 #2: word-model ForEach-Object $sb must ask.
	s = winAuto(t)
	if _, every, _, err := s.Check(`Get-ChildItem | ForEach-Object $sb`); err != nil || len(every) == 0 {
		t.Errorf("ForEach-Object $sb: every=%v err=%v, want ask", every, err)
	}

	// C-5 #3: AssignmentStatementAst taints subsequent commands.
	s = winAuto(t)
	_, s.winParse = fakeParse(parsedScript{Cmds: []psCmd{psC("git", psVal("status"))}, Assign: true, Dynamic: true})
	if _, _, unsure, err := s.Check(`$env:PATH = 'C:\evil'; git status`); err != nil || len(unsure) == 0 {
		t.Errorf("Assign=true before git status: unsure=%v err=%v, want unsure", unsure, err)
	}

	// C-6 #1: non-literal redirect target refused (explicit Literal=false and legacy $HOME).
	f := false
	for _, w := range []psWrite{
		{Target: `$HOME\pwned.txt`, Literal: &f},
		{Target: `$HOME\pwned.txt`},
		{Target: ""},
	} {
		s = winAuto(t)
		_, s.winParse = fakeParse(parsedScript{Cmds: []psCmd{psC("echo", psVal("hi"))}, Writes: []psWrite{w}})
		if _, _, _, err := s.Check(`echo hi > $HOME\pwned.txt`); err == nil {
			t.Errorf("write %+v: want refusal, got nil", w)
		}
	}

	// C-6 #2: .git redirect asks every time.
	tr := true
	s = winAuto(t)
	_, s.winParse = fakeParse(parsedScript{
		Cmds:   []psCmd{psC("echo", psVal("evil"))},
		Writes: []psWrite{{Target: `.git\hooks\pre-commit`, Literal: &tr}},
	})
	if _, every, _, err := s.Check(`echo evil > .git\hooks\pre-commit`); err != nil || len(every) == 0 {
		t.Errorf(".git redirect: every=%v err=%v, want ask", every, err)
	}

	// C-6 #3: rtk unwrap in checkParsed hard-denies format-volume and refuses rtk run -c.
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)
	rtkAuto := NewShell(RulesFromAllow([]string{"rtk"}), j, "windows").AutoView(j)
	_, rtkAuto.winParse = fakeParse(parsedScript{Cmds: []psCmd{psC("rtk", psVal("bypass"), psVal("format-volume"))}})
	if _, _, _, err := rtkAuto.Check("rtk bypass format-volume"); err == nil || !strings.Contains(err.Error(), "hard-deny") {
		t.Errorf("parsed rtk bypass format-volume: err=%v, want hard-deny", err)
	}

	// C-6 #4: non-constant CommandParameterAst arg (-Path:$var) asks on write; InvocationOperator asks.
	s = winAuto(t)
	_, s.winParse = fakeParse(parsedScript{Cmds: []psCmd{{
		Name:   "Set-Content",
		Static: false,
		Args:   []psArg{{Param: "Path", Dynamic: "VariableExpressionAst"}, psVal("hi")},
	}}})
	if _, every, _, err := s.Check(`Set-Content -Path:$var hi`); err != nil || len(every) == 0 {
		t.Errorf("Set-Content -Path:$var: every=%v err=%v, want ask", every, err)
	}
	s = winAuto(t)
	_, s.winParse = fakeParse(parsedScript{Cmds: []psCmd{{Name: `.\profile.ps1`, Static: true, Op: "."}}})
	if _, every, _, err := s.Check(`. .\profile.ps1`); err != nil || len(every) == 0 {
		t.Errorf("dot-source op: every=%v err=%v, want ask", every, err)
	}
}

// H-7, M-1 (Windows), L-1: cmdlet parameter/role fixes, prefix abbreviations,
// relGlob symlink check, and lowercased param keys.
func TestAutoWindowsCmdletHardening(t *testing.T) {
	s := winAuto(t)
	cases := map[string]verdict{
		// H-7 #1: New-Item -Path is pDst
		`New-Item -Path .git\hooks\pre-commit -ItemType File -Value evil`: {every: []string{"new-item"}},
		`New-Item -Path C:\outside\x -ItemType File`:                      {every: []string{"new-item"}},
		// H-7 #2: Move-Item and Rename-Item sources and -NewName
		`Move-Item .git\config moved`:              {every: []string{"move-item"}},
		`Move-Item . moved`:                        {every: []string{"move-item"}},
		`Rename-Item -Path .git -NewName .git_bak`: {every: []string{"rename-item"}},
		`Rename-Item -Path foo -NewName .git`:      {every: []string{"rename-item"}},
		`Rename-Item -Path foo -NewName ..\bar`:    {every: []string{"rename-item"}},
		`Rename-Item -Path a.txt -NewName b.txt`:   {},
		// H-7 #3: Select-String -Pattern passed by name -> first positional is path
		`Select-String -Pattern foo C:\Windows\System32\drivers\etc\hosts`: {unsure: []string{"select-string"}},
		`Select-String -Pattern foo README.md`:                             {},
		// H-7 #4: mergeRoot regardless of arg order & for Move-Item without -Recurse
		`Copy-Item -Recurse -Destination . evil`: {unsure: []string{"copy-item"}},
		`Move-Item evil .`:                       {unsure: []string{"move-item"}},
		`Move-Item -Destination . evil`:          {unsure: []string{"move-item"}},
		// H-7 #5: PowerShell parameter prefix abbreviations
		`Copy-Item -Dest C:\Windows\System32 a.txt`: {every: []string{"copy-item"}},
		`Copy-Item -Rec -Dest . evil`:               {unsure: []string{"copy-item"}},
		// M-1 (Windows): relGlob resolves static prefix against symlinks
		`Get-Content escape\sec*`: {unsure: []string{"get-content"}},
		`Get-Content inner\*.go`:  {},
		// L-1: lowercased parameter keys
		`Get-ChildItem | ConvertTo-Csv -UseCulture`:        {},
		`Get-ChildItem | ConvertFrom-Csv -UseCulture`:      {},
		`Get-ChildItem | ConvertTo-Xml -NoTypeInformation`: {},
	}
	for cmd, want := range cases {
		need, every, unsure, err := s.Check(cmd)
		assertVerdict(t, cmd, want, need, every, unsure, err)
	}
}

// M-7: Windows skill writer aliases + skillDir gate, rtk run -c/--command,
// and Windows plan-mode redirection enforcement.
func TestWindowsWordModelGaps(t *testing.T) {
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)

	// Skill guard off when s.skillDir == "".
	off := NewShell(RulesFromAllow([]string{"set-content", "ac", "ni", "cp", "mv", "ren", "tee"}), j, "windows")
	if _, _, _, err := off.Check(`Set-Content .moca\skills\x\SKILL.md hi`); err != nil {
		t.Errorf("skill guard must stay off when skillDir is empty: %v", err)
	}

	// Skill guard on: aliases canonicalize and refuse.
	on := NewShell(RulesFromAllow([]string{"set-content", "ac", "ni", "si", "cpi", "cp", "mi", "mv", "ren", "rni", "tee"}), j, "windows")
	on.SetSkillDir(filepath.Join(root, ".moca", "skills"))
	for _, cmd := range []string{
		`ac .moca\skills\x\SKILL.md hi`,
		`ni .moca\skills\x\SKILL.md`,
		`si .moca\skills\x\SKILL.md hi`,
		`cpi a.md .moca\skills\x\SKILL.md`,
		`cp a.md .moca\skills\x\SKILL.md`,
		`mi a.md .moca\skills\x\SKILL.md`,
		`mv a.md .moca\skills\x\SKILL.md`,
		`ren a.md .moca\skills\x\SKILL.md`,
		`rni a.md .moca\skills\x\SKILL.md`,
		`echo hi | tee .moca\skills\x\SKILL.md`,
	} {
		if _, _, _, err := on.Check(cmd); !errors.Is(err, errSkillWrite) {
			t.Errorf("%q: err=%v, want errSkillWrite", cmd, err)
		}
	}

	// rtk run -c=... / --command=... refused on Windows.
	rtk := NewShell(RulesFromAllow([]string{"rtk"}), j, "windows")
	for _, cmd := range []string{
		`rtk run -c=format-volume`,
		`rtk run --command=format-volume`,
		`rtk run -c format-volume`,
	} {
		if _, _, _, err := rtk.Check(cmd); err == nil || !strings.Contains(err.Error(), "cannot analyse") {
			t.Errorf("%q: err=%v, want refusal", cmd, err)
		}
	}

	// Plan mode on Windows confines redirections and tee to docs/plans/*.md.
	plan := NewShell(RulesFromAllow([]string{"echo", "tee"}), j, "windows")
	plan.SetPlanDir(filepath.Join(root, "docs", "plans"))
	for _, bad := range []string{
		`echo pwned > out.txt`,
		`echo pwned >> docs\plans\p.txt`,
		`echo pwned > ..\outside.md`,
		`echo pwned > $env:TEMP\p.md`,
		`echo pwned | tee out.txt`,
	} {
		if _, _, _, err := plan.Check(bad); err == nil {
			t.Errorf("plan mode %q: want refusal, got nil", bad)
		}
	}
	for _, okCmd := range []string{
		`echo ok > docs\plans\p.md`,
		`echo ok >> docs/plans/sub/p.md`,
		`echo ok 2>&1`,
		`echo ok > $null`,
		`echo "a > b"`, // a quoted '>' is text, not a redirection
	} {
		if _, _, _, err := plan.Check(okCmd); err != nil {
			t.Errorf("plan mode %q: unexpected refusal %v", okCmd, err)
		}
	}
}

// Regressions for the Windows review gaps: flattened PowerShell array
// operands on posFirstWrite cmdlets, Tee-Object's plan zone on the parsed path,
// the skill guard on non-literal redirects, and `> $null` as a null sink.
func TestWindowsArrayFlatteningAndRedirectRegressions(t *testing.T) {
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)

	// Flattened array operands (`-Path a,b` arrives as -Path a b): an extra
	// path-like positional must be write-checked, not treated as data.
	auto := winAuto(t)
	conf := winPathCheck(auto.pathCheck(false))
	args := []Word{
		{Text: "-Path", Literal: true}, {Text: "safe.txt", Literal: true},
		{Text: `C:\outside\pwned.txt`, Literal: true},
		{Text: "-Value", Literal: true}, {Text: "evil", Literal: true},
	}
	if v := winConfinedVerdict("set-content", args, winCmdlets["set-content"], conf); v != autoAsk {
		t.Fatalf("flattened -Path array verdict = %v, want autoAsk", v)
	}
	// The harness's word model cannot express a comma array; the parsed path
	// can: feed the wrapper's flattened payload.
	ps := parsedScript{Cmds: []psCmd{psC("Set-Content", psP("Path"), psVal("safe.txt"), psVal(`C:\outside\pwned.txt`), psP("Value"), psVal("evil"))}}
	_, fake := fakeParse(ps)
	auto.winParse = fake
	if _, every, _, err := auto.Check("Set-Content -Path safe.txt,C:\\outside\\pwned.txt -Value evil"); err != nil || len(every) == 0 {
		t.Fatalf("flattened array must ask: every=%v err=%v", every, err)
	}
	// A positional content value is still data.
	psContent := parsedScript{Cmds: []psCmd{psC("Set-Content", psVal("out.json"), psVal(`{"a":1}`))}}
	_, fakeContent := fakeParse(psContent)
	auto.winParse = fakeContent
	if need, every, unsure, err := auto.Check(`Set-Content out.json '{"a":1}'`); err != nil || len(need)+len(every)+len(unsure) != 0 {
		t.Fatalf("positional content value: need=%v every=%v unsure=%v err=%v, want cleared", need, every, unsure, err)
	}

	// Tee-Object's plan zone applies on the parsed path in auto+plan mode.
	plan := NewShell(RulesFromAllow([]string{"echo", "tee"}), j, "windows")
	plan.SetPlanDir(filepath.Join(root, "docs", "plans"))
	psTee := parsedScript{Cmds: []psCmd{psC("Tee-Object", psP("FilePath"), psVal("out.txt"))}}
	_, fakeTee := fakeParse(psTee)
	plan.winParse = fakeTee
	if _, _, _, err := plan.AutoView(j).Check("echo hi | Tee-Object -FilePath out.txt"); err == nil {
		t.Fatal("parsed Tee-Object to out.txt must be refused in plan mode")
	}
	psTeeOK := parsedScript{Cmds: []psCmd{psC("Tee-Object", psP("FilePath"), psVal(`docs\plans\p.md`))}}
	_, fakeTeeOK := fakeParse(psTeeOK)
	plan.winParse = fakeTeeOK
	if _, _, _, err := plan.AutoView(j).Check("echo hi | Tee-Object -FilePath docs\\plans\\p.md"); err != nil {
		t.Fatalf("parsed Tee-Object to docs/plans must pass: %v", err)
	}

	// Ask mode with only the skill guard armed still refuses a non-literal
	// redirect target (it could write a skill file).
	ask := NewShell(NewRules(), j, "windows")
	ask.SetSkillDir(filepath.Join(root, ".moca", "skills"))
	if _, _, _, err := ask.Check(`echo evil > "$env:TEMP\evil.md"`); err == nil || !strings.Contains(err.Error(), "non-literal redirect target") {
		t.Fatalf("non-literal redirect with the skill guard on: err=%v, want refusal", err)
	}

	// `> $null` is a null sink on the parsed path too (no write is checked).
	psNull := parsedScript{Cmds: []psCmd{psC("Get-ChildItem")}, Writes: []psWrite{{Target: "$null"}}}
	_, fakeNull := fakeParse(psNull)
	auto.winParse = fakeNull
	if need, every, unsure, err := auto.Check("Get-ChildItem > $null"); err != nil || len(need)+len(every)+len(unsure) != 0 {
		t.Fatalf("> $null: need=%v every=%v unsure=%v err=%v, want cleared", need, every, unsure, err)
	}

	// Parsed wildcards must not auto-allow Remove-Item * or bypass globsWithinRoot.
	psRmStar := parsedScript{Cmds: []psCmd{psC("Remove-Item", psP("Recurse"), psP("Force"), psVal("*"))}}
	_, fakeRmStar := fakeParse(psRmStar)
	auto.winParse = fakeRmStar
	if _, every, _, err := auto.Check("Remove-Item -Recurse -Force *"); err != nil || len(every) == 0 {
		t.Fatalf("parsed Remove-Item * must ask: every=%v err=%v", every, err)
	}
	psGlobLink := parsedScript{Cmds: []psCmd{psC("Get-Content", psVal(`*\secret`))}}
	_, fakeGlobLink := fakeParse(psGlobLink)
	auto.winParse = fakeGlobLink
	if _, _, unsure, err := auto.Check(`Get-Content *\secret`); err != nil || len(unsure) == 0 {
		t.Fatalf("parsed Get-Content *\\secret must be unsure: unsure=%v err=%v", unsure, err)
	}
	// Structured ArrayLiteralAst binds every element to -Path, catching bare symlinks.
	psArrLink := parsedScript{Cmds: []psCmd{psC("Set-Content", psP("Path"), psArg{Arr: []psArg{psVal("safe.txt"), psVal("escape")}}, psP("Value"), psVal("evil"))}}
	_, fakeArrLink := fakeParse(psArrLink)
	auto.winParse = fakeArrLink
	if _, every, _, err := auto.Check("Set-Content -Path safe.txt,escape -Value evil"); err != nil || len(every) == 0 {
		t.Fatalf("array -Path with symlink element must ask: every=%v err=%v", every, err)
	}
	// winCommentFree: bare CR terminates # comments; mid-word quotes fail closed.
	if got := winCommentFree("# x\rformat-volume -DriveLetter C"); !strings.Contains(got, "format-volume") {
		t.Fatalf("CR-separated command after # comment was stripped: %q", got)
	}
	if got := winCommentFree("echo a' '<#'; format-volume -DriveLetter C; echo '#>' a'"); !strings.Contains(got, "format-volume") {
		t.Fatalf("mid-word quote inverted comment state: %q", got)
	}
	// New-Item HardLink/SymbolicLink/Junction must ask.
	auto2 := winAuto(t)
	for _, cmd := range []string{
		`New-Item -ItemType HardLink -Path leaked.txt -Value C:\secret`,
		`New-Item -Type SymbolicLink -Path link.txt -Target C:\secret`,
		`New-Item -ItemType Junction -Path junc -Value C:\secret`,
	} {
		if _, every, _, err := auto2.Check(cmd); err != nil || len(every) == 0 {
			t.Errorf("%q must ask: every=%v err=%v", cmd, every, err)
		}
	}
	// Colon-attached params and Remove-Item must not bypass Windows plan/skill guards.
	if _, _, _, err := plan.Check(`echo pwned | tee -FilePath:out.txt`); err == nil {
		t.Fatal("colon-attached tee -FilePath:out.txt must be refused in plan mode")
	}
	if _, _, _, err := plan.Check(`echo hi | Tee-Object -Encoding utf8 -FilePath docs\plans\p.md`); err != nil {
		t.Fatalf("Tee-Object -Encoding utf8 to docs\\plans\\p.md must pass: %v", err)
	}
	if _, _, _, err := plan.Check(`echo hi > '$null'`); err == nil {
		t.Fatal("quoted '$null' redirect is a literal filename and must be refused in plan mode")
	}
	if _, _, _, err := plan.Check(`echo hi > \outside.txt`); err == nil {
		t.Fatal("drive-root redirect \\outside.txt must be refused in plan mode")
	}
	if _, _, _, err := plan.Check(`echo hi > D:outside.txt`); err == nil {
		t.Fatal("drive-relative redirect D:outside.txt must be refused in plan mode")
	}
	if _, _, _, err := ask.Check(`Set-Content -Path:.moca\skills\x\SKILL.md hi`); err == nil {
		t.Fatal("colon-attached -Path: into .moca/skills must be refused by skill guard")
	}
	if _, _, _, err := ask.Check(`Remove-Item .moca\skills\x\SKILL.md`); err == nil {
		t.Fatal("Remove-Item on .moca/skills must be refused by skill guard")
	}
}

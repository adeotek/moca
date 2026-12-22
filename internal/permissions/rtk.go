package permissions

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// rtk subcommand classes, captured from `rtk --help` and `rtk <sub> --help`
// (rtk 1.4.0, 2026-12-22, linuxbrew install; 1.3.0 captured 2026-12-15;
// 1.2.1 captured 2026-11-21; 1.2.0 captured 2026-11-13; first captured on
// 0.51.0, 2026-10-06), plus
// execution probes:
// `rtk test echo x` and `rtk test -- echo x` both run the command directly;
// `rtk err`, `rtk summary` and `rtk run` take the command as the first
// positional word; `rtk run -c` and `--shell` take a shell command string;
// `rtk test` (bare) errors with "command is required"; `rtk find … -exec …`
// forwards execution. `--shell` AFTER the command word is passed through as
// literal argv of the wrapped command (spy-probed 2026-10-06 — review pass 2
// H1 did not reproduce); the string-executing shape is the option-before-
// command form, refused below. Re-check when bumping the rtk version the
// seeded skill documents.
//
// The 1.1.0 re-check (2026-10-27) changed no class: every subcommand the two
// maps name still exists and still executes nothing / the same word, and
// `run -c|--command` plus `<runner> --shell` are still the string forms. 1.1.0
// adds proxy subcommands (glab, aws, psql, pnpm, dotnet, oc, wget, mvn, mvnd,
// gradlew) which fall into the generic rule below by design — the wrapped tool
// must be allowlisted — and authoring subcommands (pipeline: add/promote write
// filter files; plugins: new/build write a crate and install a binary) which
// are likewise left out of rtkSelf so they ask instead of running silently.
// tasks/methods are read-only today (`list` only) but stay fail-closed too: a
// later `tasks run` would otherwise inherit rtkSelf's silence.
//
// The 1.2.0 re-check (2026-11-13) moved one class: `bypass` — 1.1.0's
// `proxy`, renamed, with `proxy` kept as a deprecated alias that behaves
// identically (`rtk bypass echo hi` and `rtk proxy echo hi` both run it) —
// joins rtkRun. Left on the generic rule it would be classified as a command
// named `bypass`, so an allowlist rule for the subcommand rather than for the
// tool it wraps would launder whatever it runs. `bypass` has no
// command-string option (`--skip-env` is its only flag and is skipped above),
// so the string refusal does not apply to it. Everything else classifies as
// before: the expanded proxy and runner set (cargo, npm, pip, uv, go, pytest,
// tsc, jest, ruff, …) stays on the generic rule — the wrapped tool must be
// allowlisted — and the configuration/authoring subcommands stay out of
// rtkSelf.
//
// The 1.2.1 re-check (2026-11-21) changed no class: 1.2.1 is a bugfix release
// (cargo prefix routing, proxy request bounds and relaunch, hook integrity),
// every name in the two maps still exists and still runs nothing user-named or
// the same first word, `bypass`/`proxy` still execute their positional
// command, and no new subcommand joined a self class — `llm-proxy` launches a
// daemon and stays on the generic rule, so its word must be allowlisted.
//
// The 1.3.0 re-check (2026-12-15) changed no class: `rtk --help` against the
// 1.2.1 binary's list adds exactly one subcommand, `nix` (nix search is
// filtered, every other nix command passes through) — a native-binary proxy
// like ls/grep/cargo, so it stays on the generic rule and `nix` itself must
// be allowlisted. The 1.3.0 release (2026-11-30) otherwise adds pipeline
// filters (terraform, nix, ansible, opentofu) and recall tracking, neither a
// subcommand. Every name in the two maps still exists and still runs nothing
// user-named or the same first word.
//
// The 1.4.0 re-check (2026-12-22) changed no class: the full `rtk --help`
// text is byte-identical to the 1.3.0 binary's, so no subcommand was added,
// renamed or removed; the 1.4.0 release (2026-12-16) is the `init` guided
// agent/pipeline menu, telemetry/tracking internals and bug fixes (jest,
// jj, log, pipeline status, proxy TLS, search passthrough, vitest), none a
// subcommand or a class change. Execution probes re-run: `rtk run -c
// 'echo S'` prints S, `rtk test echo A --shell` prints `A --shell`, `rtk
// test -- echo HI` prints HI. Every name in the two maps still exists and
// still runs nothing user-named or the same first word.
//
// The analyser's contract (§7/§10): `rtk <cmd>` is unwrapped like env/time —
// the wrapped command passes the same analysis — and rtk itself must be
// allowlisted. The two maps below are the special classes; for every other
// subcommand the sub word itself is the wrapped command name (`rtk git …` →
// git, `rtk docker …` → docker, `rtk tsc …` → tsc), including unknown words —
// a typo or a subcommand newer than this table fails closed as a command
// that must be allowlisted.

var (
	// rtkSelf: rtk's own read-only machinery — it runs no other program and
	// changes no configuration. Allowed as plain `rtk`.
	//
	// Deliberately NOT here, so the sub word is classified as a wrapped
	// command name like any other (review pass 3):
	//   - native-binary proxies — ls, tree, find, grep, rg, ast-grep, wc,
	//     diff. rtk forwards their flags to the real tool (`rtk find … -exec
	//     …` executes, `rg --pre`, `ast-grep -U`, `tree -o` write or run), so
	//     they must pass the user's allowlist exactly as when run directly;
	//   - rtk subcommands that write configuration or other agents' hook
	//     files — init, config, trust, untrust, learn, telemetry — so they
	//     ask once instead of running silently.
	rtkSelf = map[string]bool{
		"gain": true, "help": true, "verify": true, "discover": true,
		"session": true, "cc-economics": true, "hook": true, "hook-audit": true,
		"recall": true, "rewrite": true, "pipe": true,
		"read": true, "json": true, "deps": true, "log": true, "env": true, "smart": true,
	}

	// rtkRun: the first positional word (or the word after `--`) is a command
	// to execute — `rtk test go test ./...`, `rtk err npm …`, `rtk summary …`,
	// `rtk run ./tool …`, `rtk bypass curl …` (1.2.0's rename of `proxy`,
	// which stays as an alias).
	rtkRun = map[string]bool{"test": true, "err": true, "summary": true, "bypass": true, "proxy": true, "run": true}
)

// rtkTarget consumes the words after `rtk` at args[i] and returns the index
// of the word rtk will run. rtk's own flags are value-less and only accepted
// before the subcommand (-v/--verbose, --ultra-compact, --skip-env,
// -h/--help, -V/--version), so leading flag words are skipped. self=true
// means rtk runs nothing user-named. Fails closed: a non-literal word, a
// shell command string, or an unknown option refuses the whole command.
func rtkTarget(args []*syntax.Word, i int) (next int, self bool, err error) {
	sub, j, err := rtkSub(args, i)
	if err != nil {
		return 0, false, err
	}
	if j < 0 {
		return 0, true, nil
	}
	// Subcommand classes are looked up case-insensitively — `rtk PROXY …`
	// and `RTK proxy …` must not skip the unwrap (review F2/M3); the
	// wrapped word itself keeps its original spelling for classification.
	lsub := strings.ToLower(sub)
	switch {
	case rtkSelf[lsub]:
		return 0, true, nil
	case rtkRun[lsub]:
		return rtkRunTarget(args, j, lsub)
	}
	return j, false, nil // the sub word is itself the wrapped command name
}

// rtkSub returns rtk's subcommand word (the first non-flag word after rtk
// and its leading flags), or -1 when there is none.
func rtkSub(args []*syntax.Word, i int) (sub string, j int, err error) {
	for j = i + 1; j < len(args); j++ {
		w, ok := wordLit(args[j])
		if !ok {
			return "", 0, errNonLiteral
		}
		if !strings.HasPrefix(w, "-") {
			return w, j, nil
		}
	}
	return "", -1, nil
}

// rtkRunTarget finds the command word after a runner subcommand (`test`,
// `err`, `summary`, `bypass`/`proxy`, `run`). rtk's value-less flags are
// skipped, `--` ends option parsing, and a command-string option
// (`-c`/`--command` on run, `--shell`) or an unknown option refuses the whole
// command — the analyser cannot see inside a shell string, and guessing at an
// unknown option could misplace the command word. self=true means nothing was
// left to run (rtk itself errors out, e.g. "command is required").
func rtkRunTarget(args []*syntax.Word, i int, sub string) (int, bool, error) {
	for j := i + 1; j < len(args); {
		w, ok := wordLit(args[j])
		if !ok {
			return 0, false, errNonLiteral
		}
		switch {
		case w == "--":
			if j+1 < len(args) {
				// An option-shaped word after `--` is not a command name;
				// refusing beats blessing a `-c`/`--shell`-shaped literal as
				// an allowlistable command (review F4/M2).
				if nw, ok := wordLit(args[j+1]); ok && strings.HasPrefix(nw, "-") {
					return 0, false, fmt.Errorf("cannot analyse `rtk %s -- %s`: the word after `--` is option-shaped; run the command without the option", sub, nw)
				}
				return j + 1, false, nil
			}
			return 0, true, nil
		case w == "--ultra-compact" || w == "--skip-env" || w == "-h" || w == "--help":
			j++
		case rtkShellString(sub, w):
			return 0, false, fmt.Errorf("cannot analyse `rtk %s %s`: it runs a shell command string; run the command without the option", sub, w)
		case strings.HasPrefix(w, "-"):
			return 0, false, fmt.Errorf("cannot analyse `rtk %s` option %q; run the command without the option", sub, w)
		default:
			return j, false, nil
		}
	}
	return 0, true, nil
}

// rtkShellString reports whether w is an option that takes a shell command
// string instead of argv: `-c`/`--command` on `rtk run`, `--shell` on the
// runners that have it.
func rtkShellString(sub, w string) bool {
	if sub != "proxy" && (w == "--shell" || strings.HasPrefix(w, "--shell=")) {
		return true
	}
	if sub != "run" {
		return false
	}
	return strings.HasPrefix(w, "-c") || w == "--command" || strings.HasPrefix(w, "--command=")
}

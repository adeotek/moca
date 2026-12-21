package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/skills"
)

func exitFor(ctx context.Context, err error) int {
	var ee *config.EnvError
	switch {
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		return exitInterrupted
	case errors.Is(err, provider.ErrInvalidGrant) || errors.Is(err, provider.ErrInvalidClient):
		// The session/registration is unusable: a usage error the user
		// fixes with `moca login` (or logout + login), not a runtime bug.
		return exitUsage
	case errors.As(err, &ee):
		return exitUsage
	default:
		return exitRuntime
	}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// trimToolName keeps a summary that already names its tool from printing the
// name twice ("▸ codemode codemode: program ok"): the line owns the prefix.
func trimToolName(name, summary string) string {
	return strings.TrimPrefix(summary, name+": ")
}

// resolveResume maps --resume <id8|last> / --continue to a session file path;
// "" means a fresh session.
func resolveResume(o Options, wd string) (string, error) {
	if o.Resume == "" && !o.Continue {
		return "", nil
	}
	dir := filepath.Join(config.DataDir(), "sessions")
	if o.Continue {
		return session.FindForWorkdir(dir, wd)
	}
	path, err := session.Find(dir, o.Resume, wd)
	if err != nil {
		return "", err
	}
	// A session resumes only in its own workdir: the trust decision, the
	// project rules and `!` all belong to the cwd (checked again by
	// agent.Resume for every caller).
	if !session.InWorkdir(path, wd) {
		return "", fmt.Errorf("session %s belongs to another directory (%s); cd there and run moca --resume %s", o.Resume, session.WorkdirOf(path), o.Resume)
	}
	return path, nil
}

func runOneShot(ctx context.Context, o Options, cfg config.Config, stdout, stderr io.Writer) int {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "moca:", err)
		return exitRuntime
	}
	resumePath, err := resolveResume(o, wd)
	if err != nil {
		fmt.Fprintln(stderr, "moca:", err)
		return exitUsage
	}
	var turnText strings.Builder
	var lastStop llm.StopReason
	emit := func(e agent.Event) {
		switch e := e.(type) {
		case agent.TextDelta:
			turnText.WriteString(e.Text)
		case agent.StreamReset:
			turnText.Reset()
		case agent.TurnEnd:
			lastStop = e.Stop
			if e.Stop == llm.StopToolUse && turnText.Len() > 0 {
				fmt.Fprintln(stderr, "  "+strings.ReplaceAll(strings.TrimSpace(turnText.String()), "\n", "\n  "))
			}
			turnText.Reset()
		case agent.ToolEnd:
			if e.Result.IsError {
				fmt.Fprintf(stderr, "✗ %s %s\n", e.Call.Name, firstLine(e.Result.Content))
			} else {
				fmt.Fprintf(stderr, "▸ %s %s\n", e.Call.Name, trimToolName(e.Call.Name, e.Result.Summary))
			}
		case agent.Retry:
			fmt.Fprintf(stderr, "retry %d/%d · %s\n", e.Notice.Attempt, e.Notice.Max, e.Notice.Wait.Round(1e8))
		case agent.Warning:
			fmt.Fprintf(stderr, "warning: %s\n", e.Text)
		case agent.ContextPressure:
			fmt.Fprintf(stderr, "context pressure: %d/%d tokens (trigger %d)\n", e.Input, e.Ceiling, e.Threshold)
		case agent.Note:
			fmt.Fprintf(stderr, "note: %s\n", e.Text)
		}
	}
	trustMode := modeWithoutProject(o, cfg)
	trusted := trustMode == "yolo"
	if o.Approve != nil {
		trusted = *o.Approve
	}
	if trusted {
		// Project rules and defaultMode join in; a project file that does
		// not parse is a config error (exit 2) for a trusted workdir only.
		p, err := config.LoadProject(wd)
		if err != nil {
			fmt.Fprintln(stderr, "moca:", err)
			return exitUsage
		}
		cfg.Project = p
	}
	mode, plan := o.ResolveMode(cfg)
	slog.Info("mode", "mode", mode, "plan", plan) // final: after the project layer (§13.5)
	switch mode {
	case "yolo":
		fmt.Fprintln(stderr, "yolo mode: all permission checks are off")
	case "auto":
		fmt.Fprintln(stderr, "auto mode: safe actions run, risky ones are refused (no one to ask)")
	}
	if plan {
		fmt.Fprintln(stderr, "plan mode: write/edit and shell redirects reach only docs/plans/")
	}
	var a *agent.Agent
	so := agent.StartOptions{Config: cfg, Workdir: wd, Effort: o.Effort, Model: o.Model,
		Trusted: trusted, Mode: agent.PermMode(mode), Plan: plan, Codemode: o.Codemode, Emit: emit, Slug: oneShotSlug(o), ConfigPath: o.ConfigPath,
		Headless: true}
	if resumePath != "" {
		a, err = agent.Resume(so, resumePath)
	} else {
		a, err = agent.Start(so)
	}
	if err != nil {
		fmt.Fprintln(stderr, "moca:", err)
		var se *agent.StartError
		if errors.As(err, &se) {
			return exitRuntime
		}
		return exitUsage
	}
	defer a.Close()
	// -p is a headless surface: it never runs the TUI's ParseInput, so a
	// leading /name is expanded here with the same rule ACP uses (a second
	// copy of that rule is how the two drifted apart). Unknown words stay
	// text — "/etc/hosts is wrong" is a message, not a typo to reject.
	var pdirs []skills.Dir
	if trusted {
		pdirs = append(pdirs, skills.Dir{Path: filepath.Join(wd, ".moca", "prompts"), Source: "project"})
	}
	pdirs = append(pdirs, skills.Dir{Path: config.PromptsDir(), Source: "global"})
	msg, name, kind := skills.ExpandCommand(o.Prompt, skills.LoadPrompts(pdirs), a.Skills())
	switch kind {
	case skills.ExpandSkill:
		fmt.Fprintf(stderr, "note: /%s → the %s skill\n", name, name)
	case skills.ExpandTemplate:
		fmt.Fprintf(stderr, "note: /%s → template\n", name)
	}
	var out agent.Outcome
	switch {
	case o.Execute != "":
		out, err = a.RunPlan(ctx, o.Execute, msg)
	case kind == skills.ExpandRemember:
		// `/remember` is the TUI's command, reserved on every headless surface
		// through the shared expansion rule: the rule text is the user's own
		// and Agent.Remember owns every refusal (empty rule, plan, switch off),
		// so a user template named `remember` can never shadow it (§3).
		_, rule := skills.SplitCommand(strings.TrimSpace(o.Prompt))
		fmt.Fprintln(stderr, "note: /remember → recording a project rule")
		out, err = a.Remember(ctx, rule)
	default:
		out, err = a.Run(ctx, msg)
	}
	u, cost := a.Totals()
	defer fmt.Fprintf(stderr, "tokens %d/%d · $%.4f\n", u.Input+u.CacheRead+u.CacheWrite, u.Output, cost)
	if err != nil {
		fmt.Fprintln(stderr, "moca:", err)
		return exitFor(ctx, err)
	}
	fmt.Fprintln(stdout, out.Text)
	if out.MaxSteps || out.Stuck || out.Budget {
		return exitMaxSteps
	}
	// Phase-1 contract kept: a final turn cut off at the token limit or
	// refused by the model is not a success (the partial text is printed).
	switch lastStop {
	case llm.StopLength:
		fmt.Fprintln(stderr, "moca: response truncated (token limit reached)")
		return exitRuntime
	case llm.StopRefusal:
		fmt.Fprintln(stderr, "moca: model refused to answer")
		return exitRuntime
	}
	return exitOK
}

// oneShotSlug names the session file: the prompt, or for execute the plan.
func oneShotSlug(o Options) string {
	if o.Execute != "" {
		return session.Slug("execute " + strings.TrimSuffix(filepath.Base(o.Execute), filepath.Ext(o.Execute)))
	}
	return session.Slug(o.Prompt)
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/mcp"
	"github.com/adeotek/moca/internal/provider"
)

// runMCP dispatches `moca mcp import [--yes]` and `moca mcp index`. Neither
// needs a model: they run before the model check in run().
func runMCP(ctx context.Context, o Options, cfg config.Config, cfgPath string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(o.Sub) < 2 {
		fmt.Fprintln(stderr, "usage: moca mcp import [--yes] | moca mcp index")
		return exitUsage
	}
	switch o.Sub[1] {
	case "import":
		return runMCPImport(ctx, o, cfg, cfgPath, stdin, stdout, stderr)
	case "index":
		if len(o.Sub) > 2 {
			fmt.Fprintln(stderr, "usage: moca mcp index")
			return exitUsage
		}
		return runMCPIndex(ctx, cfg, stdout, stderr)
	}
	fmt.Fprintf(stderr, "moca: unknown mcp subcommand %q\n", o.Sub[1])
	return exitUsage
}

func runMCPImport(ctx context.Context, o Options, cfg config.Config, cfgPath string, stdin io.Reader, stdout, stderr io.Writer) int {
	yes := false
	for _, a := range o.Sub[2:] {
		if a == "--yes" {
			yes = true
		} else {
			fmt.Fprintln(stderr, "usage: moca mcp import [--yes]")
			return exitUsage
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "moca:", err)
		return exitRuntime
	}
	home, _ := os.UserHomeDir()
	srcs := mcp.DiscoverSources(home, wd)
	if len(srcs) == 0 {
		fmt.Fprintln(stdout, "no Claude Code, OpenCode or Pi MCP configs found")
		return exitOK
	}
	adds, vars, notes := mcp.Plan(srcs, cfg.MCP.Servers, wd)
	names := slices.Sorted(maps.Keys(adds))
	if len(names) == 0 {
		fmt.Fprintln(stdout, "nothing to import")
	} else {
		fmt.Fprintf(stdout, "will add %d server(s) to %s:\n\n", len(names), cfgPath)
		for _, name := range names {
			b, _ := json.MarshalIndent(adds[name], "  ", "  ")
			fmt.Fprintf(stdout, "  %s:\n  %s\n\n", name, b)
		}
		if len(vars) > 0 {
			fmt.Fprintln(stdout, "secrets were replaced by env: references — set these before the servers can start,")
			fmt.Fprintf(stdout, "either by exporting them or as KEY=VALUE lines in %s:\n", config.DotEnvFile())
			for _, v := range vars {
				fmt.Fprintf(stdout, "  export %s=<value of %s from the %s config>\n", v.Name, v.Key, v.Tool)
			}
			fmt.Fprintln(stdout)
		}
	}
	if len(notes) > 0 {
		fmt.Fprintln(stdout, "notes:")
		for _, n := range notes {
			fmt.Fprintln(stdout, "  "+n)
		}
	}
	if len(names) == 0 {
		return exitOK
	}
	if !yes {
		ok, cancelled := confirm(ctx, stdin, fmt.Sprintf("write %d server(s) to %s? [y/N] ", len(names), cfgPath), stdout)
		if cancelled {
			return exitInterrupted
		}
		if !ok {
			fmt.Fprintln(stdout, "aborted")
			return exitOK
		}
	}
	added, kept := 0, 0
	for _, name := range names {
		b, err := json.Marshal(adds[name])
		if err != nil {
			fmt.Fprintln(stderr, "moca:", err)
			return exitRuntime
		}
		ok, err := config.SetObjectEntry(cfgPath, []string{"mcp", "servers"}, name, string(b))
		if err != nil {
			fmt.Fprintf(stderr, "moca: %s: %v\n", name, err)
			return exitRuntime
		}
		if ok {
			added++
		} else {
			kept++
			fmt.Fprintf(stdout, "  %s: already present, kept\n", name)
		}
	}
	if kept > 0 {
		fmt.Fprintf(stdout, "wrote %d server(s) to %s (%d already present, kept)\n", added, cfgPath, kept)
	} else {
		fmt.Fprintf(stdout, "wrote %d server(s) to %s\n", added, cfgPath)
	}
	return exitOK
}

func confirm(ctx context.Context, stdin io.Reader, prompt string, stdout io.Writer) (ok, cancelled bool) {
	if ctx.Err() != nil {
		return false, true
	}
	if stdin == nil {
		return false, false
	}
	fmt.Fprint(stdout, prompt)
	line, err := provider.NewLineReader(stdin).Next(ctx.Done())
	if ctx.Err() != nil || errors.Is(err, provider.ErrLineAbandoned) {
		return false, true
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, false
	}
	return false, false
}

func runMCPIndex(ctx context.Context, cfg config.Config, stdout, stderr io.Writer) int {
	if len(cfg.MCP.Servers) == 0 {
		fmt.Fprintln(stdout, "no MCP servers configured")
		return exitOK
	}
	ix, _ := mcp.LoadIndex(filepath.Join(config.DataDir(), "mcp-index.json"))
	mgr := mcp.NewManager(cfg.MCP.Servers, time.Duration(cfg.MCP.IdleTimeout)*time.Second, ix, mcp.Options{BaseEnv: os.Environ()})
	defer mgr.Close()
	counts, errs := mgr.IndexAll(ctx)
	code := exitOK
	for _, name := range mgr.Servers() {
		if err := errs[name]; err != nil {
			fmt.Fprintf(stderr, "moca: %s: %v\n", name, err)
			code = exitRuntime
			continue
		}
		if n, ok := counts[name]; ok {
			fmt.Fprintf(stdout, "%s: %d tools\n", name, n)
		}
	}
	if ctx.Err() != nil {
		return exitInterrupted
	}
	return code
}

//go:build ignore

// Command direct is the `v4-bulk` reference solution through the direct tools.
// The `ignore` tag keeps it out of `go list ./...` and the product's package
// count; run it explicitly:
//
//	go run test/evals/v4-bulk/ref/direct.go <worktree>
//
// Every mutation goes through the product's own builtin `write` tool (read
// guard, mode preservation, registry semantics) after a `read` of that exact
// path, the route the model takes through the ordinary eight-tool surface. It
// exists to prove
// the frozen fixture is solvable twice — once as a script (ref/script.py) and
// once through the direct route — with byte-identical trees.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/adeotek/moca/internal/tools"
)

type rootChecker struct{ root string }

func (c rootChecker) Resolve(path string, write bool) (string, error) {
	p := path
	if !filepath.IsAbs(p) {
		p = filepath.Join(c.root, p)
	}
	p = filepath.Clean(p)
	if !strings.HasPrefix(p, c.root) {
		return "", fmt.Errorf("%s is outside the workdir", p)
	}
	return p, nil
}

var (
	image    = regexp.MustCompile(`(?m)^(image: ghcr\.io/acme/[a-z0-9-]+:)(\S+)$`)
	replicas = regexp.MustCompile(`(?m)^replicas: (\d+)$`)
)

type release struct {
	Rollout struct {
		Stage string `json:"stage"`
	} `json:"rollout"`
	Stages   map[string][]string `json:"stages"`
	Services map[string]struct {
		Version  string `json:"version"`
		Replicas int    `json:"replicas"`
		Mode     string `json:"mode"`
	} `json:"services"`
}

func run(ctx context.Context, byName map[string]tools.Tool, env *tools.Env, name string, args map[string]any) (tools.Result, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return tools.Result{}, err
	}
	r := byName[name].Run(ctx, env, b)
	if r.IsError {
		return r, fmt.Errorf("%s %v: %s", name, args["path"], r.Content)
	}
	return r, nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: direct <worktree>")
		os.Exit(2)
	}
	root, err := filepath.Abs(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx := context.Background()
	byName := map[string]tools.Tool{}
	for _, t := range tools.Builtins() {
		byName[t.Spec().Name] = t
	}
	env := &tools.Env{Root: root, Paths: rootChecker{root}, Reads: tools.NewReadTracker()}

	raw, err := os.ReadFile(filepath.Join(root, "releases.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var rel release
	if err := json.Unmarshal(raw, &rel); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	active := rel.Stages[rel.Rollout.Stage]

	var targets []string
	reps := map[string]int{}
	for _, name := range active {
		if _, ok := rel.Services[name]; !ok {
			continue
		}
		body, err := os.ReadFile(filepath.Join(root, "services", name, "service.yaml"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		m := replicas.FindSubmatch(body)
		if m == nil {
			continue
		}
		n := 0
		fmt.Sscanf(string(m[1]), "%d", &n)
		if n >= 2 {
			targets = append(targets, name)
			reps[name] = n
		}
	}
	sort.Strings(targets)

	var changed int
	for _, name := range targets {
		relpath := "services/" + name + "/service.yaml"
		if _, err := run(ctx, byName, env, "read", map[string]any{"path": relpath}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		body, err := os.ReadFile(filepath.Join(root, relpath))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		tag := rel.Services[name].Version + "-" + name[:min(8, len(name))]
		loc := image.FindSubmatchIndex(body)
		if loc == nil {
			fmt.Fprintf(os.Stderr, "%s: no image tag\n", relpath)
			os.Exit(1)
		}
		out := append([]byte{}, body[:loc[4]]...)
		out = append(out, tag...)
		out = append(out, body[loc[5]:]...)
		if out[len(out)-1] != '\n' {
			out = append(out, '\n')
		}
		out = append(out, fmt.Sprintf("pin:\n  tag: %s\n  weight: %d\n", tag, reps[name]*10)...)
		if _, err := run(ctx, byName, env, "write", map[string]any{"path": relpath, "content": string(out)}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		changed++
	}

	manPath := "deploy/manifest.yaml"
	if _, err := run(ctx, byName, env, "read", map[string]any{"path": manPath}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	man, err := os.ReadFile(filepath.Join(root, manPath))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	lines := strings.Split(string(man), "\n")
	inTarget := map[string]bool{}
	for _, n := range targets {
		inTarget[n] = true
	}
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "  - service: ") {
			continue
		}
		name := strings.TrimPrefix(lines[i], "  - service: ")
		if !inTarget[name] {
			continue
		}
		tag := rel.Services[name].Version + "-" + name[:min(8, len(name))]
		lines[i+1] = "    tag: " + tag
		lines[i+2] = "    releaseId: roll-" + name + "-" + tag
		changed++
	}
	if _, err := run(ctx, byName, env, "write", map[string]any{"path": manPath, "content": strings.Join(lines, "\n")}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ents, _ := os.ReadDir(filepath.Join(root, "services"))
	fmt.Printf("updated=%d services,%d manifest tags\n", len(targets), len(targets))
	fmt.Printf("untouched=%d services,1 legacy entries\n", len(ents)-len(targets))
}

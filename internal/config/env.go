package config

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

const envPrefix = "env:"

// ResolveEnv resolves an "env:VAR" reference. Any other string is returned
// unchanged (MCP headers/env values may be literal; apiKey is validated to be
// a reference separately).
func ResolveEnv(ref string) (string, error) {
	name, ok := strings.CutPrefix(ref, envPrefix)
	if !ok {
		return ref, nil
	}
	v, set := os.LookupEnv(name)
	if v == "" {
		return "", &EnvError{Name: name, Ref: ref, Empty: set}
	}
	return v, nil
}

// EnvError reports an `env:` reference that does not resolve — a configuration
// error (exit 2). Empty marks one whose variable is set but empty: that still
// counts as present, so it shadows the user .env (§4) and the fix is different.
type EnvError struct {
	Name, Ref string
	Empty     bool
}

func (e *EnvError) Error() string {
	if e.Empty {
		return fmt.Sprintf("environment variable %s is set but empty (referenced as %q)", e.Name, e.Ref)
	}
	return fmt.Sprintf("environment variable %s is not set (referenced as %q)", e.Name, e.Ref)
}

// isValidEnvRef reports whether s is a well-formed "env:VAR" reference.
func isValidEnvRef(s string) bool {
	name, ok := strings.CutPrefix(s, envPrefix)
	return ok && validEnvName(name)
}

// EnvRefs lists every variable named by an env: reference anywhere in the
// config (including an attached project layer's MCP servers). The shell tool
// removes these from the model's environment (§4).
func EnvRefs(c Config) []string {
	var out []string
	add := func(s string) {
		if !isValidEnvRef(s) {
			return
		}
		name := strings.TrimPrefix(s, envPrefix)
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, p := range c.Providers {
		add(p.APIKey)
	}
	add(c.Web.Search.APIKey)
	addMCP := func(servers map[string]MCPServer) {
		for _, s := range servers {
			for _, v := range s.Env {
				add(v)
			}
			for _, v := range s.Headers {
				add(v)
			}
		}
	}
	addMCP(c.MCP.Servers)
	if c.Project != nil {
		addMCP(c.Project.MCP.Servers)
	}
	slices.Sort(out)
	return out
}

package main

import (
	"context"
	"strings"
	"testing"

	"go.vipengele.org/cli/spec"
)

// walk calls fn for every command in the tree, with its space-joined path.
func walk(cmds []*spec.Command, prefix string, fn func(path string, c *spec.Command)) {
	for _, c := range cmds {
		path := strings.TrimSpace(prefix + " " + c.Name)
		fn(path, c)
		walk(c.Commands, path, fn)
	}
}

// TestCommandTreeIsWellFormed pins what every command in the tree must declare:
// a name and summary, a Run on every leaf, unique flag names, and — where it
// takes arguments — a Description that opens with its usage line, which is
// where `--help` shows the argument names.
func TestCommandTreeIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	walk(commands(), "", func(path string, c *spec.Command) {
		if seen[path] {
			t.Errorf("%s: declared twice", path)
		}
		seen[path] = true
		if c.Name == "" || c.Summary == "" {
			t.Errorf("%s: needs a name and a summary", path)
		}
		if len(c.Commands) == 0 && c.Run == nil {
			t.Errorf("%s: a leaf command has no Run", path)
		}
		flags := map[string]bool{}
		for _, f := range c.Flags {
			if flags[f.Name()] {
				t.Errorf("%s: flag --%s declared twice", path, f.Name())
			}
			flags[f.Name()] = true
		}
		if c.Run != nil && c.Args.Min() > 0 && !strings.HasPrefix(c.Description, c.Name+" ") {
			t.Errorf("%s: Description should open with the usage line %q, got %q", path, c.Name+" <args>", c.Description)
		}
	})
	for _, want := range []string{"validate", "deploy", "secret set", "pki rotate", "db restore", "service mesh-check", "ephemeral up", "stack unlock"} {
		if !seen[want] {
			t.Errorf("command %q is missing from the tree", want)
		}
	}
}

// TestEveryCommandRunsAgainstAnEmptyDirectory calls each leaf's Run with the
// arguments it needs, an empty --dir and an already-cancelled context. Nothing
// there can succeed, so each must return (an error is the expected outcome)
// rather than panic or reach for the network, which is what makes the thin Run
// closures — flag reads and argument plumbing — safe to refactor.
func TestEveryCommandRunsAgainstAnEmptyDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_STATE_HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	walk(commands(), "", func(path string, c *spec.Command) {
		// plugins install reaches for the toolchain mirror.
		if c.Run == nil || path == "plugins install" {
			return
		}
		args := make([]string, c.Args.Min())
		for i := range args {
			args[i] = "x"
		}
		dir := t.TempDir()
		inv := spec.NewInvocation(&spec.Env{}, args, map[string]any{"dir": dir, "config": ""})
		t.Run(path, func(t *testing.T) {
			if err := c.Run(ctx, inv); err == nil {
				t.Logf("%s returned no error against an empty directory", path)
			}
		})
	})
}

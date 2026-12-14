package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// runCommand finds the command at path (space-joined, e.g. "pki rotate") and
// runs it with args and flag values, --dir defaulting to dir.
func runCommand(t *testing.T, path, dir string, args []string, values map[string]any) error {
	t.Helper()
	var cmd *spec.Command
	walk(commands(), "", func(p string, c *spec.Command) {
		if p == path {
			cmd = c
		}
	})
	require.NotNil(t, cmd, "no command %q", path)
	vals := map[string]any{"dir": dir, "config": ""}
	for k, v := range values {
		vals[k] = v
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return cmd.Run(ctx, spec.NewInvocation(&spec.Env{}, args, vals))
}

// TestRequiredFlagsAreEnforcedAtRun pins the flags cobra used to mark required:
// absent, Run says so before doing anything; present, it never does.
func TestRequiredFlagsAreEnforcedAtRun(t *testing.T) {
	cases := []struct {
		path, flag string
		args       []string
	}{
		{"ephemeral up", "from", nil},
		{"matrix", "base", nil},
		{"releases push", "service", []string{"x"}},
		{"releases deploy", "service", []string{"x"}},
		{"releases list", "service", []string{"x"}},
		{"service mesh-check", "target", []string{"x", "y"}},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			msg := "--" + tc.flag + " is required"
			err := runCommand(t, tc.path, t.TempDir(), tc.args, nil)
			require.Error(t, err)
			assert.Contains(t, err.Error(), msg)

			err = runCommand(t, tc.path, t.TempDir(), tc.args, map[string]any{tc.flag: "v"})
			if err != nil {
				assert.NotContains(t, err.Error(), msg)
			}
		})
	}
}

// TestPkiRotateNeedsExactlyOneMode pins the mode selection: none or several of
// --leaf/--intermediate/--root is refused, --finalize needs --root, and a single
// mode gets past the check.
func TestPkiRotateNeedsExactlyOneMode(t *testing.T) {
	args := []string{"prd", "mesh"}
	const modeErr = "choose exactly one"

	err := runCommand(t, "pki rotate", t.TempDir(), args, nil)
	require.ErrorContains(t, err, modeErr)

	err = runCommand(t, "pki rotate", t.TempDir(), args, map[string]any{"leaf": true, "root": true})
	require.ErrorContains(t, err, modeErr)

	err = runCommand(t, "pki rotate", t.TempDir(), args, map[string]any{"leaf": true, "intermediate": "global"})
	require.ErrorContains(t, err, modeErr)

	err = runCommand(t, "pki rotate", t.TempDir(), args, map[string]any{"leaf": true, "finalize": true})
	require.ErrorContains(t, err, "only valid with --root")

	// A single mode passes the check; leaf rotation is informational and succeeds.
	_, err = captureStdout(t, func() error {
		return runCommand(t, "pki rotate", t.TempDir(), args, map[string]any{"leaf": true})
	})
	require.NoError(t, err)

	// An intermediate scope alone is one mode too; it fails later, on the missing PKI.
	err = runCommand(t, "pki rotate", t.TempDir(), args, map[string]any{"intermediate": "global"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), modeErr)
}

// TestValidateReadsTheProjectConfigWhenPresent pins that validate loads
// vipengele-infra.yaml when the file exists, so a broken one is reported (and is
// not mistaken for a missing one), and that resource errors propagate.
func TestValidateReadsTheProjectConfigWhenPresent(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.yaml")
	broken := filepath.Join(dir, "vipengele-infra.yaml")
	require.NoError(t, os.WriteFile(broken, []byte("name: [unclosed\n"), 0o600))

	withoutConfig := runCommand(t, "validate", dir, []string{"prd"}, map[string]any{"config": missing})
	require.Error(t, withoutConfig, "an empty directory has no resources to validate")

	withBroken := runCommand(t, "validate", dir, []string{"prd"}, map[string]any{"config": broken})
	require.Error(t, withBroken)
	assert.NotEqual(t, withoutConfig.Error(), withBroken.Error(), "the config file must be read when it exists")
	assert.NotContains(t, withBroken.Error(), "stat ", "a config that exists is parsed, not reported as a stat failure")
	assert.NotContains(t, withoutConfig.Error(), "stat ", "a missing config is no error of its own")
	assert.NotContains(t, withoutConfig.Error(), "vipengele-infra.yaml not found", "a missing config is optional")
}

// TestReleasesPushRequiresArch pins the second required flag of releases push.
func TestReleasesPushRequiresArch(t *testing.T) {
	err := runCommand(t, "releases push", t.TempDir(), []string{"prd"}, map[string]any{"service": "svc"})
	require.ErrorContains(t, err, "--arch is required")

	err = runCommand(t, "releases push", t.TempDir(), []string{"prd"}, map[string]any{"service": "svc", "arch": "amd64"})
	if err != nil {
		assert.NotContains(t, err.Error(), "--arch is required")
	}
}

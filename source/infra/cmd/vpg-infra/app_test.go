package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.vipengele.org/cli/spec"
	"go.vipengele.org/update"
)

// run executes the App of a release build against buffers, an empty standard
// input and an empty environment.
func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runWith(t, "", args...)
}

// runWith is run with text on the standard input.
func runWith(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runApp(t, appOptions{
		Update: func(c *update.Config) {
			c.StateDir = t.TempDir()
			c.IsTerminal = func() bool { return false }
		},
	}, stdin, args...)
}

// runApp is runWith for the App that opts adjusts.
func runApp(t *testing.T, opts appOptions, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	app := newApp(buildInfo{Version: "7.0.0", Commit: "abc123"}, opts)
	var out, errOut bytes.Buffer
	code = app.ExecuteArgs(&spec.Env{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut}, args)
	return code, out.String(), errOut.String()
}

func TestVersionWritesJSON(t *testing.T) {
	for _, args := range [][]string{{"version", "--json"}, {"--json", "version"}} {
		code, stdout, stderr := run(t, args...)
		require.Zero(t, code, stderr)
		var got map[string]any
		require.NoError(t, json.Unmarshal([]byte(stdout), &got), stdout)
		assert.Contains(t, stdout, "v7.0.0")
		assert.Contains(t, stdout, "abc123")
	}
}

func TestCompletionNamesTheCommand(t *testing.T) {
	code, stdout, stderr := run(t, "completion", "bash")
	require.Zero(t, code, stderr)
	assert.Contains(t, stdout, "vpg-infra")
}

func TestLoggingFlagsAreAccepted(t *testing.T) {
	code, _, stderr := run(t, "--log-level", "debug", "--log-format", "json", "version")
	assert.Zero(t, code, stderr)
}

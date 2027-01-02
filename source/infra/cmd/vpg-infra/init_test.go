package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitRefusesAFileThatEndsInASeparator(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "infra")
	require.NoError(t, os.Mkdir(dir, 0o755))

	code, stdout, stderr := run(t, "init", "-f", dir+string(filepath.Separator))

	assert.NotZero(t, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "--file must name a file")
	assert.NotContains(t, stderr, dir, "the value is not quoted")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)

	code, _, stderr = run(t, "init", "-f", filepath.Join(dir, "vpg-infra.yaml"))

	require.Zero(t, code, stderr)
	assert.FileExists(t, filepath.Join(dir, "vpg-infra.yaml"))
}

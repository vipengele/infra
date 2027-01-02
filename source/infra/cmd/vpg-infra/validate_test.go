package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateExitCodeAndErrors(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "vpg-infra.yaml")
	write := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	write("vpg-infra.yaml", "kind: manifest\nid: 01ARZ3NDEKTSV4RRFFQ69G5FAV\ninclude: [r.yaml]\n")
	write("r.yaml", "kind: database\nname: orders\nnamespace: shop\nserver: global/postgres/main\n")

	code, _, stderr := run(t, "validate", "-f", entry)
	require.Zero(t, code, stderr)
	assert.Contains(t, stderr, "the manifest is valid")

	write("r.yaml", "kind: database\nname: orders\nnamespace: global\nserver: nope\n")

	code, _, stderr = run(t, "validate", "-f", entry)
	assert.NotZero(t, code)
	assert.Contains(t, stderr, "r.yaml:3: global/database/orders: namespace: global belongs to the cloud manifest")
	assert.Contains(t, stderr, "r.yaml:4: global/database/orders: server:")
}

func TestValidateShowsTheErrorsOfAFolderNamedLikeTheSecretCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	entry := filepath.Join("secret store", "vpg-infra.yaml")
	require.NoError(t, os.Mkdir("secret store", 0o700))
	require.NoError(t, os.WriteFile(entry, []byte("kind: manifest\nid: nope\ninclude: []\n"), 0o600))

	code, _, stderr := run(t, "validate", "-f", entry)

	assert.NotZero(t, code)
	assert.Contains(t, stderr, entry+":2:")
	assert.NotContains(t, stderr, secretUsageRefusal)
}

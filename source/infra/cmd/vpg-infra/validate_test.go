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

	write("r.yaml", "kind: database\nname: orders\nnamespace: global\nserver: nope\n")

	code, _, stderr = run(t, "validate", "-f", entry)
	assert.NotZero(t, code)
	assert.Contains(t, stderr, "r.yaml:3: global/database/orders: namespace: global belongs to the cloud manifest")
	assert.Contains(t, stderr, "r.yaml:4: global/database/orders: server:")
}

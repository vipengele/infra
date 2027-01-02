package examples_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/validate"
)

func TestExamplesAreValid(t *testing.T) {
	for _, manifest := range []string{"cloud", "infra"} {
		t.Run(manifest, func(t *testing.T) {
			warnings, err := validate.Validate(filepath.Join(manifest, "vpg-infra.yaml"))

			require.NoError(t, err)
			assert.Empty(t, warnings)
		})
	}
}

// Each bad example replaces one file of a valid manifest, and is the only thing
// wrong with it.
func TestBadExamplesFailAtTheirLine(t *testing.T) {
	for _, tc := range []struct {
		kind, manifest, file, want string
	}{
		{"manifest", "cloud", "vpg-infra.yaml", "vpg-infra.yaml:12: include matches nothing"},
		{"cluster", "cloud", "cluster.yaml", "cluster.yaml:4: cluster/main: base_domain: "},
		{"namespace", "cloud", "namespaces.yaml", "namespaces.yaml:12: namespace/shop: memory: "},
		{"postgres", "cloud", "postgres.yaml", "postgres.yaml:5: global/postgres/main: version: "},
		{"database", "infra", "database.yaml", "database.yaml:5: shop/database/orders: server: "},
		{"vault", "infra", "vault-shop.yaml", "vault-shop.yaml:7: shop/vault: secrets.PAYMENT_API_KEY: "},
		{"service", "infra", "services.yaml", "services.yaml:44: shop/service/web: public_paths.0: "},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.CopyFS(dir, os.DirFS(tc.manifest)))
			bad, err := fs.ReadFile(os.DirFS("bad"), tc.manifest+"/"+tc.file)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, tc.file), bad, 0o600))

			_, err = validate.Validate(filepath.Join(dir, "vpg-infra.yaml"))

			require.Error(t, err)
			assert.Contains(t, err.Error(), filepath.Join(dir, tc.want))
			assert.NotContains(t, err.Error(), "\n", "one problem only")
		})
	}
}

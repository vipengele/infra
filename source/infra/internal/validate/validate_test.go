package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/secretstore"
)

const (
	cloudID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	infraID = "01BX5ZZKBKACTAV9WEVGEMMVRZ"
)

// vault returns a vault of namespace holding keys.
func vault(t *testing.T, namespace string, keys ...string) string {
	t.Helper()
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	out := "kind: vault\nnamespace: " + namespace + "\nrecipient: " + recipient + "\nsecrets:"
	if len(keys) == 0 {
		return out + " {}\n"
	}
	for _, key := range keys {
		armor, err := secretstore.Encrypt([]byte("v"), recipient)
		require.NoError(t, err)
		out += "\n  " + key + ": |\n    " + strings.ReplaceAll(strings.TrimSpace(armor), "\n", "\n    ")
	}
	return out + "\n"
}

// validate runs Validate over a manifest with the id cloudID and documents.
func validate(t *testing.T, documents ...string) ([]string, error) {
	t.Helper()
	dir := t.TempDir()
	entry := filepath.Join(dir, "vpg-infra.yaml")
	require.NoError(t, os.WriteFile(entry, []byte("kind: manifest\nid: "+cloudID+"\ninclude: [r.yaml]\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "r.yaml"), []byte(strings.Join(documents, "---\n")), 0o600))
	return Validate(entry)
}

const (
	cluster  = "kind: cluster\nname: main\nbase_domain: example.com\nbackups: {endpoint: e, bucket: b, access_key_id: 'vault:ID', secret_access_key: 'vault:SECRET'}\n"
	postgres = "kind: postgres\nname: main\nnamespace: global\nversion: 18\nmemory: 1Gi\nstorage: 1Gi\n"
	database = "kind: database\nname: orders\nnamespace: shop\nserver: global/postgres/elsewhere\n"
)

func namespace(name, manifest, extra string) string {
	return "kind: namespace\nname: " + name + "\nmanifest: " + manifest + "\nmemory: 1Gi\ncpu: 1\n" + extra
}

func service(name, ns, extra string) string {
	return "kind: service\nname: " + name + "\nnamespace: " + ns + "\nport: 80\nhealth_path: /h\nmemory: 1Gi\n" + extra
}

func TestValidManifests(t *testing.T) {
	warnings, err := validate(t, cluster, postgres, namespace("shop", infraID, "global_resources: [global/postgres/main]\n"), vault(t, "global", "ID", "SECRET"))
	require.NoError(t, err)
	assert.Empty(t, warnings)

	warnings, err = validate(t, database, vault(t, "shop", "KEY"),
		service("api", "shop", "environment: {A: 'vault:KEY'}\nallowed_services: [shop/service/web]\ngrants: [{resource: shop/database/orders, permission: ro, outputs: {U: '{URL}'}}]\n"),
		// Targets in a namespace this manifest holds nothing of are not checkable.
		service("web", "shop", "allowed_services: [other/service/x]\ngrants: [{resource: other/database/x, permission: ro, outputs: {U: '{URL}'}}]\n"))
	require.NoError(t, err)
	assert.Empty(t, warnings)
}

func TestRules(t *testing.T) {
	global := vault(t, "global", "ID", "SECRET")
	for _, tc := range []struct {
		name      string
		documents []string
		want      string
	}{
		{"cloud kinds without a cluster", []string{postgres}, "vpg-infra.yaml:1: the cloud manifest needs one cluster"},
		{"only a global vault", []string{global}, "needs one cluster"},
		{"two clusters", []string{cluster, cluster, global}, "holds one cluster only"},
		{"service in a cloud manifest", []string{cluster, global, service("api", "shop", "")}, "shop/service/api: kind: the cloud manifest holds no service"},
		{"database in a cloud manifest", []string{cluster, global, database}, "holds no database"},
		{"namespace vault in a cloud manifest", []string{cluster, global, vault(t, "shop")}, "vault of global only"},
		{"global vault in an infra manifest", []string{database, global}, "global belongs to the cloud manifest"},
		{"service in global", []string{service("api", "global", "")}, "global belongs to the cloud manifest"},
		{"reserved namespace", []string{cluster, global, namespace("kube-public", infraID, "")}, "name: the name is reserved"},
		{"namespace named like the cluster", []string{cluster, global, namespace("main", infraID, "")}, "the name is reserved"},
		{"service in a reserved namespace", []string{service("api", "default", "")}, "the namespace is reserved"},
		{"namespace owned by the cloud manifest", []string{cluster, namespace("shop", cloudID, ""), global}, "r.yaml:8: namespace/shop: manifest: is the cloud manifest's own id"},
		{"name used twice", []string{database, database}, "shop/database/orders: name: already declared at"},
		{"two vaults", []string{vault(t, "shop"), vault(t, "shop")}, "shop/vault: namespace: already declared at"},
		{"unknown shared service", []string{cluster, global, namespace("shop", infraID, "global_resources: [global/postgres/none]\n")}, "global_resources.0: no such resource"},
		{"unknown database", []string{service("api", "shop", "grants: [{resource: shop/database/none, permission: ro, outputs: {U: '{URL}'}}]\n")}, "grants.0.resource: no such resource"},
		{"unknown caller", []string{service("api", "shop", "allowed_services: [shop/service/none]\n")}, "allowed_services.0: no such resource"},
		{"caller that is no reference", []string{service("api", "shop", "allowed_services: [web]\n")}, "want <namespace>/service/<name>"},
		{"key only in another vault", []string{vault(t, "other", "hunter2"), vault(t, "shop"), service("api", "shop", "environment: {A: 'vault:hunter2'}\n")}, "environment.A: no such entry in the vault of namespace shop"},
		{"backup keys not in the global vault", []string{cluster}, "backups.access_key_id: no such entry in the vault of namespace global"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validate(t, tc.documents...)

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.NotContains(t, err.Error(), "hunter2")
		})
	}
}

func TestUnusedVaultEntryWarns(t *testing.T) {
	warnings, err := validate(t, vault(t, "shop", "SPARE"))

	require.NoError(t, err)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], `r.yaml:5: shop/vault: secrets."SPARE": nothing reads this entry`)
}

func TestEveryStageIsReported(t *testing.T) {
	_, err := validate(t, "kind: nothing\n", "kind: database\nname: x\nnamespace: global\nserver: global/postgres/main\nextra: 1\n")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown kind")
	assert.Contains(t, err.Error(), "unknown field extra")
	assert.Contains(t, err.Error(), "global belongs to the cloud manifest")
}

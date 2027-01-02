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

// namespace returns a namespace whose repository is that of manifest.
func namespace(name, manifest, extra string) string {
	return namespaceOf(name, manifest, "example/r"+manifest, extra)
}

func namespaceOf(name, manifest, repository, extra string) string {
	return "kind: namespace\nname: " + name + "\nmanifest: " + manifest + "\nrepository: " + repository + "\nmemory: 1Gi\ncpu: 1\n" + extra
}

func service(name, ns, extra string) string {
	return "kind: service\nname: " + name + "\nnamespace: " + ns + "\nport: 80\nhealth_path: /h\nmemory: 1Gi\n" + extra
}

func TestValidManifests(t *testing.T) {
	warnings, err := validate(t, cluster, postgres, namespace("shop", infraID, "global_resources: [global/postgres/main]\n"), vault(t, "global", "ID", "SECRET"))
	require.NoError(t, err)
	assert.Empty(t, warnings)

	warnings, err = validate(t, database, vault(t, "shop", "KEY"),
		service("api", "shop", "environment: {A: 'vault:KEY'}\ndomains: [shop.example.com]\npublic_paths: [/v1/**, /login]\ninternal_paths: [/internal/**]\nallowed_services: [shop/service/web]\n"+
			"rate_limits: [{path: /v1/**, requests_per_second: 9, burst: 9}, {path: /v1/users/*, requests_per_second: 1, burst: 1}, {path: /login, requests_per_second: 1, burst: 1}]\ngrants: [{resource: shop/database/orders, permission: ro, outputs: {U: '{URL}'}}]\n"),
		service("web", "shop", "domains: [shop.example.com]\npublic_paths: [/web/**]\n"),
		// Without a shared domain, services may have the same public paths.
		service("admin", "shop", "domains: [admin.example.com]\npublic_paths: [/v1/**]\n"))
	require.NoError(t, err)
	assert.Empty(t, warnings)
}

func TestNamespacesOfOneManifestShareARepository(t *testing.T) {
	_, err := validate(t, cluster, vault(t, "global", "ID", "SECRET"),
		namespaceOf("a", infraID, "example/shop", "release_repositories: [example/web]\n"),
		namespaceOf("b", infraID, "Example/Shop", ""),
		// A release repository may release into the namespaces of several manifests.
		namespaceOf("c", "01MB8WKTK6MN9KY4GM0VTYDYA7", "example/other", "release_repositories: [example/web]\n"))
	require.NoError(t, err)
}

func TestNoResourceDeclared(t *testing.T) {
	for name, content := range map[string]string{"empty": "", "comments only": "# kind: cluster\n# name: main\n"} {
		t.Run(name, func(t *testing.T) {
			_, err := validate(t, content)

			require.Error(t, err)
			assert.Contains(t, err.Error(), "vpg-infra.yaml:1: the included files declare no resource")
		})
	}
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
		{"global vault beside a service and a database", []string{database, service("api", "shop", ""), global}, "global belongs to the cloud manifest"},
		{"service in global", []string{service("api", "global", "")}, "global belongs to the cloud manifest"},
		{"reserved namespace", []string{cluster, global, namespace("kube-public", infraID, "")}, "name: the name is reserved"},
		{"reserved namespace without a global vault", []string{cluster, namespace("kube-public", infraID, "")}, "name: the name is reserved"},
		{"namespace of vpg-infra's own objects", []string{cluster, global, namespace("vpg-infra", infraID, "")}, "namespace/vpg-infra: name: the name is reserved"},
		{"service in the namespace of vpg-infra", []string{service("api", "vpg-infra", "")}, "vpg-infra/service/api: namespace: the namespace is reserved"},
		{"one manifest id with two repositories", []string{cluster, global, namespaceOf("a", infraID, "o/hunter2", ""), namespaceOf("b", infraID, "o/other", "")}, "r.yaml:37: namespace/b: repository: the manifest id names another repository at "},
		{"one repository for two manifest ids", []string{cluster, global, namespaceOf("a", infraID, "o/hunter2", ""), namespaceOf("b", "01MB8WKTK6MN9KY4GM0VTYDYA7", "O/Hunter2", "")}, "namespace/b: repository: the repository serves another manifest id at "},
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

func TestServiceRules(t *testing.T) {
	limits := func(paths ...string) string {
		out := "rate_limits:\n"
		for _, p := range paths {
			out += "  - {path: '" + p + "', requests_per_second: 1, burst: 1}\n"
		}
		return out
	}
	grant := func(resource, outputs string) string {
		return "  - {resource: " + resource + ", permission: ro, outputs: {" + outputs + "}}\n"
	}
	const orders = "shop/database/orders"
	for _, tc := range []struct {
		name, extra, want string
	}{
		{"caller of another namespace", "internal_paths: [/i]\nallowed_services: [other/service/x]\n", "r.yaml:13: shop/service/api: allowed_services.0: want a service in the service's own namespace"},
		{"internal paths without callers", "internal_paths: [/i]\n", "internal_paths: needs allowed_services"},
		{"callers without internal paths", "allowed_services: [shop/service/api]\n", "allowed_services: needs internal_paths"},
		{"path that is no glob", "public_paths: [/a, '/hunter2 x']\n", "public_paths.1: want an absolute path"},
		{"internal path that is no glob", "internal_paths: ['/**']\nallowed_services: [shop/service/api]\n", "internal_paths.0: want an absolute path"},
		{"internal path that is public", "public_paths: [/a, /v*/**]\ninternal_paths: [/v1/hunter2]\nallowed_services: [shop/service/api]\n", "internal_paths.0: overlaps public_paths.1"},
		{"internal path that is the first public one", "public_paths: [/v1/**, /a]\ninternal_paths: [/v1/hunter2]\nallowed_services: [shop/service/api]\n", "internal_paths.0: overlaps public_paths.0"},
		{"limit that is no glob", "public_paths: [/a]\n" + limits("/a/"), "rate_limits.0.path: want an absolute path"},
		{"limit without public paths", limits("/a"), "rate_limits.0.path: is not inside one of public_paths"},
		{"limit wider than a public path", "public_paths: [/v1, /v1/*]\n" + limits("/v1/*", "/v1/**"), "rate_limits.1.path: is not inside one of public_paths"},
		{"same limit twice", "public_paths: [/v1/**]\n" + limits("/v1/a", "/v1/a"), "rate_limits.1.path: overlaps rate_limits.0"},
		{"limits that cross", "public_paths: [/v1/**]\n" + limits("/v1/*/a", "/v1/b/*"), "rate_limits.1.path: overlaps rate_limits.0"},
		{"database of another namespace", "grants:\n" + grant("other/database/x", "U: '{URL}'"), "grants.0.resource: want a database in the service's own namespace"},
		{"two grants on a database", "grants:\n" + grant(orders, "U: '{URL}'") + grant(orders, "V: '{URL}'"), "grants.1.resource: the service already has a grant on this database"},
		{"template without a field", "grants:\n" + grant(orders, "U: hunter2"), "grants.0.outputs.U: want a template"},
		{"template with an unknown field", "grants:\n" + grant(orders, "U: '{URL}{HUNTER}hunter2'"), "grants.0.outputs.U: want a template"},
		{"malformed template", "grants:\n" + grant(orders, "U: 'hunter2{URL'"), "grants.0.outputs.U: want a template"},
		{"output named like a variable", "environment: {U: hunter2}\ngrants:\n" + grant(orders, "U: '{URL}'"), "grants.0.outputs.U: the name is already used"},
		{"output named like another grant's", "grants:\n" + grant(orders, "U: '{URL}'") + grant("shop/database/x", "U: '{URL}'"), "grants.1.outputs.U: the name is already used"},
		{"env reference that is no name", "environment: {U: 'env:$hunter2'}\n", "environment.U: want env:NAME"},
		{"env reference starting with a digit", "environment: {U: 'env:1hunter2'}\n", "environment.U: want env:NAME"},
		{"reserved variable", "environment: {VPG_INFRA_X: hunter2}\n", "environment.VPG_INFRA_X: names starting with VPG_INFRA_ are reserved"},
		{"reserved output", "grants:\n" + grant(orders, "VPG_INFRA_X: '{URL}'"), "grants.0.outputs.VPG_INFRA_X: names starting with VPG_INFRA_ are reserved"},
		{"invalid variable name", "environment: {1A: hunter2}\n", "environment.1A: want a name of letters"},
		{"invalid output name", "grants:\n" + grant(orders, "A-B: '{URL}'"), "grants.0.outputs.A-B: want a name of letters"},
		{"variable name that forges a log line", "environment: {\"A\\n::error::hunter2\": 'vault:NONE'}\n", "environment.?: no such entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validate(t, database, service("api", "shop", tc.extra))

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.NotContains(t, err.Error(), "hunter2")
		})
	}
}

func TestServicesSharingADomainShareNoPublicPath(t *testing.T) {
	_, err := validate(t,
		service("api", "shop", "domains: [a.example.com, b.example.com]\npublic_paths: [/v1/**]\n"),
		service("web", "blog", "domains: [b.example.com]\npublic_paths: [/web, /*/users]\n"))

	require.ErrorContains(t, err, "blog/service/web: public_paths.1: overlaps a public path of shop/service/api, which shares a domain")
}

func TestUnusedVaultEntryWarns(t *testing.T) {
	warnings, err := validate(t, vault(t, "shop", "SPARE"))

	require.NoError(t, err)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "r.yaml:5: shop/vault: secrets.SPARE: nothing reads this entry")
}

func TestUnusedVaultEntryWarningQuotesOnlyPlainKeys(t *testing.T) {
	warnings, err := validate(t, vault(t, "shop", `"##[add-mask]hunter2"`))

	require.NoError(t, err)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "shop/vault: secrets.?: nothing reads this entry")
	assert.NotContains(t, warnings[0], "hunter2")
}

func TestEveryStageIsReported(t *testing.T) {
	_, err := validate(t, "kind: nothing\n", "kind: database\nname: x\nnamespace: global\nserver: global/postgres/main\nextra: 1\n")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown kind")
	assert.Contains(t, err.Error(), "unknown field extra")
	assert.Contains(t, err.Error(), "global belongs to the cloud manifest")
}

func TestAProblemIsReportedOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		documents []string
		want      string
	}{
		"malformed grant": {
			[]string{database, service("api", "shop", "grants: [{resource: orders, permission: ro, outputs: {U: '{URL}'}}]\n")},
			"grants.0.resource: want <namespace>/database/<name>",
		},
		"malformed public path beside a limit": {
			[]string{service("api", "shop", "public_paths: ['/a b']\nrate_limits: [{path: /v1, requests_per_second: 1, burst: 1}]\n")},
			"public_paths.0: want an absolute path",
		},
		"vault without secrets": {
			[]string{strings.TrimSuffix(vault(t, "shop"), "secrets: {}\n"), service("api", "shop", "environment: {A: 'vault:KEY'}\n")},
			"shop/vault: secrets: ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := validate(t, tc.documents...)

			require.ErrorContains(t, err, tc.want)
			assert.NotContains(t, err.Error(), "\n")
		})
	}
}

func TestLoad(t *testing.T) {
	entry := func(documents ...string) string {
		dir := t.TempDir()
		file := filepath.Join(dir, "vpg-infra.yaml")
		require.NoError(t, os.WriteFile(file, []byte("kind: manifest\nid: "+cloudID+"\ninclude: [r.yaml]\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "r.yaml"), []byte(strings.Join(documents, "---\n")), 0o600))
		return file
	}

	m, warnings, err := Load(entry(cluster, vault(t, "global", "ID", "SECRET", "UNUSED")))
	require.NoError(t, err)
	assert.Len(t, warnings, 1)
	assert.Equal(t, cloudID, m.ID)
	assert.True(t, m.Cloud)
	assert.Len(t, m.Set.Clusters, 1)

	m, _, err = Load(entry(service("api", "default", "")))
	require.ErrorContains(t, err, "the namespace is reserved")
	assert.False(t, m.Cloud)
	assert.Len(t, m.Set.Services, 1)
}

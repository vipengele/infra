package resource

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"filippo.io/age/armor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"go.vipengele.org/infra/v6/internal/manifest"
	"go.vipengele.org/infra/v6/internal/secretstore"
	"go.vipengele.org/infra/v6/internal/yamldoc"
)

// documents returns one valid document of each kind, using every field.
func documents(t *testing.T) map[string]map[string]any {
	t.Helper()
	_, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	armor, err := secretstore.Encrypt([]byte("v"), recipient)
	require.NoError(t, err)
	limit := map[string]any{"requests_per_second": 1, "burst": 2}
	return map[string]map[string]any{
		KindCluster: {
			"name": "main", "base_domain": "example.com", "min_version": "v7.0.0", "default_rate_limit": limit,
			"backups": map[string]any{"endpoint": "https://s3.example.com", "bucket": "b", "access_key_id": "vault:ID", "secret_access_key": "vault:SECRET"},
		},
		KindNamespace: {
			"name": "shop", "manifest": "01ARZ3NDEKTSV4RRFFQ69G5FAV", "memory": "1Gi", "cpu": 1.5,
			"repository": "example/shop", "release_repositories": []any{"example/shop-web"},
			"global_resources": []any{"global/postgres/main"}, "domains": []any{"shop.example.com"}, "max_rate_limit": limit,
		},
		KindPostgres: {"name": "main", "namespace": "global", "version": 18, "memory": "512Mi", "storage": "10Gi", "backup": map[string]any{"keep": "30d"}, "protect": false},
		KindDatabase: {"name": "orders", "namespace": "shop", "server": "global/postgres/main", "protect": false},
		KindVault:    {"namespace": "shop", "recipient": recipient, "secrets": map[string]any{"KEY": armor}},
		KindService: {
			"name": "api", "namespace": "shop", "port": 8080, "health_path": "/healthz", "memory": "128Mi", "cpu": "250m",
			"environment": map[string]any{"A": "x", "B": "env:B", "C": "vault:C"},
			"domains":     []any{"api.example.com"}, "public_paths": []any{"/v1/**"}, "internal_paths": []any{"/i/**"}, "allowed_services": []any{"web"},
			"rate_limits": []any{map[string]any{"path": "/v1/**", "requests_per_second": 1, "burst": 2}},
			"grants":      []any{map[string]any{"resource": "shop/database/orders", "permission": "rw", "outputs": map[string]any{"URL": "{URL}"}}},
		},
	}
}

// parse loads the documents through a manifest and parses them.
func parse(t *testing.T, content string) (Set, error) {
	t.Helper()
	dir := t.TempDir()
	entry := filepath.Join(dir, "vpg-infra.yaml")
	require.NoError(t, os.WriteFile(entry, []byte("kind: manifest\nid: 01ARZ3NDEKTSV4RRFFQ69G5FAV\ninclude: [r.yaml]\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "r.yaml"), []byte(content), 0o600))
	m, err := manifest.Load(entry)
	require.NoError(t, err)
	return Parse(m.Resources)
}

func marshal(t *testing.T, kind string, doc map[string]any) string {
	t.Helper()
	doc["kind"] = kind
	b, err := yaml.Marshal(doc)
	require.NoError(t, err)
	return string(b)
}

func TestParse(t *testing.T) {
	var content []string
	for kind, doc := range documents(t) {
		content = append(content, marshal(t, kind, doc))
	}

	s, err := parse(t, strings.Join(content, "---\n"))

	require.NoError(t, err)
	assert.Equal(t, "250m", s.Services[0].CPU)
	assert.Equal(t, "1.5", s.Namespaces[0].CPU)
	assert.Equal(t, 2, s.Services[0].RateLimits[0].Burst)
	assert.False(t, s.Postgres[0].Protect)
	assert.Positive(t, s.Services[0].LineOf("grants", "0", "permission"))
}

func TestParseTellsANullBlockFromNone(t *testing.T) {
	for _, tc := range []struct {
		kind, block string
		required    []string
		assertNone  func(*testing.T, Set)
	}{
		{KindPostgres, "backup", []string{"keep"}, func(t *testing.T, s Set) {
			assert.Nil(t, s.Postgres[0].Backup)
		}},
		{KindCluster, "default_rate_limit", []string{"requests_per_second", "burst"}, func(t *testing.T, s Set) {
			assert.Equal(t, RateLimit{RequestsPerSecond: 20, Burst: 40}, *s.Clusters[0].DefaultRateLimit)
		}},
		{KindNamespace, "max_rate_limit", []string{"requests_per_second", "burst"}, func(t *testing.T, s Set) {
			assert.Nil(t, s.Namespaces[0].MaxRateLimit)
		}},
	} {
		t.Run(tc.block, func(t *testing.T) {
			doc := documents(t)[tc.kind]
			doc[tc.block] = nil
			_, err := parse(t, marshal(t, tc.kind, doc))
			for _, field := range tc.required {
				require.ErrorContains(t, err, tc.block+"."+field+": is required")
			}

			delete(doc, tc.block)
			s, err := parse(t, marshal(t, tc.kind, doc))
			require.NoError(t, err)
			tc.assertNone(t, s)
		})
	}
}

func TestParseRejectsAListItemWithNoValue(t *testing.T) {
	for kind, fields := range map[string][]string{
		KindNamespace: {"global_resources", "domains"},
		KindService:   {"domains", "public_paths", "internal_paths", "allowed_services", "rate_limits", "grants"},
	} {
		for _, field := range fields {
			t.Run(kind+" "+field, func(t *testing.T) {
				doc := documents(t)[kind]
				doc[field] = append(doc[field].([]any), nil)

				_, err := parse(t, marshal(t, kind, doc))

				require.ErrorContains(t, err, field+".1: is required")
				assert.NotContains(t, err.Error(), "\n", "one problem gives one error")
			})
		}
	}
}

// Decoding drops the null items, so the items after them have another index in the
// source than in the decoded list.
func TestParseNamesNoOtherItemAfterANullOne(t *testing.T) {
	for name, tc := range map[string]struct {
		kind, field string
		value       []any
	}{
		"rate limit that is no whole number": {KindService, "rate_limits", []any{nil, map[string]any{"path": "/v1/**", "requests_per_second": 1.9, "burst": 2}}},
		"grant that is not valid":            {KindService, "grants", []any{nil, documents(t)[KindService]["grants"].([]any)[0], map[string]any{"resource": "s3cret"}}},
		"domain that is not valid":           {KindService, "domains", []any{nil, "a.example.com", "s3cret"}},
		"global resource that is not valid":  {KindNamespace, "global_resources", []any{nil, "global/postgres/main", "s3cret"}},
	} {
		t.Run(name, func(t *testing.T) {
			doc := documents(t)[tc.kind]
			doc[tc.field] = tc.value

			_, err := parse(t, marshal(t, tc.kind, doc))

			require.ErrorContains(t, err, tc.field+".0: is required")
			assert.NotContains(t, err.Error(), "\n", "no valid item is reported in place of another")
		})
	}
}

func TestParseDefaults(t *testing.T) {
	s, err := parse(t, "kind: cluster\n---\nkind: postgres\nprotect:\n---\nkind: database\n")

	require.Error(t, err)
	assert.Equal(t, RateLimit{RequestsPerSecond: 20, Burst: 40}, *s.Clusters[0].DefaultRateLimit)
	assert.True(t, s.Postgres[0].Protect)
	assert.True(t, s.Databases[0].Protect)
}

func TestParseReportsEveryErrorWithoutValues(t *testing.T) {
	_, err := parse(t, `kind: service
name: api
namespace: shop
port: s3cret
health_path: s3cret
memory: s3cret
extra: s3cret
environment:
  A.B: 12345
  B: "env:"
  C:
grants:
  - resource: s3cret
    permission: s3cret
    outputs: {URL: 12345}
---
kind: vault
namespace: shop
recipient: s3cret
secrets:
  KEY: s3cret
---
kind: s3cret
`)

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "s3cret")
	assert.NotContains(t, err.Error(), "12345")
	var got []string
	for _, line := range strings.Split(err.Error(), "\n") {
		_, rest, _ := strings.Cut(line, "r.yaml:")
		got = append(got, rest)
	}
	assert.Equal(t, []string{
		"4: shop/service/api: cannot unmarshal value into int",
		"7: shop/service/api: unknown field extra",
		"5: shop/service/api: health_path: want an exact absolute path such as /healthz",
		"6: shop/service/api: memory: want a whole number of Mi or Gi",
		"9: shop/service/api: environment.A.B: want a string",
		"10: shop/service/api: environment.B: want a name after env:",
		"11: shop/service/api: environment.C: want a string",
		"13: shop/service/api: grants.0.resource: want <namespace>/database/<name>",
		"14: shop/service/api: grants.0.permission: want ro or rw",
		"15: shop/service/api: grants.0.outputs.URL: want a string",
		"19: shop/vault: recipient: want an age public key (age1...)",
		"21: shop/vault: secrets.KEY: want an armored age ciphertext",
		"23: unknown kind",
	}, got)
}

func TestParseRejectsANumberThatIsNotWrittenAsAnInteger(t *testing.T) {
	limit := map[string]any{"requests_per_second": 1, "burst": 1.5}
	for _, tc := range []struct {
		kind, key, field string
		value            any
	}{
		{KindPostgres, "version", "version", 17.6},
		{KindService, "port", "port", 8080.9},
		{KindService, "port", "port", 0.5},
		{KindCluster, "default_rate_limit", "default_rate_limit.burst", limit},
		{KindNamespace, "max_rate_limit", "max_rate_limit.burst", limit},
		{KindService, "rate_limits", "rate_limits.0.burst", []any{map[string]any{"path": "/v1/**", "requests_per_second": 1, "burst": 1.5}}},
	} {
		t.Run(tc.field, func(t *testing.T) {
			doc := documents(t)[tc.kind]
			doc[tc.key] = tc.value

			_, err := parse(t, marshal(t, tc.kind, doc))

			require.ErrorContains(t, err, tc.field+": want a whole number")
			assert.NotContains(t, err.Error(), "\n", "one problem gives one error")
			assert.NotContains(t, err.Error(), "above zero")
		})
	}
}

func TestParseRejectsArmorThatIsNotAnAgeFile(t *testing.T) {
	var block strings.Builder
	w := armor.NewWriter(&block)
	_, err := w.Write([]byte("s3cret"))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	doc := documents(t)[KindVault]
	doc["secrets"] = map[string]any{"KEY": block.String()}

	_, err = parse(t, marshal(t, KindVault, doc))

	assert.ErrorContains(t, err, "secrets.KEY: want an armored age ciphertext")
}

type schema struct {
	Type       any                `json:"type"` // a name, or a list of names
	Const      any                `json:"const"`
	Enum       []any              `json:"enum"`
	Properties map[string]*schema `json:"properties"`
	Items      *schema            `json:"items"`
	Required   []string           `json:"required"`
	// AdditionalProperties is a boolean or a schema.
	AdditionalProperties json.RawMessage `json:"additionalProperties"`
}

// assertType checks that s allows the JSON type that kind is written as. A
// const or an enum states its values instead of a type.
func assertType(t *testing.T, kind reflect.Kind, s *schema, at string) {
	t.Helper()
	if s.Const != nil || s.Enum != nil {
		return
	}
	want, ok := map[reflect.Kind]string{
		reflect.Int: "integer", reflect.Bool: "boolean", reflect.String: "string",
		reflect.Slice: "array", reflect.Struct: "object", reflect.Map: "object",
	}[kind]
	require.True(t, ok, "%s: no JSON type for %s", at, kind)
	if list, ok := s.Type.([]any); ok {
		assert.Contains(t, list, want, at)
	} else {
		assert.Equal(t, want, s.Type, at)
	}
}

// assertProperties checks that s and the type name the same fields, with the
// same types.
func assertProperties(t *testing.T, typ reflect.Type, s *schema, at string) {
	t.Helper()
	if typ.Kind() == reflect.Pointer {
		assertProperties(t, typ.Elem(), s, at)
		return
	}
	assertType(t, typ.Kind(), s, at)
	switch typ.Kind() {
	case reflect.Map:
		var values schema
		require.NoError(t, json.Unmarshal(s.AdditionalProperties, &values), at)
		assertType(t, typ.Elem().Kind(), &values, at+".*")
	case reflect.Slice:
		require.NotNil(t, s.Items, at)
		assertProperties(t, typ.Elem(), s.Items, at)
	case reflect.Struct:
		fields := map[string]reflect.Type{}
		var collect func(reflect.Type)
		collect = func(typ reflect.Type) {
			for i := range typ.NumField() {
				f := typ.Field(i)
				switch name := f.Tag.Get("yaml"); name {
				case "-":
				case ",inline":
					collect(f.Type)
				default:
					fields[name] = f.Type
				}
			}
		}
		collect(typ)
		assert.Len(t, s.Properties, len(fields), at)
		for name, field := range fields {
			if assert.Contains(t, s.Properties, name, at) {
				assertProperties(t, field, s.Properties[name], at+"."+name)
			}
		}
	}
}

// assertRequired checks that leaving a field out of mapping, a part of doc, is
// an error exactly when s requires it. It descends into each mapping s names the
// fields of, and into the first item of each list of them.
func assertRequired(t *testing.T, kind string, doc, mapping map[string]any, s *schema, at string) {
	t.Helper()
	for _, field := range slices.Sorted(maps.Keys(mapping)) {
		// marshal writes the kind, so it cannot be left out.
		if field == "kind" {
			continue
		}
		value, at := mapping[field], at+"."+field
		delete(mapping, field)
		_, err := parse(t, marshal(t, kind, doc))
		assert.Equal(t, slices.Contains(s.Required, field), err != nil, "%s: %v", at, err)
		mapping[field] = value

		child := s.Properties[field]
		if list, ok := value.([]any); ok {
			value, child = list[0], child.Items
		}
		if nested, ok := value.(map[string]any); ok && child.Properties != nil {
			assertRequired(t, kind, doc, nested, child, at)
		}
	}
}

func TestSchemasMatchTypes(t *testing.T) {
	types := map[string]any{
		KindCluster: Cluster{}, KindNamespace: Namespace{}, KindPostgres: Postgres{},
		KindDatabase: Database{}, KindVault: Vault{}, KindService: Service{},
	}
	for kind, value := range types {
		b, err := os.ReadFile(filepath.Join("..", "..", "schemas", kind+".json"))
		require.NoError(t, err)
		var s schema
		require.NoError(t, json.Unmarshal(b, &s))
		assertProperties(t, reflect.TypeOf(value), &s, kind)

		doc := documents(t)[kind]
		assertRequired(t, kind, doc, doc, &s, kind)
	}
}

func TestParseDoesNotQuoteKeysThatCouldForgeLogLines(t *testing.T) {
	const key = `"A\n::error file=x::forged"`
	_, err := parse(t, "kind: service\nenvironment: {"+key+": 1}\n"+
		"grants:\n  - outputs: {"+key+": 1}\n"+
		"---\nkind: vault\nsecrets: {"+key+": plain}\n")

	require.Error(t, err)
	for _, want := range []string{"environment.?: want a string", "grants.0.outputs.?: want a string", "secrets.?: want an armored age ciphertext"} {
		assert.Contains(t, err.Error(), want)
	}
	assert.NotContains(t, err.Error(), "forged")
}

func TestParseRejectsAMalformedField(t *testing.T) {
	backups := func(id string) map[string]any {
		return map[string]any{"endpoint": "e", "bucket": "b", "access_key_id": id, "secret_access_key": "vault:SECRET"}
	}
	for name, tc := range map[string]struct {
		kind, field string
		value       any
		want        string
	}{
		"backup key that is no reference": {KindCluster, "backups", backups("s3cret"), "backups.access_key_id: want vault:KEY"},
		"backup key of another scheme":    {KindCluster, "backups", backups("env:s3cret"), "backups.access_key_id: want vault:KEY"},
		"backup key without a name":       {KindCluster, "backups", backups("vault:"), "backups.access_key_id: want vault:KEY"},
		"minimum version without a v":     {KindCluster, "min_version", "7.0.0", "min_version: want a version as vX.Y.Z"},
		"minimum version of two numbers":  {KindCluster, "min_version", "v7.0", "min_version: want a version as vX.Y.Z"},
		"minimum version, a prerelease":   {KindCluster, "min_version", "v7.0.0-s3cret", "min_version: want a version as vX.Y.Z"},
		"minimum version with no value":   {KindCluster, "min_version", nil, "min_version: is required"},
		"database server outside global":  {KindPostgres, "namespace", "s3cret", "namespace: a database server belongs to the global namespace"},
		"repository without an owner":     {KindNamespace, "repository", "s3cret", "repository: want a GitHub repository as owner/name"},
		"repository with a path":          {KindNamespace, "repository", "s3cret/a/b", "repository: want a GitHub repository as owner/name"},
		"release repository malformed":    {KindNamespace, "release_repositories", []any{"a/b", "s3cret"}, "release_repositories.1: want a GitHub repository as owner/name"},
		"release repository listed twice": {KindNamespace, "release_repositories", []any{"o/s3cret", "O/S3cret"}, "release_repositories.1: is listed twice"},
		"release repository with no name": {KindNamespace, "release_repositories", []any{nil}, "release_repositories.0: is required"},
		"zero cpu":                        {KindNamespace, "cpu", "0", "cpu: want a number above zero"},
		"zero millicores":                 {KindNamespace, "cpu", "0m", "cpu: want a number above zero"},
		"cpu of a service":                {KindService, "cpu", "0m", "cpu: want a number above zero"},
		"domain of a service":             {KindService, "domains", []any{"a.example.com", "s3cret"}, "domains.1: want a lower-case domain name"},
		"domain of a namespace":           {KindNamespace, "domains", []any{"s3cret"}, "domains.0: want a lower-case domain name"},
		"port zero":                       {KindService, "port", 0, "port: want a port from 1 to 65535"},
		"port too high":                   {KindService, "port", 65536, "port: want a port from 1 to 65535"},
		"cpu that is no number":           {KindNamespace, "cpu", "s3cret", "cpu: want a number above zero"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := documents(t)[tc.kind]
			doc[tc.field] = tc.value

			_, err := parse(t, marshal(t, tc.kind, doc))

			require.ErrorContains(t, err, tc.want)
			assert.NotContains(t, err.Error(), "\n", "one problem gives one error")
			assert.NotContains(t, strings.ReplaceAll(err.Error(), "s3cret/postgres/main", ""), "s3cret")
		})
	}
}

func TestParseAcceptsTheLowestAndHighestPort(t *testing.T) {
	for _, port := range []int{1, 65535} {
		doc := documents(t)[KindService]
		doc["port"] = port

		s, err := parse(t, marshal(t, KindService, doc))

		require.NoError(t, err)
		assert.Equal(t, port, s.Services[0].Port)
	}
}

// The YAML reader names no line for some errors.
func TestParseReportsAnErrorWithoutALineOnTheDocument(t *testing.T) {
	docs, err := yamldoc.ParseAll("r.yaml", []byte("# c\nkind: database\nname: !!int s3cret\n"))
	require.NoError(t, err)

	_, err = Parse([]manifest.Resource{{Kind: KindDatabase, File: "r.yaml", Line: docs[0].Line(), Doc: docs[0]}})

	require.ErrorContains(t, err, "r.yaml:2: database: decode r.yaml: ")
	assert.NotContains(t, err.Error(), "s3cret")
}

func TestLineOfFallsBackToTheSourceWithoutADocument(t *testing.T) {
	assert.Equal(t, 7, Source{Line: 7}.LineOf("grants", "0"))
}

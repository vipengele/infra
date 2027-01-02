package deploy

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/secretstore"
)

func TestCheckNamesEveryMissingPrerequisiteAndVaultKey(t *testing.T) {
	f, cluster := newFake(t)
	f.kinds["v1"] = append(f.kinds["v1"], resourceOf("secrets", "Secret", true))
	identity, recipient, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	other, _, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	set := resource.Set{Vaults: []resource.Vault{
		{Namespace: "global", Recipient: recipient + "\n", Secrets: map[string]string{"A": "x"}},
		{Namespace: "empty"},
	}}

	err = cluster.Check(t.Context(), set)
	for _, want := range []string{"cert-manager", "trust-manager", "Linkerd", "Traefik", "vpg-infra vault key set global"} {
		assert.ErrorContains(t, err, want)
	}
	assert.NotContains(t, err.Error(), "empty")
	assert.Empty(t, f.writes)

	for _, p := range prerequisites {
		f.put(object(definitionKind, "", p.definition))
	}
	err = cluster.Check(t.Context(), set)
	require.ErrorContains(t, err, "vault key")
	assert.NotContains(t, err.Error(), "missing")

	putKey := func(entry, value string) {
		o := object(secretKind, "global", kube.VaultKeyName)
		o.SetLabels(map[string]string{})
		o.Object["data"] = map[string]any{entry: base64.StdEncoding.EncodeToString([]byte(value))}
		f.put(o)
	}
	for name, stored := range map[string]struct{ entry, value string }{
		"missing entry":       {"other", identity},
		"another vault's key": {vaultKeyEntry, other},
		"not a key":           {vaultKeyEntry, "AGE-SECRET-KEY-1NOPE"},
	} {
		putKey(stored.entry, stored.value)
		err = cluster.Check(t.Context(), set)
		require.ErrorContains(t, err, "not the one of the vault's recipient", name)
		assert.ErrorContains(t, err, "vpg-infra vault key set global", name)
		assert.NotContains(t, err.Error(), stored.value, name)
	}

	putKey(vaultKeyEntry, identity)
	assert.NoError(t, cluster.Check(t.Context(), set))
}

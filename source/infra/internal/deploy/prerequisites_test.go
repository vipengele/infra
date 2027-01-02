package deploy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

func TestCheckNamesEveryMissingPrerequisiteAndVaultKey(t *testing.T) {
	f, cluster := newFake(t)
	f.kinds["v1"] = append(f.kinds["v1"], resourceOf("secrets", "Secret", true))
	set := resource.Set{Vaults: []resource.Vault{
		{Namespace: "global", Secrets: map[string]string{"A": "x"}},
		{Namespace: "empty"},
	}}

	err := cluster.Check(t.Context(), set)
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

	key := object(secretKind, "global", kube.VaultKeyName)
	key.SetLabels(map[string]string{})
	f.put(key)
	assert.NoError(t, cluster.Check(t.Context(), set))
}

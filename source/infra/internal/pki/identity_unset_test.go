package pki_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/pki"
)

func TestRootIdentityFromEnvReturnsNothingWhenUnset(t *testing.T) {
	t.Setenv(pki.RootIdentityEnvVar, "")
	id, err := pki.RootIdentityFromEnv()
	require.Error(t, err)
	assert.Empty(t, id)
}

package secretstore_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/secretstore"
)

func TestIdentityFromEnvReturnsNothingWhenUnset(t *testing.T) {
	t.Setenv(secretstore.IdentityEnvVar, "")
	id, err := secretstore.IdentityFromEnv()
	require.Error(t, err)
	assert.Empty(t, id)
}

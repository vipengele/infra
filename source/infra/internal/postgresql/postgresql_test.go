package postgresql

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/kube"
)

var component kube.Component = Render

func TestRender(t *testing.T) {
	result, err := component(context.Background(), kube.Input{})

	require.NoError(t, err)
	assert.Empty(t, result.Objects)
	assert.Empty(t, result.Kinds)
}

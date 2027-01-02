package namespaces

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

var component kube.Component = Render

func TestRender(t *testing.T) {
	cloud := resource.Set{Clusters: []resource.Cluster{{Name: "main"}}}

	result, err := component(context.Background(), kube.Input{Set: cloud, ManifestID: "01CLOUD"})
	require.NoError(t, err)
	var names []string
	for _, o := range result.Objects {
		names = append(names, o.GetKind()+"/"+o.GetName())
		assert.Equal(t, map[string]string{kube.LabelManifest: "01CLOUD"}, o.GetLabels())
	}
	assert.Equal(t, []string{"Namespace/global", "Namespace/vpg-infra"}, names)

	infra := resource.Set{Services: []resource.Service{{Name: "api"}}}
	result, err = component(context.Background(), kube.Input{Set: infra, ManifestID: "01INFRA"})
	require.NoError(t, err)
	assert.Empty(t, result.Objects)
	assert.Len(t, result.Kinds, 1)
}

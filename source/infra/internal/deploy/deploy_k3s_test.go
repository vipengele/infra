//go:build k3s

package deploy

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/rand"

	"go.vipengele.org/infra/v6/internal/k3stest"
	"go.vipengele.org/infra/v6/internal/kube"
)

var configMaps = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}

// testCluster returns the test cluster and a name that no other object has. What
// the test deployed without protection is removed when it ends.
func testCluster(t *testing.T) (*Cluster, string) {
	cluster, err := New(k3stest.Config(t))
	require.NoError(t, err)
	t.Cleanup(func() {
		// The API server lists the kind of a removed definition for a moment longer.
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			cluster, err := New(k3stest.Config(t))
			require.NoError(c, err)
			_, err = cluster.Deploy(context.Background(), manifestID, rendered())
			require.NoError(c, err)
		}, time.Minute, 200*time.Millisecond)
	})
	return cluster, "k3stest-" + rand.String(8)
}

func configMap(namespace, name, value string) kube.Object {
	o := object(configMapGVK, namespace, name)
	o.Object["data"] = map[string]any{"key": value}
	return o
}

// gone reports whether an object is deleted, or is being deleted.
func gone(t *testing.T, cluster *Cluster, o kube.Object) bool {
	got, err := cluster.Get(t.Context(), o.GroupVersionKind(), o.GetNamespace(), o.GetName())
	if apierrors.IsNotFound(err) {
		return true
	}
	require.NoError(t, err)
	return got.GetDeletionTimestamp() != nil
}

func TestK3sDeployAppliesAndRemoves(t *testing.T) {
	cluster, name := testCluster(t)
	namespace, role, widget := object(namespaceGVK, "", name), object(clusterRoleGVK, "", name), object(widgetGVK, name, "one")
	first, second := configMap(name, "first", "a"), configMap(name, "second", "a")

	report, err := cluster.Deploy(t.Context(), manifestID, rendered(widget, first, second, role, namespace, widgets()))
	require.NoError(t, err)
	assert.Empty(t, report)
	for _, o := range []kube.Object{namespace, role, widget, first, second, widgets()} {
		assert.False(t, gone(t, cluster, o), describe(o))
	}

	report, err = cluster.Deploy(t.Context(), manifestID, rendered(namespace, first))
	require.NoError(t, err)
	assert.Equal(t, []string{
		"ClusterRole " + name, "Widget " + name + "/one", "ConfigMap " + name + "/second",
		"CustomResourceDefinition widgets.example.com",
	}, described(report.Removed))
	assert.Empty(t, report.Kept)
	for _, o := range []kube.Object{role, widget, second, widgets()} {
		assert.True(t, gone(t, cluster, o), describe(o))
	}
	assert.False(t, gone(t, cluster, first))
}

func TestK3sDeployUndoesHandChanges(t *testing.T) {
	cluster, name := testCluster(t)
	namespace, changed, deleted := object(namespaceGVK, "", name), configMap(name, "changed", "a"), configMap(name, "deleted", "a")
	results := rendered(namespace, changed, deleted)
	_, err := cluster.Deploy(t.Context(), manifestID, results)
	require.NoError(t, err)

	byHand := k3stest.Client(t, k3stest.Config(t)).Resource(configMaps).Namespace(name)
	_, err = byHand.Patch(t.Context(), "changed", types.MergePatchType, []byte(`{"data":{"key":"b"}}`), metav1.PatchOptions{FieldManager: "kubectl-edit"})
	require.NoError(t, err)
	require.NoError(t, byHand.Delete(t.Context(), "deleted", metav1.DeleteOptions{}))

	_, err = cluster.Deploy(t.Context(), manifestID, results)
	require.NoError(t, err)
	for _, want := range []kube.Object{changed, deleted} {
		got, err := cluster.Get(t.Context(), configMapGVK, name, want.GetName())
		require.NoError(t, err)
		assert.Equal(t, want.Object["data"], got.Object["data"])
	}
}

func TestK3sDeployKeepsProtectedObjects(t *testing.T) {
	cluster, name := testCluster(t)
	namespace, orders := object(namespaceGVK, "", name), configMap(name, "orders", "a")
	deploy := func(objects ...kube.Object) Report {
		report, err := cluster.Deploy(t.Context(), manifestID, rendered(objects...))
		require.NoError(t, err)
		return report
	}

	deploy(namespace, protect(configMap(name, "orders", "a")))
	assert.Equal(t, map[string]string{"ConfigMap " + name + "/orders": "ConfigMap " + name + "/orders"}, reasons(deploy(namespace).Kept))
	assert.Equal(t, map[string]string{
		"ConfigMap " + name + "/orders": "ConfigMap " + name + "/orders",
		"Namespace " + name:             "ConfigMap " + name + "/orders",
	}, reasons(deploy().Kept))
	assert.False(t, gone(t, cluster, orders))
	assert.False(t, gone(t, cluster, namespace))

	assert.Empty(t, deploy(namespace, orders))
	assert.Equal(t, []string{"ConfigMap " + name + "/orders", "Namespace " + name}, described(deploy().Removed))
	assert.True(t, gone(t, cluster, orders))
	assert.True(t, gone(t, cluster, namespace))
}

func TestK3sFailedApplyRemovesNothing(t *testing.T) {
	cluster, name := testCluster(t)
	namespace, old := object(namespaceGVK, "", name), configMap(name, "old", "a")
	_, err := cluster.Deploy(t.Context(), manifestID, rendered(namespace, old))
	require.NoError(t, err)

	_, err = cluster.Deploy(t.Context(), manifestID, rendered(namespace, configMap(name+"-absent", "new", "a")))
	assert.ErrorContains(t, err, "apply ConfigMap "+name+"-absent/new")
	assert.False(t, gone(t, cluster, old))
}

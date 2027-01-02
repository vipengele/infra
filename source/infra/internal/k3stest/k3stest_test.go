//go:build k3s

package k3stest_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"go.vipengele.org/infra/v6/internal/k3stest"
)

var pods = schema.GroupVersionResource{Version: "v1", Resource: "pods"}

// The proxy and the containers Linkerd adds have to meet the restricted Pod
// Security standard, or no service of a restricted namespace can be meshed.
func TestMeshedPodStartsInRestrictedNamespace(t *testing.T) {
	client := k3stest.Client(t, k3stest.Config(t))
	namespace := k3stest.Namespace(t, client,
		map[string]string{"pod-security.kubernetes.io/enforce": "restricted"},
		map[string]string{"linkerd.io/inject": "enabled"})

	pod := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata":   map[string]any{"name": "meshed"},
		"spec": map[string]any{
			"securityContext": map[string]any{
				"runAsNonRoot":   true,
				"seccompProfile": map[string]any{"type": "RuntimeDefault"},
			},
			"containers": []any{map[string]any{
				"name":  "pause",
				"image": "registry.k8s.io/pause:3.10",
				"securityContext": map[string]any{
					"allowPrivilegeEscalation": false,
					"capabilities":             map[string]any{"drop": []any{"ALL"}},
				},
			}},
		},
	}}
	_, err := client.Resource(pods).Namespace(namespace).Create(t.Context(), pod, metav1.CreateOptions{})
	require.NoError(t, err)

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		got, err := client.Resource(pods).Namespace(namespace).Get(t.Context(), "meshed", metav1.GetOptions{})
		require.NoError(c, err)
		assert.Contains(c, containerNames(got), "linkerd-proxy")
		conditions, _, err := unstructured.NestedSlice(got.Object, "status", "conditions")
		require.NoError(c, err)
		assert.True(c, ready(conditions), "the pod is not ready: %v", got.Object["status"])
	}, 3*time.Minute, 2*time.Second)
}

// containerNames lists every container of pod. Linkerd puts its proxy in either
// field, depending on whether it runs as a native sidecar.
func containerNames(pod *unstructured.Unstructured) []string {
	var names []string
	for _, field := range []string{"containers", "initContainers"} {
		containers, _, _ := unstructured.NestedSlice(pod.Object, "spec", field)
		for _, container := range containers {
			name, _ := container.(map[string]any)["name"].(string)
			names = append(names, name)
		}
	}
	return names
}

func ready(conditions []any) bool {
	for _, condition := range conditions {
		c, _ := condition.(map[string]any)
		if c["type"] == "Ready" {
			return c["status"] == "True"
		}
	}
	return false
}

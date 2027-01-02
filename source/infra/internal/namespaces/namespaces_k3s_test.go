//go:build k3s

package namespaces

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"go.vipengele.org/infra/v6/internal/k3stest"
	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/validate"
)

var pods = schema.GroupVersionResource{Version: "v1", Resource: "pods"}

var resources = map[schema.GroupVersionKind]schema.GroupVersionResource{
	namespaceKind:     {Version: "v1", Resource: "namespaces"},
	resourceQuotaKind: {Version: "v1", Resource: "resourcequotas"},
	limitRangeKind:    {Version: "v1", Resource: "limitranges"},
	networkPolicyKind: {Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"},
	policyKind:        policies,
	bindingKind:       bindings,
	nodeKind:          {Version: "v1", Resource: "nodes"},
}

// reader reads the test cluster, in the kinds resources holds.
type reader struct{ client dynamic.Interface }

func (r reader) Get(ctx context.Context, kind schema.GroupVersionKind, namespace, name string) (kube.Object, error) {
	return r.client.Resource(resources[kind]).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (r reader) List(ctx context.Context, kind schema.GroupVersionKind, namespace string, selector labels.Selector) ([]kube.Object, error) {
	list, err := r.client.Resource(resources[kind]).Namespace(namespace).List(ctx, metav1.ListOptions{LabelSelector: selector.String()})
	if err != nil {
		return nil, err
	}
	var objects []kube.Object
	for i := range list.Items {
		objects = append(objects, &list.Items[i])
	}
	return objects, nil
}

// applyExample creates what the example cloud manifest renders, and removes it
// when the test ends.
func applyExample(t *testing.T, client dynamic.Interface) {
	m, _, err := validate.Load("../../examples/cloud/vpg-infra.yaml")
	require.NoError(t, err)
	result, err := Render(t.Context(), kube.Input{Set: m.Set, ManifestID: m.ID, Cluster: reader{client}})
	require.NoError(t, err)
	kube.SortForApply(result.Objects)

	for _, o := range result.Objects {
		var objects dynamic.ResourceInterface = client.Resource(resources[o.GroupVersionKind()])
		if o.GetNamespace() != "" {
			objects = client.Resource(resources[o.GroupVersionKind()]).Namespace(o.GetNamespace())
		}
		_, err := objects.Create(t.Context(), o, metav1.CreateOptions{})
		require.NoError(t, err)
		// Cleanups run last first, which removes what confines after what it
		// confines. A namespace takes what is in it along.
		t.Cleanup(func() {
			err := objects.Delete(context.Background(), o.GetName(), metav1.DeleteOptions{})
			if !apierrors.IsNotFound(err) {
				require.NoError(t, err)
			}
			// The next test cannot create a namespace that is still being removed.
			require.EventuallyWithT(t, func(c *assert.CollectT) {
				_, err := objects.Get(context.Background(), o.GetName(), metav1.GetOptions{})
				assert.True(c, apierrors.IsNotFound(err), "%s %s is still there: %v", o.GetKind(), o.GetName(), err)
			}, 2*time.Minute, 200*time.Millisecond)
		})
	}
}

// pod meets the restricted Pod Security standard and sets no limit.
func pod(t *testing.T, name string) *unstructured.Unstructured {
	o := decode(t, `{
	  "apiVersion": "v1", "kind": "Pod",
	  "spec": {
	    "securityContext": {"runAsNonRoot": true, "seccompProfile": {"type": "RuntimeDefault"}},
	    "containers": [{
	      "name": "pause", "image": "registry.k8s.io/pause:3.10",
	      "securityContext": {"allowPrivilegeEscalation": false, "capabilities": {"drop": ["ALL"]}}
	    }]
	  }
	}`)
	o.SetName(name)
	return o
}

// limitsOf is the resource limits of the container called name, in either list
// of containers.
func limitsOf(pod *unstructured.Unstructured, name string) map[string]string {
	for _, field := range []string{"containers", "initContainers"} {
		containers, _, _ := unstructured.NestedSlice(pod.Object, "spec", field)
		for _, container := range containers {
			c, _ := container.(map[string]any)
			if c["name"] == name {
				limits, _, _ := unstructured.NestedStringMap(c, "resources", "limits")
				return limits
			}
		}
	}
	return nil
}

func TestDeclaredNamespaceIsLimited(t *testing.T) {
	client := k3stest.Client(t, k3stest.Config(t))
	applyExample(t, client)
	shop := client.Resource(pods).Namespace("shop")
	dryRun := metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}

	// A new namespace takes a moment to get its service account and the status of
	// its quota, and the API server to enforce a new policy.
	critical := pod(t, "critical")
	require.NoError(t, unstructured.SetNestedField(critical.Object, "system-cluster-critical", "spec", "priorityClassName"))
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		_, err := shop.Create(t.Context(), critical, dryRun)
		assert.ErrorContains(c, err, priorityClassRefusal)
	}, time.Minute, 200*time.Millisecond)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		_, err := shop.Create(t.Context(), pod(t, "meshed"), metav1.CreateOptions{})
		assert.NoError(c, err)
	}, time.Minute, 200*time.Millisecond)

	t.Run("meshed pod runs", func(t *testing.T) {
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			got, err := shop.Get(t.Context(), "meshed", metav1.GetOptions{})
			require.NoError(c, err)
			proxy := limitsOf(got, "linkerd-proxy")
			assert.Equal(c, kube.SidecarMemory, proxy["memory"])
			assert.Equal(c, kube.SidecarCPU, proxy["cpu"])
			assert.Equal(c, defaultMemory, limitsOf(got, "pause")["memory"])
			assert.Equal(c, kube.DefaultServiceCPU, limitsOf(got, "pause")["cpu"])
			conditions, _, err := unstructured.NestedSlice(got.Object, "status", "conditions")
			require.NoError(c, err)
			assert.True(c, ready(conditions), "the pod is not ready: %v", got.Object["status"])
		}, 3*time.Minute, 2*time.Second)
	})

	t.Run("over the quota", func(t *testing.T) {
		o := pod(t, "big")
		containers, _, err := unstructured.NestedSlice(o.Object, "spec", "containers")
		require.NoError(t, err)
		containers[0].(map[string]any)["resources"] = map[string]any{"limits": map[string]any{"memory": "3Gi"}}
		require.NoError(t, unstructured.SetNestedSlice(o.Object, containers, "spec", "containers"))

		_, err = shop.Create(t.Context(), o, metav1.CreateOptions{})

		assert.ErrorContains(t, err, "exceeded quota")
	})

	t.Run("zero limits", func(t *testing.T) {
		o := pod(t, "unlimited")
		containers, _, err := unstructured.NestedSlice(o.Object, "spec", "containers")
		require.NoError(t, err)
		containers[0].(map[string]any)["resources"] = map[string]any{"limits": map[string]any{
			"memory": "0", "cpu": "0", "ephemeral-storage": "0",
		}}
		require.NoError(t, unstructured.SetNestedSlice(o.Object, containers, "spec", "containers"))

		_, err = shop.Create(t.Context(), o, metav1.CreateOptions{})

		assert.ErrorContains(t, err, "minimum memory usage per Container is "+minMemory)
		assert.ErrorContains(t, err, "minimum cpu usage per Container is "+minCPU)
		assert.ErrorContains(t, err, "minimum ephemeral-storage usage per Container is "+minEphemeralStorage)
	})

	t.Run("anti-affinity across namespaces", func(t *testing.T) {
		o := pod(t, "repelling")
		require.NoError(t, unstructured.SetNestedSlice(o.Object,
			[]any{map[string]any{
				"topologyKey":       "kubernetes.io/hostname",
				"labelSelector":     map[string]any{},
				"namespaceSelector": map[string]any{},
			}},
			"spec", "affinity", "podAntiAffinity", "requiredDuringSchedulingIgnoredDuringExecution"))

		require.EventuallyWithT(t, func(c *assert.CollectT) {
			_, err := shop.Create(t.Context(), o, dryRun)
			assert.ErrorContains(c, err, "exceeded quota: "+affinityQuotaName)
		}, time.Minute, 200*time.Millisecond)
	})

	t.Run("privileged", func(t *testing.T) {
		o := pod(t, "privileged")
		containers, _, err := unstructured.NestedSlice(o.Object, "spec", "containers")
		require.NoError(t, err)
		// The API server takes no privileged container that forbids escalation.
		containers[0].(map[string]any)["securityContext"] = map[string]any{"privileged": true}
		require.NoError(t, unstructured.SetNestedSlice(o.Object, containers, "spec", "containers"))

		_, err = shop.Create(t.Context(), o, metav1.CreateOptions{})

		assert.ErrorContains(t, err, "violates PodSecurity")
		assert.ErrorContains(t, err, "privileged")
	})

	t.Run("host path", func(t *testing.T) {
		o := pod(t, "hostpath")
		require.NoError(t, unstructured.SetNestedSlice(o.Object,
			[]any{map[string]any{"name": "root", "hostPath": map[string]any{"path": "/"}}}, "spec", "volumes"))

		_, err := shop.Create(t.Context(), o, metav1.CreateOptions{})

		assert.ErrorContains(t, err, "violates PodSecurity")
		assert.ErrorContains(t, err, "hostPath")
	})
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

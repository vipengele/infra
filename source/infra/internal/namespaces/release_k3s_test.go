//go:build k3s

package namespaces

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/util/retry"

	"go.vipengele.org/infra/v6/internal/k3stest"
	"go.vipengele.org/infra/v6/internal/kube"
)

var (
	deployments  = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	configMaps   = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	roleBindings = schema.GroupVersionResource{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "rolebindings"}
	policies     = schema.GroupVersionResource{Group: "admissionregistration.k8s.io", Version: "v1", Resource: "validatingadmissionpolicies"}
	bindings     = policies.GroupVersion().WithResource("validatingadmissionpolicybindings")
)

const refusal = "a release may change the images of a Deployment's containers and nothing else"

// shop has no replicas, so that the test starts no pod.
const shop = `{
  "apiVersion": "apps/v1", "kind": "Deployment",
  "metadata": {
    "name": "shop", "labels": {"team": "a"}, "annotations": {"note": "a"}, "finalizers": ["example.com/a"]
  },
  "spec": {
    "replicas": 0,
    "selector": {"matchLabels": {"app": "shop"}},
    "template": {
      "metadata": {"labels": {"app": "shop"}, "annotations": {"note": "a"}},
      "spec": {
        "volumes": [{"name": "data", "emptyDir": {}}],
        "initContainers": [{"name": "init", "image": "example.com/init:1"}],
        "containers": [
          {"name": "web", "image": "example.com/web:1", "env": [{"name": "MODE", "value": "a"}],
           "resources": {"limits": {"memory": "64Mi"}}},
          {"name": "side", "image": "example.com/side:1"}
        ]
      }
    }
  }
}`

// releaseCluster enforces the release policy and returns an administrator's and a
// release caller's view of the Deployments of a namespace that holds shop. RBAC
// lets the release caller do everything in the namespace, so only the policy
// stands in its way.
func releaseCluster(t *testing.T) (admin, release dynamic.ResourceInterface) {
	ctx := t.Context()
	config := k3stest.Config(t)
	client := k3stest.Client(t, config)
	namespace := k3stest.Namespace(t, client, nil, nil)

	for i, o := range releaseObjects("01CLOUD") {
		resource := client.Resource([]schema.GroupVersionResource{policies, bindings}[i])
		_, err := resource.Create(ctx, o, metav1.CreateOptions{})
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, resource.Delete(context.Background(), o.GetName(), metav1.DeleteOptions{}))
		})
	}

	group := kube.ReleaseGroup("acme/shop")
	_, err := client.Resource(roleBindings).Namespace(namespace).Create(ctx, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "rbac.authorization.k8s.io/v1",
		"kind":       "RoleBinding",
		"metadata":   map[string]any{"name": "release"},
		"roleRef":    map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "cluster-admin"},
		"subjects":   []any{map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "Group", "name": group}},
	}}, metav1.CreateOptions{})
	require.NoError(t, err)

	// The garbage collector deletes an object whose owner does not exist.
	owner, err := client.Resource(configMaps).Namespace(namespace).Create(ctx,
		decode(t, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"owner"}}`), metav1.CreateOptions{})
	require.NoError(t, err)
	deployment := decode(t, shop)
	deployment.SetOwnerReferences([]metav1.OwnerReference{
		{APIVersion: "v1", Kind: "ConfigMap", Name: owner.GetName(), UID: owner.GetUID()},
	})
	admin = client.Resource(deployments).Namespace(namespace)
	_, err = admin.Create(ctx, deployment, metav1.CreateOptions{})
	require.NoError(t, err)
	t.Cleanup(func() {
		// The namespace is not removed while the finalizer is there.
		_, err := admin.Patch(context.Background(), "shop", types.MergePatchType,
			[]byte(`{"metadata":{"finalizers":null}}`), metav1.PatchOptions{})
		require.NoError(t, err)
	})

	config.Impersonate = rest.ImpersonationConfig{UserName: "release", Groups: []string{group, "system:authenticated"}}
	release = k3stest.Client(t, config).Resource(deployments).Namespace(namespace)

	// The API server enforces a new policy only after a moment.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		_, err := release.Patch(ctx, "shop", types.MergePatchType, []byte(`{"spec":{"paused":true}}`),
			metav1.PatchOptions{DryRun: []string{metav1.DryRunAll}})
		assert.ErrorContains(c, err, refusal)
	}, time.Minute, 200*time.Millisecond)
	return admin, release
}

func decode(t *testing.T, text string) *unstructured.Unstructured {
	o := &unstructured.Unstructured{}
	require.NoError(t, json.Unmarshal([]byte(text), &o.Object))
	return o
}

func TestReleaseChangesImages(t *testing.T) {
	admin, release := releaseCluster(t)

	for name, patch := range map[string]struct {
		kind types.PatchType
		body string
	}{
		"one":             {types.StrategicMergePatchType, `{"spec":{"template":{"spec":{"containers":[{"name":"web","image":"example.com/web:2"}]}}}}`},
		"every container": {types.JSONPatchType, `[{"op":"replace","path":"/spec/template/spec/containers/0/image","value":"example.com/web:3"},{"op":"replace","path":"/spec/template/spec/containers/1/image","value":"example.com/side:3"}]`},
		"nothing":         {types.MergePatchType, `{}`},
		"server-side apply": {types.ApplyPatchType,
			`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"shop"},"spec":{"template":{"spec":{"containers":[{"name":"web","image":"example.com/web:4"}]}}}}`},
	} {
		t.Run(name, func(t *testing.T) {
			options := metav1.PatchOptions{}
			if patch.kind == types.ApplyPatchType {
				force := true
				options = metav1.PatchOptions{FieldManager: "release", Force: &force}
			}
			_, err := release.Patch(t.Context(), "shop", patch.kind, []byte(patch.body), options)
			require.NoError(t, err)
		})
	}

	t.Run("whole object", func(t *testing.T) {
		// The Deployment controller writes the object too. A write that is based on
		// an older version conflicts.
		require.NoError(t, retry.RetryOnConflict(retry.DefaultBackoff, func() error {
			o, err := release.Get(t.Context(), "shop", metav1.GetOptions{})
			require.NoError(t, err)
			containers, _, err := unstructured.NestedSlice(o.Object, "spec", "template", "spec", "containers")
			require.NoError(t, err)
			containers[0].(map[string]any)["image"] = "example.com/web:5"
			require.NoError(t, unstructured.SetNestedSlice(o.Object, containers, "spec", "template", "spec", "containers"))
			_, err = release.Update(t.Context(), o, metav1.UpdateOptions{})
			return err
		}))
	})

	// Other callers are not limited.
	_, err := admin.Patch(t.Context(), "shop", types.MergePatchType, []byte(`{"spec":{"paused":true}}`), metav1.PatchOptions{})
	require.NoError(t, err)
}

func TestReleaseChangesNothingElse(t *testing.T) {
	admin, release := releaseCluster(t)
	before, err := admin.Get(t.Context(), "shop", metav1.GetOptions{})
	require.NoError(t, err)

	const pod, web = "/spec/template/spec", "/spec/template/spec/containers/0"
	for name, operations := range map[string]string{
		"label added":                 `{"op":"add","path":"/metadata/labels/x","value":"b"}`,
		"label changed":               `{"op":"replace","path":"/metadata/labels/team","value":"b"}`,
		"labels removed":              `{"op":"remove","path":"/metadata/labels"}`,
		"annotation added":            `{"op":"add","path":"/metadata/annotations/x","value":"b"}`,
		"annotations removed":         `{"op":"remove","path":"/metadata/annotations"}`,
		"finalizer added":             `{"op":"add","path":"/metadata/finalizers/-","value":"example.com/b"}`,
		"finalizers removed":          `{"op":"remove","path":"/metadata/finalizers"}`,
		"owner changed":               `{"op":"replace","path":"/metadata/ownerReferences/0/name","value":"b"}`,
		"owners removed":              `{"op":"remove","path":"/metadata/ownerReferences"}`,
		"replicas":                    `{"op":"replace","path":"/spec/replicas","value":1}`,
		"replicas removed":            `{"op":"remove","path":"/spec/replicas"}`,
		"strategy":                    `{"op":"replace","path":"/spec/strategy","value":{"type":"Recreate"}}`,
		"absent spec field":           `{"op":"add","path":"/spec/minReadySeconds","value":5}`,
		"pod label":                   `{"op":"add","path":"/spec/template/metadata/labels/x","value":"b"}`,
		"pod annotation added":        `{"op":"add","path":"/spec/template/metadata/annotations/x","value":"b"}`,
		"pod annotations removed":     `{"op":"remove","path":"/spec/template/metadata/annotations"}`,
		"service account":             `{"op":"add","path":"` + pod + `/serviceAccountName","value":"b"}`,
		"host network":                `{"op":"add","path":"` + pod + `/hostNetwork","value":true}`,
		"pod security context":        `{"op":"add","path":"` + pod + `/securityContext/runAsUser","value":0}`,
		"volume source":               `{"op":"replace","path":"` + pod + `/volumes/0","value":{"name":"data","hostPath":{"path":"/"}}}`,
		"image of a volume":           `{"op":"replace","path":"` + pod + `/volumes/0","value":{"name":"data","image":{"reference":"example.com/b:1"}}}`,
		"volumes removed":             `{"op":"remove","path":"` + pod + `/volumes"}`,
		"image of an init container":  `{"op":"replace","path":"` + pod + `/initContainers/0/image","value":"example.com/b:1"}`,
		"init container added":        `{"op":"add","path":"` + pod + `/initContainers/-","value":{"name":"b","image":"example.com/b:1"}}`,
		"init containers removed":     `{"op":"remove","path":"` + pod + `/initContainers"}`,
		"container added":             `{"op":"add","path":"` + pod + `/containers/-","value":{"name":"b","image":"example.com/b:1"}}`,
		"container removed":           `{"op":"remove","path":"` + pod + `/containers/1"}`,
		"container renamed":           `{"op":"replace","path":"` + web + `/name","value":"b"}`,
		"containers reordered":        `{"op":"move","from":"` + web + `","path":"` + pod + `/containers/1"}`,
		"container replaced":          `{"op":"replace","path":"` + web + `","value":{"name":"web","image":"example.com/web:2"}}`,
		"command":                     `{"op":"add","path":"` + web + `/command","value":["sh"]}`,
		"environment value":           `{"op":"replace","path":"` + web + `/env/0/value","value":"b"}`,
		"environment removed":         `{"op":"remove","path":"` + web + `/env"}`,
		"memory limit":                `{"op":"replace","path":"` + web + `/resources/limits/memory","value":"1Gi"}`,
		"pull policy":                 `{"op":"replace","path":"` + web + `/imagePullPolicy","value":"Never"}`,
		"privileged":                  `{"op":"add","path":"` + web + `/securityContext","value":{"privileged":true}}`,
		"empty object where none was": `{"op":"add","path":"` + web + `/securityContext","value":{}}`,
		"image and another field": `{"op":"replace","path":"` + web + `/image","value":"example.com/web:2"},` +
			`{"op":"add","path":"` + web + `/args","value":["b"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := release.Patch(t.Context(), "shop", types.JSONPatchType, []byte("["+operations+"]"), metav1.PatchOptions{})
			assert.ErrorContains(t, err, refusal)
		})
	}

	t.Run("scale", func(t *testing.T) {
		_, err := release.Patch(t.Context(), "shop", types.MergePatchType, []byte(`{"spec":{"replicas":1}}`), metav1.PatchOptions{}, "scale")
		assert.ErrorContains(t, err, refusal)
	})
	t.Run("status", func(t *testing.T) {
		for _, patch := range []string{`{"status":{"replicas":1}}`, `{"metadata":{"annotations":{"x":"b"}}}`} {
			_, err := release.Patch(t.Context(), "shop", types.MergePatchType, []byte(patch), metav1.PatchOptions{}, "status")
			assert.ErrorContains(t, err, refusal, patch)
		}
	})
	t.Run("create", func(t *testing.T) {
		o := decode(t, shop)
		o.SetName("other")
		_, err := release.Create(t.Context(), o, metav1.CreateOptions{})
		assert.ErrorContains(t, err, refusal)
	})
	t.Run("delete", func(t *testing.T) {
		assert.ErrorContains(t, release.Delete(t.Context(), "shop", metav1.DeleteOptions{}), refusal)
	})

	after, err := admin.Get(t.Context(), "shop", metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, before.Object["spec"], after.Object["spec"])
}

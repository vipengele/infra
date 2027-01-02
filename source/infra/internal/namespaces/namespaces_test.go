package namespaces

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

var component kube.Component = Render

// render is the objects of set, by kind, namespace and name.
func render(t *testing.T, set resource.Set) map[string]kube.Object {
	result, err := component(context.Background(), kube.Input{Set: set, ManifestID: "01CLOUD", Cluster: nodes{node("203.0.113.7")}})
	require.NoError(t, err)
	objects := map[string]kube.Object{}
	for _, o := range result.Objects {
		objects[o.GetKind()+"/"+o.GetNamespace()+"/"+o.GetName()] = o
		assert.Equal(t, "01CLOUD", o.GetLabels()[kube.LabelManifest])
		// The engine removes only objects of the kinds listed.
		assert.Contains(t, result.Kinds, o.GroupVersionKind())
	}
	require.Len(t, objects, len(result.Objects))
	return objects
}

func cloud(namespaces ...resource.Namespace) resource.Set {
	return resource.Set{
		Clusters: []resource.Cluster{
			{Name: "main", DefaultRateLimit: &resource.RateLimit{RequestsPerSecond: 20, Burst: 40}},
		},
		Namespaces: namespaces,
	}
}

func TestRender(t *testing.T) {
	objects := render(t, cloud(resource.Namespace{
		Name:            "shop",
		Manifest:        "01SHOP",
		Repository:      "example/shop",
		Memory:          "2Gi",
		CPU:             "1500m",
		GlobalResources: []string{"global/postgres/main", "global/postgres/other"},
		Domains:         []string{"shop.example.com", "example.org"},
		MaxRateLimit:    &resource.RateLimit{RequestsPerSecond: 100, Burst: 200},
	}))
	assert.Len(t, objects, 26)

	assert.Equal(t, "restricted", objects["Namespace//global"].GetLabels()[podSecurityLabel])
	assert.Contains(t, objects, "Namespace//vpg-infra")

	shop := objects["Namespace//shop"]
	require.NotNil(t, shop)
	assert.Equal(t, "restricted", shop.GetLabels()[podSecurityLabel])
	assert.Equal(t, map[string]string{
		annotationDeployManifest:               "01SHOP",
		annotationRepository:                   "example/shop",
		annotationDomains:                      "shop.example.com,example.org",
		annotationGlobalResources:              "global/postgres/main,global/postgres/other",
		annotationMaxRequests:                  "100",
		annotationMaxBurst:                     "200",
		"linkerd.io/inject":                    "enabled",
		"config.linkerd.io/proxy-memory-limit": "64Mi",
		"config.linkerd.io/proxy-cpu-limit":    "100m",
	}, shop.GetAnnotations())

	quota := objects["ResourceQuota/shop/vpg-infra"]
	require.NotNil(t, quota)
	hard, _, err := unstructured.NestedStringMap(quota.Object, "spec", "hard")
	require.NoError(t, err)
	assert.Equal(t, "2Gi", hard["limits.memory"])
	assert.Equal(t, "1500m", hard["limits.cpu"])
	assert.Equal(t, "20Gi", hard["limits.ephemeral-storage"])
	assert.Equal(t, "0", hard["persistentvolumeclaims"])
	assert.Equal(t, "500", hard["count/pods"])
	assert.Equal(t, "20", hard["count/certificates.cert-manager.io"])
	assert.Equal(t, "60", hard["count/jobs.batch"])

	affinity := objects["ResourceQuota/shop/"+affinityQuotaName]
	require.NotNil(t, affinity)
	assert.Equal(t, map[string]any{
		"hard": map[string]any{"pods": "0"},
		"scopeSelector": map[string]any{"matchExpressions": []any{map[string]any{
			"scopeName": "CrossNamespacePodAffinity",
			"operator":  "Exists",
		}}},
	}, affinity.Object["spec"])

	defaults := objects["LimitRange/shop/vpg-infra"]
	require.NotNil(t, defaults)
	limits, _, err := unstructured.NestedSlice(defaults.Object, "spec", "limits")
	require.NoError(t, err)
	assert.Equal(t, []any{map[string]any{
		"type":    "Container",
		"default": map[string]any{"memory": "128Mi", "cpu": "500m", "ephemeral-storage": "256Mi"},
		"min":     map[string]any{"memory": "1Mi", "cpu": "1m", "ephemeral-storage": "1Mi"},
	}}, limits)
}

// A namespace with no maximum of its own has the cluster's default limit as its
// maximum, and every annotation a policy reads.
func TestRenderDefaultRateLimit(t *testing.T) {
	annotations := render(t, cloud(resource.Namespace{Name: "shop"}))["Namespace//shop"].GetAnnotations()

	assert.Equal(t, "20", annotations[annotationMaxRequests])
	assert.Equal(t, "40", annotations[annotationMaxBurst])
	for _, key := range []string{annotationDomains, annotationGlobalResources} {
		value, ok := annotations[key]
		assert.True(t, ok, key)
		assert.Empty(t, value, key)
	}
}

// A policy that no binding names is never enforced.
func TestPriorityClassBindingNamesPolicy(t *testing.T) {
	objects := render(t, cloud())

	policy := objects["ValidatingAdmissionPolicy//"+priorityClassPolicy]
	binding := objects["ValidatingAdmissionPolicyBinding//"+priorityClassPolicy]
	require.NotNil(t, policy)
	require.NotNil(t, binding)
	name, _, err := unstructured.NestedString(binding.Object, "spec", "policyName")
	require.NoError(t, err)
	assert.Equal(t, policy.GetName(), name)
}

// A pod that names a priority class stays updatable, so its finalizers can be
// removed.
func TestPriorityClassPolicyChecksOnlyCreate(t *testing.T) {
	policy := render(t, cloud())["ValidatingAdmissionPolicy//"+priorityClassPolicy]
	require.NotNil(t, policy)

	rules, _, err := unstructured.NestedSlice(policy.Object, "spec", "matchConstraints", "resourceRules")
	require.NoError(t, err)
	require.Len(t, rules, 1)
	assert.Equal(t, []any{"CREATE"}, rules[0].(map[string]any)["operations"])
}

func TestRenderInfraManifest(t *testing.T) {
	infra := resource.Set{Services: []resource.Service{{Name: "api"}}}

	result, err := component(context.Background(), kube.Input{Set: infra, ManifestID: "01INFRA"})

	require.NoError(t, err)
	assert.Empty(t, result.Objects)
	assert.Len(t, result.Kinds, 6)
}

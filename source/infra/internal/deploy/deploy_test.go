package deploy

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"go.vipengele.org/infra/v6/internal/kube"
)

func TestRenderGivesNothingWhenAComponentFails(t *testing.T) {
	works := func(context.Context, kube.Input) (kube.Result, error) { return rendered()[0], nil }
	fails := func(context.Context, kube.Input) (kube.Result, error) { return rendered()[0], errors.New("boom") }

	results, err := Render(t.Context(), kube.Input{}, []kube.Component{works, works})
	require.NoError(t, err)
	assert.Len(t, results, 2)

	results, err = Render(t.Context(), kube.Input{}, []kube.Component{works, fails, works})
	assert.ErrorContains(t, err, "boom")
	assert.Nil(t, results)
}

func TestDeployAppliesInOrderAndRemovesInReverse(t *testing.T) {
	f, cluster := newFake(t)
	f.put(
		object(namespaceGVK, "", "old"),
		object(quotaGVK, "shop", "old"),
		object(configMapGVK, "shop", "old"),
		object(clusterRoleGVK, "", "old"),
		object(bindingGVK, "", "old"),
	)

	report, err := cluster.Deploy(t.Context(), manifestID, rendered(
		object(bindingGVK, "", "new"),
		object(configMapGVK, "shop", "new"),
		object(quotaGVK, "shop", "new"),
		object(namespaceGVK, "", "shop"),
	))
	require.NoError(t, err)
	assert.Equal(t, []string{
		"PATCH /api/v1/namespaces/shop",
		"PATCH /api/v1/namespaces/shop/resourcequotas/new",
		"PATCH /api/v1/namespaces/shop/configmaps/new",
		"PATCH /apis/rbac.authorization.k8s.io/v1/clusterrolebindings/new",
		"DELETE /apis/rbac.authorization.k8s.io/v1/clusterrolebindings/old",
		"DELETE /apis/rbac.authorization.k8s.io/v1/clusterroles/old",
		"DELETE /api/v1/namespaces/shop/configmaps/old",
		"DELETE /api/v1/namespaces/shop/resourcequotas/old",
		"DELETE /api/v1/namespaces/old",
	}, f.writes)
	assert.Equal(t, []string{
		"ClusterRoleBinding old", "ClusterRole old", "ConfigMap shop/old", "ResourceQuota shop/old", "Namespace old",
	}, described(report.Removed))
	assert.Empty(t, report.Kept)
}

func TestDeployAppliesDefinitionsFirstAndWaitsForThem(t *testing.T) {
	f, cluster := newFake(t)
	const path = "/apis/apiextensions.k8s.io/v1/customresourcedefinitions/widgets.example.com"
	lookups := 0
	f.beforeRead = func(read string) {
		if read != "/apis/example.com/v1" {
			return
		}
		if lookups++; lookups == 3 {
			assert.Equal(t, []string{"PATCH " + path}, f.writes)
			f.kinds["example.com/v1"] = []metav1.APIResource{resourceOf("widgets", "Widget", true)}
		}
	}

	_, err := cluster.Deploy(t.Context(), manifestID, rendered(
		object(widgetGVK, "shop", "one"), object(namespaceGVK, "", "shop"), widgets(),
	))
	require.NoError(t, err)
	assert.Equal(t, []string{
		"PATCH " + path,
		"PATCH /api/v1/namespaces/shop",
		"PATCH /apis/example.com/v1/namespaces/shop/widgets/one",
	}, f.writes)

	// A definition takes the objects of its kind along, so it goes last.
	f.writes, f.beforeRead = nil, nil
	_, err = cluster.Deploy(t.Context(), manifestID, rendered())
	require.NoError(t, err)
	assert.Equal(t, []string{
		"DELETE /apis/example.com/v1/namespaces/shop/widgets/one",
		"DELETE /api/v1/namespaces/shop",
		"DELETE " + path,
	}, f.writes)
}

func TestDeployRemovesNothingAfterAFailure(t *testing.T) {
	for name, test := range map[string]struct {
		request string
		want    string
	}{
		"apply":                      {"PATCH /api/v1/namespaces/shop/configmaps/new", "apply ConfigMap shop/new"},
		"list":                       {"GET /apis/rbac.authorization.k8s.io/v1/clusterrolebindings", "list ClusterRoleBinding"},
		"look up of a kind":          {"GET /apis/example.com/v1", "look up Widget"},
		"look up of the other kinds": {"GET /apis/metrics.example.com/v1", "list the kinds of the cluster"},
		"look into a namespace":      {"GET /api/v1/namespaces/old/configmaps", "list ConfigMap"},
	} {
		t.Run(name, func(t *testing.T) {
			f, cluster := newFake(t)
			f.kinds["example.com/v1"] = []metav1.APIResource{resourceOf("widgets", "Widget", true)}
			f.kinds["metrics.example.com/v1"] = []metav1.APIResource{resourceOf("metrics", "Metric", true)}
			f.put(object(namespaceGVK, "", "old"), object(configMapGVK, "shop", "old"), object(bindingGVK, "", "old"))
			f.fail[test.request] = http.StatusServiceUnavailable

			report, err := cluster.Deploy(t.Context(), manifestID, rendered(
				object(configMapGVK, "shop", "new"), object(clusterRoleGVK, "", "new"),
			))
			assert.ErrorContains(t, err, test.want)
			assert.Empty(t, report)
			for _, write := range f.writes {
				assert.NotContains(t, write, "DELETE")
			}
			if name == "apply" {
				assert.Len(t, f.writes, 1, "the objects after the failed one are not applied")
			}
		})
	}
}

func TestDeployStopsAtAFailedRemoval(t *testing.T) {
	f, cluster := newFake(t)
	f.put(object(bindingGVK, "", "old"), object(clusterRoleGVK, "", "old"), object(configMapGVK, "shop", "old"))
	f.fail["DELETE /apis/rbac.authorization.k8s.io/v1/clusterroles/old"] = http.StatusForbidden

	report, err := cluster.Deploy(t.Context(), manifestID, rendered())
	assert.ErrorContains(t, err, "remove ClusterRole old")
	assert.Equal(t, []string{"ClusterRoleBinding old"}, described(report.Removed))
	assert.Contains(t, f.objects, "/api/v1/namespaces/shop/configmaps/old")
}

func TestDeployRemovesOnlyWhatTheManifestCreated(t *testing.T) {
	f, cluster := newFake(t)
	unlabelled := object(configMapGVK, "shop", "by-hand")
	unlabelled.SetLabels(nil)
	yes := true
	controlled := object(configMapGVK, "shop", "controlled")
	controlled.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "x", UID: "x", Controller: &yes}})
	f.put(
		unlabelled, controlled,
		ofManifest("01BX5ZZKBKACTAV9WEVGEMMVRZ", object(configMapGVK, "shop", "other")),
		object(configMapGVK, "shop", "kept"),
		// The same name in another namespace is another object.
		object(configMapGVK, "web", "kept"),
	)

	report, err := cluster.Deploy(t.Context(), manifestID, rendered(object(configMapGVK, "shop", "kept")))
	require.NoError(t, err)
	assert.Equal(t, []string{"ConfigMap web/kept"}, described(report.Removed))
	assert.Empty(t, report.Kept)
}

func TestDeployRemovesAnObjectOfTwoComponentsOnce(t *testing.T) {
	f, cluster := newFake(t)
	f.put(object(configMapGVK, "shop", "old"))

	report, err := cluster.Deploy(t.Context(), manifestID, append(rendered(), rendered()...))
	require.NoError(t, err)
	assert.Equal(t, []string{"ConfigMap shop/old"}, described(report.Removed))
}

// The same object is served in every version of its kind.
func TestDeployKeepsAnAppliedObjectListedInAnotherVersion(t *testing.T) {
	f, cluster := newFake(t)
	beta := clusterRoleGVK.GroupKind().WithVersion("v1beta1")
	f.kinds[beta.GroupVersion().String()] = []metav1.APIResource{resourceOf("clusterroles", "ClusterRole", false)}
	f.put(object(beta, "", "reader"))
	results := rendered(object(clusterRoleGVK, "", "reader"))
	results[0].Kinds = append(results[0].Kinds, beta)

	report, err := cluster.Deploy(t.Context(), manifestID, results)
	require.NoError(t, err)
	assert.Empty(t, report)
}

func TestDeployKeepsAProtectedObjectUntilAppliedWithoutProtection(t *testing.T) {
	f, cluster := newFake(t)
	deploy := func(objects ...kube.Object) Report {
		report, err := cluster.Deploy(t.Context(), manifestID, rendered(objects...))
		require.NoError(t, err)
		return report
	}
	const path = "/api/v1/namespaces/shop/configmaps/orders"

	deploy(protect(object(configMapGVK, "shop", "orders")))
	for range 2 {
		report := deploy()
		assert.Equal(t, map[string]string{"ConfigMap shop/orders": "ConfigMap shop/orders"}, reasons(report.Kept))
		assert.Empty(t, report.Removed)
		assert.Contains(t, f.objects, path)
	}

	assert.Empty(t, deploy(object(configMapGVK, "shop", "orders")))
	assert.Equal(t, []string{"ConfigMap shop/orders"}, described(deploy().Removed))
	assert.NotContains(t, f.objects, path)
}

// The protected object may be of another manifest, and of a kind that no
// component manages.
func TestDeployKeepsTheWholeNamespaceOfAProtectedObject(t *testing.T) {
	f, cluster := newFake(t)
	gadget := schema.GroupVersionKind{Group: "example.org", Version: "v1", Kind: "Gadget"}
	f.kinds["example.org/v1"] = []metav1.APIResource{resourceOf("gadgets", "Gadget", true)}
	role := object(clusterRoleGVK, "", "for-shop")
	role.SetLabels(map[string]string{kube.LabelManifest: manifestID, kube.LabelNamespace: "shop"})
	f.put(
		object(namespaceGVK, "", "shop"), object(quotaGVK, "shop", "limits"), role,
		protect(ofManifest("01BX5ZZKBKACTAV9WEVGEMMVRZ", object(gadget, "shop", "orders"))),
		object(namespaceGVK, "", "web"), object(quotaGVK, "web", "limits"),
	)

	report, err := cluster.Deploy(t.Context(), manifestID, rendered())
	require.NoError(t, err)
	assert.Equal(t, []string{"ResourceQuota web/limits", "Namespace web"}, described(report.Removed))
	assert.Equal(t, map[string]string{
		"Namespace shop":            "Gadget shop/orders",
		"ResourceQuota shop/limits": "Gadget shop/orders",
		"ClusterRole for-shop":      "Gadget shop/orders",
	}, reasons(report.Kept))
}

func TestDeployKeepsTheDefinitionOfAProtectedObject(t *testing.T) {
	f, cluster := newFake(t)
	f.kinds["example.com/v1"] = []metav1.APIResource{resourceOf("widgets", "Widget", true)}
	f.put(widgets(), protect(ofManifest("01BX5ZZKBKACTAV9WEVGEMMVRZ", object(widgetGVK, "shop", "one"))))

	report, err := cluster.Deploy(t.Context(), manifestID, rendered())
	require.NoError(t, err)
	assert.Empty(t, report.Removed)
	assert.Equal(t, map[string]string{"CustomResourceDefinition widgets.example.com": "Widget shop/one"}, reasons(report.Kept))
}

func TestDeployDoesNotRemoveAnObjectCreatedSinceTheList(t *testing.T) {
	f, cluster := newFake(t)
	f.put(object(configMapGVK, "shop", "old"))
	f.afterList = func(path string) {
		if path == "/api/v1/configmaps" {
			f.objects["/api/v1/namespaces/shop/configmaps/old"].SetUID("another")
		}
	}

	_, err := cluster.Deploy(t.Context(), manifestID, rendered())
	assert.ErrorContains(t, err, "remove ConfigMap shop/old")
	assert.Contains(t, f.objects, "/api/v1/namespaces/shop/configmaps/old")
}

// An apply to an object that is being deleted succeeds, and the object is gone a
// moment later.
func TestDeployFailsOnAnObjectBeingDeleted(t *testing.T) {
	f, cluster := newFake(t)
	now := metav1.Now()
	old := object(namespaceGVK, "", "old")
	old.SetDeletionTimestamp(&now)
	f.put(old)

	// One that the manifest no longer holds is left to finish.
	report, err := cluster.Deploy(t.Context(), manifestID, rendered())
	require.NoError(t, err)
	assert.Empty(t, report)
	assert.Empty(t, f.writes)

	f.onApply = func(_ string, o kube.Object) { o.SetDeletionTimestamp(&now) }
	_, err = cluster.Deploy(t.Context(), manifestID, rendered(object(namespaceGVK, "", "old")))
	assert.ErrorContains(t, err, "Namespace old: it is being deleted")
}

func TestDeployRefusesWhatItCouldNotRemoveLater(t *testing.T) {
	f, cluster := newFake(t)

	_, err := cluster.Deploy(t.Context(), manifestID, rendered(ofManifest("other", object(configMapGVK, "shop", "a"))))
	assert.ErrorContains(t, err, "ConfigMap shop/a does not carry the id of the manifest")

	results := rendered(object(configMapGVK, "shop", "a"))
	results[0].Kinds = nil
	_, err = cluster.Deploy(t.Context(), manifestID, results)
	assert.ErrorContains(t, err, "ConfigMap shop/a is of a kind that no component manages")
	assert.Empty(t, f.writes)
}

func TestGetOfAnUnknownKindIsNotFound(t *testing.T) {
	_, cluster := newFake(t)
	for _, kind := range []schema.GroupVersionKind{widgetGVK, configMapGVK} {
		_, err := cluster.Get(t.Context(), kind, "shop", "absent")
		assert.True(t, apierrors.IsNotFound(err), "%v", err)
	}
}

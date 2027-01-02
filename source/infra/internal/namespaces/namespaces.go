// Package namespaces renders the namespaces of a manifest.
package namespaces

import (
	"context"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/validate"
)

var (
	namespaceKind     = schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}
	resourceQuotaKind = schema.GroupVersionKind{Version: "v1", Kind: "ResourceQuota"}
	limitRangeKind    = schema.GroupVersionKind{Version: "v1", Kind: "LimitRange"}
	networkPolicyKind = schema.GroupVersionKind{Group: "networking.k8s.io", Version: "v1", Kind: "NetworkPolicy"}
	policyKind        = schema.GroupVersionKind{Group: "admissionregistration.k8s.io", Version: "v1", Kind: "ValidatingAdmissionPolicy"}
	bindingKind       = policyKind.GroupVersion().WithKind("ValidatingAdmissionPolicyBinding")

	nodeKind = schema.GroupVersionKind{Version: "v1", Kind: "Node"}
)

// podSecurityLabel makes the API server refuse a pod that does not meet the
// level it names.
const podSecurityLabel = "pod-security.kubernetes.io/enforce"

// Render is the component of the namespaces the cloud manifest creates: global,
// vpg-infra and each one it declares, with what limits it.
func Render(ctx context.Context, in kube.Input) (kube.Result, error) {
	result := kube.Result{Kinds: []schema.GroupVersionKind{
		namespaceKind, resourceQuotaKind, limitRangeKind, networkPolicyKind, policyKind, bindingKind,
	}}
	if !validate.IsCloud(in.Set) {
		return result, nil
	}
	nodes, err := nodeAddresses(ctx, in.Cluster)
	if err != nil {
		return kube.Result{}, err
	}

	global := object(namespaceKind, resource.GlobalNamespace, in.ManifestID)
	global.SetLabels(map[string]string{kube.LabelManifest: in.ManifestID, podSecurityLabel: "restricted"})
	result.Objects = append(result.Objects, global, object(namespaceKind, kube.Namespace, in.ManifestID))
	result.Objects = append(result.Objects, globalNetworkPolicies(in.Set.Namespaces, in.ManifestID)...)

	for _, n := range in.Set.Namespaces {
		// A valid cloud manifest holds one cluster, and Parse gives it a default limit.
		limit := in.Set.Clusters[0].DefaultRateLimit
		if n.MaxRateLimit != nil {
			limit = n.MaxRateLimit
		}
		result.Objects = append(result.Objects, declared(n, *limit, in.ManifestID)...)
		result.Objects = append(result.Objects, declaredNetworkPolicy(n, nodes, in.ManifestID))
	}
	result.Objects = append(result.Objects, priorityClassObjects(in.ManifestID)...)
	result.Objects = append(result.Objects, admissionObjects(in.Set.Clusters[0].BaseDomain, in.ManifestID)...)
	return result, nil
}

// object is an object of kind that the manifest manifestID creates.
func object(kind schema.GroupVersionKind, name, manifestID string) kube.Object {
	o := &unstructured.Unstructured{Object: map[string]any{}}
	o.SetGroupVersionKind(kind)
	o.SetName(name)
	o.SetLabels(map[string]string{kube.LabelManifest: manifestID})
	return o
}

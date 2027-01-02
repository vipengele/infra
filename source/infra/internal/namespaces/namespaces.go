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

var namespaceKind = schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}

// Render is the component of the namespaces global and vpg-infra, which the
// cloud manifest creates.
func Render(_ context.Context, in kube.Input) (kube.Result, error) {
	result := kube.Result{Kinds: []schema.GroupVersionKind{namespaceKind}}
	if !validate.IsCloud(in.Set) {
		return result, nil
	}
	for _, name := range []string{resource.GlobalNamespace, kube.Namespace} {
		o := &unstructured.Unstructured{}
		o.SetGroupVersionKind(namespaceKind)
		o.SetName(name)
		o.SetLabels(map[string]string{kube.LabelManifest: in.ManifestID})
		result.Objects = append(result.Objects, o)
	}
	return result, nil
}

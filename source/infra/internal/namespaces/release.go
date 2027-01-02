package namespaces

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"go.vipengele.org/infra/v6/internal/kube"
)

const releasePolicy = "vpg-infra-release-images"

// withoutImages is the Deployment before and after the request, each without the
// images of its containers and without the metadata the API server writes on
// every update. It names only what a release may change, so a field it does not
// name, in any version of the API, stays in and is compared.
//
// managedFields changes with every image, so a caller that rewrites it is not
// refused. It can make a later server-side apply keep a field the applied object
// has dropped.
//
// dyn lets the expression walk the fields of a typed object as a map.
const withoutImages = `[dyn(oldObject), dyn(object)].map(o, o.transformMap(k, v,
  k == 'metadata' ? v.transformMap(k, v, !(k in ['generation', 'managedFields', 'resourceVersion']), v) :
  k != 'spec' ? v :
  v.transformMap(k, v, k != 'template' ? v :
    v.transformMap(k, v, k != 'spec' ? v :
      v.transformMap(k, v, k != 'containers' ? v :
        v.map(c, c.transformMap(k, v, k != 'image', v)))))))`

// releaseObjects is the policy that lets a release caller, of any repository,
// change the images of a Deployment's containers and nothing else of it, and the
// binding that enforces it in every namespace. It gives no permission: RBAC
// decides which Deployments the caller reaches.
func releaseObjects(manifestID string) []kube.Object {
	policy := &unstructured.Unstructured{Object: map[string]any{
		"spec": map[string]any{
			"failurePolicy": "Fail",
			"matchConstraints": map[string]any{
				"resourceRules": []any{map[string]any{
					"apiGroups":   []any{"apps"},
					"apiVersions": []any{"*"},
					"operations":  []any{"*"},
					// A subresource writes the same Deployment: its scale, or the
					// annotations that come with its status.
					"resources": []any{"deployments", "deployments/*"},
				}},
			},
			"matchConditions": []any{map[string]any{
				"name":       "release-caller",
				"expression": "request.userInfo.groups.exists(g, g.startsWith('" + kube.ReleaseGroup("") + "'))",
			}},
			"variables": []any{map[string]any{"name": "withoutImages", "expression": withoutImages}},
			"validations": []any{map[string]any{
				"expression": "request.operation == 'UPDATE' && variables.withoutImages[0] == variables.withoutImages[1]",
				"message":    "a release may change the images of a Deployment's containers and nothing else",
			}},
		},
	}}
	policy.SetKind("ValidatingAdmissionPolicy")

	binding := &unstructured.Unstructured{Object: map[string]any{
		"spec": map[string]any{
			"policyName":        releasePolicy,
			"validationActions": []any{"Deny"},
		},
	}}
	binding.SetKind("ValidatingAdmissionPolicyBinding")

	objects := []kube.Object{policy, binding}
	for _, o := range objects {
		o.SetAPIVersion("admissionregistration.k8s.io/v1")
		o.SetName(releasePolicy)
		o.SetLabels(map[string]string{kube.LabelManifest: manifestID})
	}
	return objects
}

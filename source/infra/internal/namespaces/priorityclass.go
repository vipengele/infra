package namespaces

import "go.vipengele.org/infra/v6/internal/kube"

const (
	priorityClassPolicy  = "vpg-infra-no-priority-class"
	priorityClassRefusal = "a pod in this namespace may not name a priority class"
)

// priorityClassObjects is the policy that refuses a pod with a priority class in
// a declared namespace, and the binding that enforces it. Such a pod can evict
// the pods of other namespaces.
func priorityClassObjects(manifestID string) []kube.Object {
	policy := object(policyKind, priorityClassPolicy, manifestID)
	policy.Object["spec"] = map[string]any{
		"failurePolicy": "Fail",
		"matchConstraints": map[string]any{
			"namespaceSelector": map[string]any{"matchLabels": map[string]any{labelDeclared: "true"}},
			"resourceRules": []any{map[string]any{
				"apiGroups":   []any{""},
				"apiVersions": []any{"*"},
				"operations":  []any{"CREATE", "UPDATE"},
				"resources":   []any{"pods"},
			}},
		},
		"validations": []any{map[string]any{
			"expression": "!has(object.spec.priorityClassName) || object.spec.priorityClassName == ''",
			"message":    priorityClassRefusal,
		}},
	}

	binding := object(bindingKind, priorityClassPolicy, manifestID)
	binding.Object["spec"] = map[string]any{
		"policyName":        priorityClassPolicy,
		"validationActions": []any{"Deny"},
	}
	return []kube.Object{policy, binding}
}

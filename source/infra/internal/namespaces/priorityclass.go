package namespaces

import "go.vipengele.org/infra/v6/internal/kube"

const (
	priorityClassPolicy  = "vpg-infra-no-priority-class"
	priorityClassRefusal = "a pod in this namespace may not name a priority class"
)

// priorityClassObjects is the policy that refuses a pod with a priority class in
// a declared namespace, and the binding that enforces it. Such a pod can evict
// the pods of other namespaces. Controllers create pods for the namespace, so
// the policy checks every caller.
func priorityClassObjects(manifestID string) []kube.Object {
	return policy{
		name:  priorityClassPolicy,
		rules: []any{rule("", "pods")},
		checks: []check{{
			"!has(object.spec.priorityClassName) || object.spec.priorityClassName == ''",
			priorityClassRefusal,
		}},
	}.objects(manifestID)
}

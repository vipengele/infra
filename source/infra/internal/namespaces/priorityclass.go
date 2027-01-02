package namespaces

import "go.vipengele.org/infra/v6/internal/kube"

const (
	priorityClassPolicy  = "vpg-infra-no-priority-class"
	priorityClassRefusal = "a pod in this namespace may not name a priority class"
)

// priorityClassObjects is the policy that refuses a pod with a priority class in
// a declared namespace, and the binding that enforces it. Such a pod can evict
// the pods of other namespaces. Controllers create pods for the namespace, so
// the policy checks every caller. It checks only pod creation: the field cannot
// change on an existing pod, and refusing updates would keep a controller from
// removing a finalizer.
func priorityClassObjects(manifestID string) []kube.Object {
	pods := rule("", "pods")
	pods["operations"] = []any{"CREATE"}
	return policy{
		name:  priorityClassPolicy,
		rules: []any{pods},
		checks: []check{{
			"!has(object.spec.priorityClassName) || object.spec.priorityClassName == ''",
			priorityClassRefusal,
		}},
	}.objects(manifestID)
}

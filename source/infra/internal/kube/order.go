package kube

import (
	"cmp"
	"slices"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	admissionGroup = "admissionregistration.k8s.io"
	rbacGroup      = "rbac.authorization.k8s.io"
)

// applyRank orders kinds so that no object exists before what confines it, and
// no permission before what it gives access to. A kind that is not listed has
// rankOther.
var applyRank = map[schema.GroupKind]int{
	{Kind: "Namespace"}: 0,
	{Group: admissionGroup, Kind: "ValidatingAdmissionPolicy"}:        1,
	{Group: admissionGroup, Kind: "MutatingAdmissionPolicy"}:          1,
	{Group: admissionGroup, Kind: "ValidatingAdmissionPolicyBinding"}: 2,
	{Group: admissionGroup, Kind: "MutatingAdmissionPolicyBinding"}:   2,
	{Kind: "ResourceQuota"}:                             3,
	{Kind: "LimitRange"}:                                3,
	{Group: "networking.k8s.io", Kind: "NetworkPolicy"}: 3,
	{Group: rbacGroup, Kind: "Role"}:                    5,
	{Group: rbacGroup, Kind: "ClusterRole"}:             5,
	// The API server refuses a binding to a role that does not exist from a
	// caller that holds no `bind` on it.
	{Group: rbacGroup, Kind: "RoleBinding"}:        6,
	{Group: rbacGroup, Kind: "ClusterRoleBinding"}: 6,
}

const rankOther = 4

func rank(o Object) int {
	if r, ok := applyRank[o.GroupVersionKind().GroupKind()]; ok {
		return r
	}
	return rankOther
}

// SortForApply puts objects in the order to apply them. Objects of one rank keep
// their order.
func SortForApply(objects []Object) {
	slices.SortStableFunc(objects, func(a, b Object) int { return cmp.Compare(rank(a), rank(b)) })
}

// SortForRemoval puts objects in the order to remove them, the reverse of
// SortForApply.
func SortForRemoval(objects []Object) {
	SortForApply(objects)
	slices.Reverse(objects)
}

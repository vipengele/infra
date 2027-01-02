package kube

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func object(apiVersion, kind, name string) Object {
	o := &unstructured.Unstructured{}
	o.SetAPIVersion(apiVersion)
	o.SetKind(kind)
	o.SetName(name)
	return o
}

func names(objects []Object) []string {
	var out []string
	for _, o := range objects {
		out = append(out, o.GetName())
	}
	return out
}

func TestSort(t *testing.T) {
	const rbac, admission = "rbac.authorization.k8s.io/v1", "admissionregistration.k8s.io/v1"
	objects := []Object{
		object(rbac, "RoleBinding", "rolebinding"),
		object(rbac, "ClusterRoleBinding", "clusterrolebinding"),
		object(rbac, "Role", "role"),
		object(rbac, "ClusterRole", "clusterrole"),
		object("apps/v1", "Deployment", "deployment"),
		object("v1", "ConfigMap", "configmap"),
		// A kind of the same name in another group is not the listed one.
		object("example.com/v1", "Namespace", "custom"),
		object("networking.k8s.io/v1", "NetworkPolicy", "networkpolicy"),
		object("v1", "LimitRange", "limitrange"),
		object("v1", "ResourceQuota", "quota"),
		object(admission, "ValidatingAdmissionPolicyBinding", "policybinding"),
		object(admission, "ValidatingAdmissionPolicy", "policy"),
		object("v1", "Namespace", "namespace"),
	}
	want := []string{
		"namespace", "policy", "policybinding", "networkpolicy", "limitrange", "quota",
		"deployment", "configmap", "custom", "role", "clusterrole", "rolebinding", "clusterrolebinding",
	}

	SortForApply(objects)
	assert.Equal(t, want, names(objects))

	SortForRemoval(objects)
	assert.Equal(t, []string{
		"clusterrolebinding", "rolebinding", "clusterrole", "role", "custom", "configmap", "deployment",
		"quota", "limitrange", "networkpolicy", "policybinding", "policy", "namespace",
	}, names(objects))

	unsorted := []Object{object("apps/v1", "Deployment", "deployment"), object("v1", "Namespace", "namespace")}
	SortForRemoval(unsorted)
	assert.Equal(t, []string{"deployment", "namespace"}, names(unsorted))
}

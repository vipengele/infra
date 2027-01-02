package namespaces

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"go.vipengele.org/infra/v6/internal/kube"
)

// A policy that no binding names is never enforced.
func TestReleaseBindingNamesPolicy(t *testing.T) {
	objects := releaseObjects("01CLOUD")
	require.Len(t, objects, 2)
	assert.Equal(t, "ValidatingAdmissionPolicy", objects[0].GetKind())
	assert.Equal(t, "ValidatingAdmissionPolicyBinding", objects[1].GetKind())
	for _, o := range objects {
		assert.Equal(t, "admissionregistration.k8s.io/v1", o.GetAPIVersion())
		assert.Equal(t, map[string]string{kube.LabelManifest: "01CLOUD"}, o.GetLabels())
	}
	name, _, err := unstructured.NestedString(objects[1].Object, "spec", "policyName")
	require.NoError(t, err)
	assert.Equal(t, objects[0].GetName(), name)
}

//go:build k3s

// Package k3stest gives tests the throwaway cluster that cluster.sh installs.
// A test that uses it has the build tag k3s and is skipped when KubeconfigEnv
// is not set.
package k3stest

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// KubeconfigEnv names the environment variable that holds the path of the test
// cluster's kubeconfig.
const KubeconfigEnv = "VPG_INFRA_TEST_KUBECONFIG"

var namespaces = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}

// Config is the administrator's connection to the test cluster. It is the
// caller's own copy: set Impersonate on it to act as another user.
func Config(t testing.TB) *rest.Config {
	t.Helper()
	path := os.Getenv(KubeconfigEnv)
	if path == "" {
		t.Skip(KubeconfigEnv + " is not set")
	}
	config, err := clientcmd.BuildConfigFromFlags("", path)
	require.NoError(t, err)
	return config
}

// Client reads and writes the objects of the cluster config connects to.
func Client(t testing.TB, config *rest.Config) dynamic.Interface {
	t.Helper()
	client, err := dynamic.NewForConfig(config)
	require.NoError(t, err)
	return client
}

// Namespace creates a namespace of a new name, which is removed when the test
// ends, and returns the name.
func Namespace(t testing.TB, client dynamic.Interface, labels, annotations map[string]string) string {
	t.Helper()
	o := &unstructured.Unstructured{}
	o.SetAPIVersion("v1")
	o.SetKind("Namespace")
	o.SetGenerateName("k3stest-")
	o.SetLabels(labels)
	o.SetAnnotations(annotations)
	o, err := client.Resource(namespaces).Create(context.Background(), o, metav1.CreateOptions{})
	require.NoError(t, err)
	t.Cleanup(func() {
		// The test's context is canceled by the time cleanups run.
		require.NoError(t, client.Resource(namespaces).Delete(context.Background(), o.GetName(), metav1.DeleteOptions{}))
	})
	return o.GetName()
}

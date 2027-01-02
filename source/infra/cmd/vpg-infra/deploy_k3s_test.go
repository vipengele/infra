//go:build k3s

package main

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.vipengele.org/update"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/client-go/rest"

	"go.vipengele.org/infra/v6/internal/k3stest"
	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
	"go.vipengele.org/infra/v6/internal/secretstore"
)

type oneRelease string

func (r oneRelease) Latest(context.Context, update.Channel) (update.Release, error) {
	return update.Release{Tag: string(r)}, nil
}

func testConnection(t *testing.T) connectFunc {
	config := k3stest.Config(t)
	return func(context.Context, resource.Cluster) (*rest.Config, func(), error) { return config, func() {}, nil }
}

func TestK3sVaultKeySetStoresTheKey(t *testing.T) {
	connect := testConnection(t)
	name := "k3stest-" + rand.String(8)
	entry, _ := newCloud(t, map[string]string{"v-namespace.yaml": "kind: namespace\nname: " + name +
		"\nmanifest: 01BX5ZZKBKACTAV9WEVGEMMVS0\nrepository: example/shop\nmemory: 1Gi\ncpu: \"1\"\n"})
	client := k3stest.Client(t, k3stest.Config(t))
	namespaces := client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"})
	t.Cleanup(func() {
		require.NoError(t, namespaces.Delete(context.Background(), name, metav1.DeleteOptions{}))
	})

	// The namespace has no vault in the cloud manifest, so a key of no other vault
	// is taken, and a second one replaces the first.
	first, _, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	second, _, err := secretstore.GenerateIdentity()
	require.NoError(t, err)
	for _, key := range []string{first, second} {
		code, stdout, stderr := runConnected(t, connect, nil, key+"\n", "vault", "key", "set", name, "-f", entry)
		require.Zero(t, code, stderr)
		assert.NotContains(t, stdout+stderr, key)
	}

	secret, err := client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).
		Namespace(name).Get(t.Context(), kube.VaultKeyName, metav1.GetOptions{})
	require.NoError(t, err)
	data, _, err := unstructured.NestedString(secret.Object, "data", "key")
	require.NoError(t, err)
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte(second)), data)
	assert.NotContains(t, secret.GetLabels(), kube.LabelManifest)
	assert.Empty(t, secret.GetAnnotations())
}

func TestK3sDeploy(t *testing.T) {
	connect := testConnection(t)
	entry, identity := newCloud(t, nil)
	gitCommit(t, filepath.Dir(entry))
	client := k3stest.Client(t, k3stest.Config(t))
	definitions := client.Resource(schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"})
	deployCloud := func() (int, string, string) {
		return runConnected(t, connect, oneRelease("v7.1.0"), "", "deploy", "-f", entry)
	}

	// Stand-ins for the definitions of what the cluster needs and does not have.
	for _, d := range []struct{ group, kind, plural string }{
		{"cert-manager.io", "Certificate", "certificates"},
		{"trust.cert-manager.io", "Bundle", "bundles"},
		{"policy.linkerd.io", "Server", "servers"},
		{"traefik.io", "IngressRoute", "ingressroutes"},
	} {
		o := &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "apiextensions.k8s.io/v1",
			"kind":       "CustomResourceDefinition",
			"metadata":   map[string]any{"name": d.plural + "." + d.group},
			"spec": map[string]any{
				"group": d.group,
				"scope": "Namespaced",
				"names": map[string]any{"kind": d.kind, "plural": d.plural},
				"versions": []any{map[string]any{
					"name": "v1", "served": true, "storage": true,
					"schema": map[string]any{"openAPIV3Schema": map[string]any{"type": "object"}},
				}},
			},
		}}
		_, err := definitions.Create(t.Context(), o, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			continue
		}
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, definitions.Delete(context.Background(), o.GetName(), metav1.DeleteOptions{}))
		})
	}

	code, _, stderr := runConnected(t, connect, nil, identity, "vault", "key", "set", "global", "-f", entry)
	require.Zero(t, code, stderr)

	// A record of a newer commit or version, left by another run, would refuse.
	leases := client.Resource(schema.GroupVersionResource{Group: "coordination.k8s.io", Version: "v1", Resource: "leases"}).Namespace(kube.Namespace)
	t.Cleanup(func() {
		_ = leases.Delete(context.Background(), kube.VersionRecord("01ARZ3NDEKTSV4RRFFQ69G5FAV"), metav1.DeleteOptions{})
	})
	code, _, stderr = deployCloud()
	require.Zero(t, code, stderr)
	assert.Contains(t, stderr, "v7.1.0 is released")
	assert.Contains(t, stderr, "deployed")
}

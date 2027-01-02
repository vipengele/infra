package namespaces

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

// nodes is a cluster that holds nodes and nothing else.
type nodes []kube.Object

func (nodes) Get(context.Context, schema.GroupVersionKind, string, string) (kube.Object, error) {
	return nil, errors.New("not expected")
}

func (n nodes) List(_ context.Context, kind schema.GroupVersionKind, _ string, _ labels.Selector) ([]kube.Object, error) {
	if kind != nodeKind {
		return nil, errors.New("not expected")
	}
	return n, nil
}

// node has a host name and the internal addresses ips.
func node(ips ...string) kube.Object {
	addresses := []any{map[string]any{"type": "Hostname", "address": "node"}}
	for _, ip := range ips {
		addresses = append(addresses, map[string]any{"type": "InternalIP", "address": ip})
	}
	return &unstructured.Unstructured{Object: map[string]any{"status": map[string]any{"addresses": addresses}}}
}

// podNode is a node that has the pod ranges cidrs.
func podNode(ip string, cidrs ...any) kube.Object {
	o := node(ip)
	o.Object["spec"] = map[string]any{"podCIDRs": cidrs}
	return o
}

// assertSpec compares the whole spec, since a rule too many admits what it
// should not and every other rule still works.
func assertSpec(t *testing.T, want string, o kube.Object) {
	t.Helper()
	require.NotNil(t, o)
	spec, err := json.Marshal(o.Object["spec"])
	require.NoError(t, err)
	assert.JSONEq(t, want, string(spec))
}

func TestDeclaredNetworkPolicy(t *testing.T) {
	result, err := Render(t.Context(), kube.Input{
		Set:        cloud(resource.Namespace{Name: "shop", GlobalResources: []string{"global/postgres/main"}}),
		ManifestID: "01CLOUD",
		// The API server refuses fd00::1 as an exception from 2000::/3.
		Cluster: nodes{node("203.0.113.9", "2001:db8::9", "fd00::1"), node("203.0.113.7", "203.0.113.9"),
			podNode("203.0.113.7", "10.42.0.0/24", "2001:db8:42::/64", "fd42::/64")},
	})
	require.NoError(t, err)
	var shop kube.Object
	for _, o := range result.Objects {
		if o.GetKind() == "NetworkPolicy" && o.GetNamespace() == "shop" {
			require.Nil(t, shop, "policies add up, so a second one can only admit more")
			shop = o
		}
	}

	assertSpec(t, `{
	  "podSelector": {},
	  "policyTypes": ["Ingress", "Egress"],
	  "ingress": [{"from": [
	    {"podSelector": {}},
	    {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "traefik"}}},
	    {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "linkerd"}}}
	  ]}],
	  "egress": [
	    {
	      "to": [{
	        "namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "kube-system"}},
	        "podSelector": {"matchLabels": {"k8s-app": "kube-dns"}}
	      }],
	      "ports": [{"protocol": "UDP", "port": 53}, {"protocol": "TCP", "port": 53}]
	    },
	    {"to": [
	      {"podSelector": {}},
	      {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "linkerd"}}}
	    ]},
	    {"to": [
	      {"ipBlock": {"cidr": "0.0.0.0/0", "except": [
	        "0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	        "192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15", "224.0.0.0/4", "240.0.0.0/4",
	        "10.42.0.0/24", "203.0.113.7/32", "203.0.113.9/32"
	      ]}},
	      {"ipBlock": {"cidr": "2000::/3", "except": ["2001:db8::9/128", "2001:db8:42::/64"]}}
	    ]},
	    {
	      "to": [{
	        "namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "global"}},
	        "podSelector": {"matchLabels": {"cnpg.io/cluster": "main"}}
	      }],
	      "ports": [{"protocol": "TCP", "port": 5432}]
	    }
	  ]
	}`, shop)
}

func TestGlobalNetworkPolicies(t *testing.T) {
	objects := render(t, cloud(
		resource.Namespace{Name: "shop", GlobalResources: []string{"global/postgres/main", "global/postgres/other"}},
		resource.Namespace{Name: "web", GlobalResources: []string{"global/postgres/main"}},
		// A shared service of another kind opens no database server.
		resource.Namespace{Name: "blog", GlobalResources: []string{"global/vault/third"}},
	))
	var names []string
	for _, o := range objects {
		if o.GetKind() == "NetworkPolicy" && o.GetNamespace() == "global" {
			names = append(names, o.GetName())
		}
	}
	assert.ElementsMatch(t, []string{"vpg-infra", "vpg-infra-postgres-main", "vpg-infra-postgres-other"}, names)

	assertSpec(t, `{
	  "podSelector": {},
	  "policyTypes": ["Ingress"],
	  "ingress": [{"from": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "cnpg-system"}}}]}]
	}`, objects["NetworkPolicy/global/vpg-infra"])
	assertSpec(t, `{
	  "podSelector": {"matchLabels": {"cnpg.io/cluster": "main"}},
	  "policyTypes": ["Ingress"],
	  "ingress": [{
	    "from": [
	      {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "shop"}}},
	      {"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "web"}}}
	    ],
	    "ports": [{"protocol": "TCP", "port": 5432}]
	  }]
	}`, objects["NetworkPolicy/global/vpg-infra-postgres-main"])
	assertSpec(t, `{
	  "podSelector": {"matchLabels": {"cnpg.io/cluster": "other"}},
	  "policyTypes": ["Ingress"],
	  "ingress": [{
	    "from": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "shop"}}}],
	    "ports": [{"protocol": "TCP", "port": 5432}]
	  }]
	}`, objects["NetworkPolicy/global/vpg-infra-postgres-other"])
}

// The API server refuses 0.0.0.0/0 as an exception from itself.
func TestPublicAddressesLeavesOutWholeIPv4(t *testing.T) {
	assert.Equal(t, publicAddresses(nil), publicAddresses([]netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}))
}

// Without the address of a node, the rule for public addresses admits it.
func TestRenderNeedsNodeAddresses(t *testing.T) {
	for name, cluster := range map[string]nodes{
		"no node":              {},
		"node without address": {node("203.0.113.7"), node()},
		"unreadable address":   {node("203.0.113")},
		"unreadable pod range": {podNode("203.0.113.7", "10.42.0.0")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Render(t.Context(), kube.Input{Set: cloud(), ManifestID: "01CLOUD", Cluster: cluster})
			assert.Error(t, err)
		})
	}
}

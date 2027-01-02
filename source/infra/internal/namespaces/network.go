package namespaces

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

// networkPolicyName is the name of the NetworkPolicy that selects every pod of
// its namespace. Once a policy selects a pod, what no policy permits is refused.
const networkPolicyName = "vpg-infra"

// The namespaces of the parts that run beside k3s (ADR 0047).
const (
	traefikNamespace = "traefik"
	linkerdNamespace = "linkerd"
	cnpgNamespace    = "cnpg-system"
	dnsNamespace     = "kube-system"
)

// labelServer is the label CloudNativePG puts on each pod of a database server,
// with the server's name.
const labelServer = "cnpg.io/cluster"

const postgresPort = 5432

// The addresses a declared namespace reaches outside the cluster. All public
// IPv6 addresses are in publicIPv6, so it leaves out the private and link-local
// ones. IPv4 has no such range, so the others are taken out one by one.
const (
	allIPv4    = "0.0.0.0/0"
	publicIPv6 = "2000::/3"
)

// notPublicIPv4 is the IPv4 ranges that are not on the internet.
var notPublicIPv4 = []string{
	"0.0.0.0/8",      // this host
	"10.0.0.0/8",     // private
	"100.64.0.0/10",  // shared, behind a provider's NAT
	"127.0.0.0/8",    // loopback
	"169.254.0.0/16", // link-local, with the cloud's metadata service
	"172.16.0.0/12",  // private
	"192.0.0.0/24",   // protocol assignments
	"192.168.0.0/16", // private
	"198.18.0.0/15",  // benchmarks
	"224.0.0.0/4",    // multicast
	"240.0.0.0/4",    // reserved, and broadcast
}

// nodeAddresses is every IP address the nodes of the cluster report, each as a
// range of one, and the pod range of each node, sorted. An address of a node
// that its status does not hold is not among them.
func nodeAddresses(ctx context.Context, cluster kube.Reader) ([]netip.Prefix, error) {
	nodes, err := cluster.List(ctx, nodeKind, "", labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the nodes: %w", err)
	}
	if len(nodes) == 0 {
		return nil, errors.New("the cluster has no node, so its addresses cannot be closed to the namespaces")
	}
	var all []netip.Prefix
	for _, node := range nodes {
		addresses, _, err := unstructured.NestedSlice(node.Object, "status", "addresses")
		if err != nil {
			return nil, fmt.Errorf("read the addresses of node %s: %w", node.GetName(), err)
		}
		before := len(all)
		for _, address := range addresses {
			a, _ := address.(map[string]any)
			// The other types hold names.
			if a["type"] != "InternalIP" && a["type"] != "ExternalIP" {
				continue
			}
			text, _ := a["address"].(string)
			ip, err := netip.ParseAddr(text)
			if err != nil {
				return nil, fmt.Errorf("read the addresses of node %s: %w", node.GetName(), err)
			}
			all = append(all, netip.PrefixFrom(ip, ip.BitLen()))
		}
		if len(all) == before {
			return nil, fmt.Errorf("node %s reports no IP address, so it cannot be closed to the namespaces", node.GetName())
		}
		ranges, _, err := unstructured.NestedStringSlice(node.Object, "spec", "podCIDRs")
		if err != nil {
			return nil, fmt.Errorf("read the pod ranges of node %s: %w", node.GetName(), err)
		}
		for _, text := range ranges {
			prefix, err := netip.ParsePrefix(text)
			if err != nil {
				return nil, fmt.Errorf("read the pod ranges of node %s: %w", node.GetName(), err)
			}
			all = append(all, prefix.Masked())
		}
	}
	slices.SortFunc(all, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	return slices.Compact(all), nil
}

// declaredNetworkPolicy closes the declared namespace n: its pods are reached by
// each other, Traefik and Linkerd, and reach DNS, each other, Linkerd, the
// database servers n lists and public addresses outside the ranges of nodes.
//
// A pod in the mesh gets every meshed connection on the port of its Linkerd
// proxy, whatever port the caller names, so the rules for them name no port.
func declaredNetworkPolicy(n resource.Namespace, nodes []netip.Prefix, manifestID string) kube.Object {
	egress := []any{
		map[string]any{
			"to": []any{podsOf(dnsNamespace, map[string]any{"k8s-app": "kube-dns"})},
			"ports": []any{
				map[string]any{"protocol": "UDP", "port": int64(53)},
				map[string]any{"protocol": "TCP", "port": int64(53)},
			},
		},
		map[string]any{"to": []any{samePods(), allPodsOf(linkerdNamespace)}},
		map[string]any{"to": publicAddresses(nodes)},
	}
	for _, server := range servers(n) {
		egress = append(egress, map[string]any{
			"to":    []any{podsOf(resource.GlobalNamespace, map[string]any{labelServer: server})},
			"ports": postgresPorts(),
		})
	}
	return networkPolicy(n.Name, networkPolicyName, manifestID, map[string]any{
		"podSelector": map[string]any{},
		"policyTypes": []any{"Ingress", "Egress"},
		"ingress": []any{map[string]any{
			"from": []any{samePods(), allPodsOf(traefikNamespace), allPodsOf(linkerdNamespace)},
		}},
		"egress": egress,
	})
}

// globalNetworkPolicies closes the global namespace: its pods are reached by
// CloudNativePG, and each database server by the namespaces that list it. What
// its pods reach is not limited.
//
// The pods of global are not in the mesh. A meshed one would get connections on
// the port of its Linkerd proxy, which these rules refuse.
func globalNetworkPolicies(namespaces []resource.Namespace, manifestID string) []kube.Object {
	policies := []kube.Object{networkPolicy(resource.GlobalNamespace, networkPolicyName, manifestID, map[string]any{
		"podSelector": map[string]any{},
		"policyTypes": []any{"Ingress"},
		"ingress":     []any{map[string]any{"from": []any{allPodsOf(cnpgNamespace)}}},
	})}

	callers := map[string][]any{}
	for _, n := range namespaces {
		for _, server := range servers(n) {
			callers[server] = append(callers[server], allPodsOf(n.Name))
		}
	}
	for _, server := range slices.Sorted(maps.Keys(callers)) {
		policies = append(policies, networkPolicy(resource.GlobalNamespace, networkPolicyName+"-postgres-"+server, manifestID, map[string]any{
			"podSelector": map[string]any{"matchLabels": map[string]any{labelServer: server}},
			"policyTypes": []any{"Ingress"},
			"ingress":     []any{map[string]any{"from": callers[server], "ports": postgresPorts()}},
		}))
	}
	return policies
}

func networkPolicy(namespace, name, manifestID string, spec map[string]any) kube.Object {
	o := object(networkPolicyKind, name, manifestID)
	o.SetNamespace(namespace)
	o.Object["spec"] = spec
	return o
}

// servers is the names of the database servers n lists.
func servers(n resource.Namespace) []string {
	var names []string
	for _, ref := range n.GlobalResources {
		if name, ok := strings.CutPrefix(ref, resource.GlobalNamespace+"/"+resource.KindPostgres+"/"); ok {
			names = append(names, name)
		}
	}
	return names
}

// samePods is every pod of the policy's own namespace.
func samePods() map[string]any {
	return map[string]any{"podSelector": map[string]any{}}
}

// allPodsOf is every pod of namespace. The API server sets the label on each
// namespace and lets nobody change it.
func allPodsOf(namespace string) map[string]any {
	return map[string]any{"namespaceSelector": map[string]any{
		"matchLabels": map[string]any{"kubernetes.io/metadata.name": namespace},
	}}
}

// podsOf is the pods of namespace that have labels. Both selectors are in one
// peer, which a pod must meet in full. As two peers they would admit every pod
// of namespace, and every pod with labels in the policy's own.
func podsOf(namespace string, labels map[string]any) map[string]any {
	peer := allPodsOf(namespace)
	peer["podSelector"] = map[string]any{"matchLabels": labels}
	return peer
}

func postgresPorts() []any {
	return []any{map[string]any{"protocol": "TCP", "port": int64(postgresPort)}}
}

// publicAddresses is the public addresses of both families without nodes.
func publicAddresses(nodes []netip.Prefix) []any {
	var except4, except6 []any
	for _, block := range notPublicIPv4 {
		except4 = append(except4, block)
	}
	public6 := netip.MustParsePrefix(publicIPv6)
	// The API server refuses an exception that is not a smaller range inside the
	// block it is from.
	for _, prefix := range nodes {
		block := prefix.String()
		switch {
		case prefix.Addr().Is4():
			if prefix.Bits() > 0 && !slices.Contains(except4, any(block)) {
				except4 = append(except4, block)
			}
		case public6.Contains(prefix.Addr()) && prefix.Bits() > public6.Bits():
			except6 = append(except6, block)
		}
	}
	block6 := map[string]any{"cidr": publicIPv6}
	if except6 != nil {
		block6["except"] = except6
	}
	return []any{
		map[string]any{"ipBlock": map[string]any{"cidr": allIPv4, "except": except4}},
		map[string]any{"ipBlock": block6},
	}
}

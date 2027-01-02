//go:build k3s

package namespaces

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	"go.vipengele.org/infra/v6/internal/k3stest"
)

// shellImage is an image cluster.sh pins that has a shell, nc and nslookup.
const shellImage = "docker.io/library/traefik:v3.8.3"

// startPod runs script in namespace until the test ends. Each change adjusts the
// pod before it is created.
func startPod(t *testing.T, client dynamic.Interface, namespace, name, script string, changes ...func(*unstructured.Unstructured)) {
	t.Helper()
	o := decode(t, `{
	  "apiVersion": "v1", "kind": "Pod",
	  "spec": {
	    "restartPolicy": "Never",
	    "terminationGracePeriodSeconds": 0,
	    "securityContext": {"runAsNonRoot": true, "runAsUser": 65534, "seccompProfile": {"type": "RuntimeDefault"}},
	    "containers": [{
	      "name": "shell",
	      "securityContext": {"allowPrivilegeEscalation": false, "capabilities": {"drop": ["ALL"]}}
	    }]
	  }
	}`)
	o.SetName(name)
	containers, _, err := unstructured.NestedSlice(o.Object, "spec", "containers")
	require.NoError(t, err)
	container := containers[0].(map[string]any)
	container["image"] = shellImage
	container["command"] = []any{"sh", "-c", script}
	require.NoError(t, unstructured.SetNestedSlice(o.Object, containers, "spec", "containers"))
	for _, change := range changes {
		change(o)
	}

	// A new namespace takes a moment to get its service account.
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		_, err := client.Resource(pods).Namespace(namespace).Create(t.Context(), o, metav1.CreateOptions{})
		assert.NoError(c, err)
	}, time.Minute, 200*time.Millisecond)
	t.Cleanup(func() {
		require.NoError(t, client.Resource(pods).Namespace(namespace).Delete(context.Background(), name, metav1.DeleteOptions{}))
	})
}

// startServer runs a pod that sends back what it gets on each of ports, and
// returns its address once it is ready.
func startServer(t *testing.T, client dynamic.Interface, namespace, name string, ports []int, changes ...func(*unstructured.Unstructured)) string {
	t.Helper()
	var script strings.Builder
	for _, port := range ports {
		fmt.Fprintf(&script, "nc -lk -p %d -e cat &\n", port)
	}
	script.WriteString("wait\n")
	startPod(t, client, namespace, name, script.String(), changes...)

	var address string
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		got, err := client.Resource(pods).Namespace(namespace).Get(t.Context(), name, metav1.GetOptions{})
		require.NoError(c, err)
		conditions, _, err := unstructured.NestedSlice(got.Object, "status", "conditions")
		require.NoError(c, err)
		require.True(c, ready(conditions), "the pod is not ready: %v", got.Object["status"])
		address, _, err = unstructured.NestedString(got.Object, "status", "podIP")
		require.NoError(c, err)
		assert.NotEmpty(c, address)
	}, 3*time.Minute, time.Second)
	return address
}

// probeScript tries every target until all outcomes are the wanted ones, or for
// two minutes, and leaves the last outcomes as the container's message. A new
// pod's rules take a moment to apply.
//
// A target is reached when it sends back what it got: in the mesh, the local
// proxy accepts a connection before it knows whether the target does. What is
// sent is a whole line, since the proxy waits for one to tell the protocol.
const probeScript = `
end=$(($(date +%%s) + 120))
while :; do
  got=
  for target in %s; do
    name=${target%%%%=*} address=${target#*=} outcome=refused
    if [ "$name" = dns ]; then
      timeout 5 nslookup -type=a "$address" >/dev/null 2>&1 && outcome=reached
    elif [ "$(printf 'hello\r\n' | timeout 5 nc -w 3 "${address%%:*}" "${address##*:}" 2>/dev/null | tr -d '\r')" = hello ]; then
      outcome=reached
    fi
    got="$got$name=$outcome "
  done
  [ "$got" = "%s" ] && break
  [ "$(date +%%s)" -ge "$end" ] && break
  sleep 1
done
printf %%s "$got" >/dev/termination-log
`

// outcomes is what probeScript leaves when it reaches exactly those of targets
// that are in reached.
func outcomes(targets map[string]string, reached []string) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(targets)) {
		outcome := "refused"
		if slices.Contains(reached, name) {
			outcome = "reached"
		}
		b.WriteString(name + "=" + outcome + " ")
	}
	return b.String()
}

func TestNamespacesAreIsolated(t *testing.T) {
	client := k3stest.Client(t, k3stest.Config(t))
	applyExample(t, client)
	// No policy selects a pod of open, so a refused connection to or from it shows
	// the rules of the other side alone.
	open := k3stest.Namespace(t, client, nil, nil)

	cnpg := decode(t, `{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "cnpg-system"}}`)
	_, err := client.Resource(resources[namespaceKind]).Create(t.Context(), cnpg, metav1.CreateOptions{})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, client.Resource(resources[namespaceKind]).Delete(context.Background(), cnpgNamespace, metav1.DeleteOptions{}))
	})

	labelled := func(labels map[string]string) func(*unstructured.Unstructured) {
		return func(o *unstructured.Unstructured) { o.SetLabels(labels) }
	}
	hostNetwork := func(o *unstructured.Unstructured) {
		require.NoError(t, unstructured.SetNestedField(o.Object, true, "spec", "hostNetwork"))
	}
	shop := startServer(t, client, "shop", "server", []int{8080})
	listed := startServer(t, client, "global", "main", []int{5432, 8000}, labelled(map[string]string{labelServer: "main"}))
	unlisted := startServer(t, client, "global", "other", []int{5432}, labelled(map[string]string{labelServer: "other"}))
	// The labels of the pods that shop reaches in other namespaces open nothing here.
	impostor := startServer(t, client, open, "impostor", []int{5432, 53},
		labelled(map[string]string{labelServer: "main", "k8s-app": "kube-dns"}))
	// k3s admits every connection to a port of the node from 30000 to 32767.
	nodeAddress := startServer(t, client, open, "node", []int{18080}, hostNetwork)

	targets := map[string]string{
		"dns":               "kubernetes.default.svc.cluster.local.",
		"shop":              shop + ":8080",
		"listed":            listed + ":5432",
		"listed-other-port": listed + ":8000",
		"unlisted":          unlisted + ":5432",
		"open":              impostor + ":5432",
		"open-dns-port":     impostor + ":53",
		"node":              nodeAddress + ":18080",
	}
	var list []string
	for _, name := range slices.Sorted(maps.Keys(targets)) {
		list = append(list, name+"="+targets[name])
	}

	// Every target is reached from somewhere, so a refusal is not a server that
	// does not run.
	for namespace, reached := range map[string][]string{
		"shop":           {"dns", "shop", "listed"},
		open:             {"dns", "open", "open-dns-port", "node"},
		traefikNamespace: {"dns", "shop", "open", "open-dns-port", "node"},
		cnpgNamespace:    {"dns", "listed", "listed-other-port", "unlisted", "open", "open-dns-port", "node"},
	} {
		name := namespace
		if namespace == open {
			name = "open"
		}
		t.Run("from "+name, func(t *testing.T) {
			t.Parallel()
			want := outcomes(targets, reached)
			startPod(t, client, namespace, "probe", fmt.Sprintf(probeScript, strings.Join(list, " "), want))

			var got string
			require.EventuallyWithT(t, func(c *assert.CollectT) {
				o, err := client.Resource(pods).Namespace(namespace).Get(t.Context(), "probe", metav1.GetOptions{})
				require.NoError(c, err)
				got = message(o)
				assert.NotEmpty(c, got, "the probe has not ended: %v", o.Object["status"])
			}, 5*time.Minute, time.Second)
			assert.Equal(t, want, got)
		})
	}
}

// message is what the ended container of a pod of startPod left.
func message(pod *unstructured.Unstructured) string {
	statuses, _, _ := unstructured.NestedSlice(pod.Object, "status", "containerStatuses")
	for _, status := range statuses {
		s, _ := status.(map[string]any)
		if s["name"] == "shell" {
			text, _, _ := unstructured.NestedString(s, "state", "terminated", "message")
			return text
		}
	}
	return ""
}

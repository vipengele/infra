package namespaces

import (
	"strconv"
	"strings"

	"go.vipengele.org/infra/v6/internal/kube"
	"go.vipengele.org/infra/v6/internal/resource"
)

// labelDeclared is on each namespace the cloud manifest declares, and is what
// the admission policies select by.
const labelDeclared = "vpg-infra.vipengele.org/declared"

// The annotations of a declared namespace, which admission policies read through
// namespaceObject. Each is always present, and a list is comma-separated.
const (
	// annotationDeployManifest is the id of the manifest that may deploy into the
	// namespace, not of the one that created it, which is kube.LabelManifest.
	annotationDeployManifest  = "vpg-infra.vipengele.org/deploy-manifest"
	annotationRepository      = "vpg-infra.vipengele.org/repository"
	annotationDomains         = "vpg-infra.vipengele.org/domains"
	annotationGlobalResources = "vpg-infra.vipengele.org/global-resources"
	annotationMaxRequests     = "vpg-infra.vipengele.org/max-requests-per-second"
	annotationMaxBurst        = "vpg-infra.vipengele.org/max-burst"
)

// limitsName is the name of the ResourceQuota and of the LimitRange of a
// declared namespace.
const limitsName = "vpg-infra"

// The least a container asks for and is limited to. A limit of zero counts as
// nothing against the quota, and the kubelet puts no cap on the container.
const (
	minMemory           = "1Mi"
	minCPU              = "1m"
	minEphemeralStorage = "1Mi"
)

// affinityQuotaName is the name of the ResourceQuota that admits no pod whose
// affinity or anti-affinity names namespaces. The scheduler holds a required
// anti-affinity term against the pods it selects, so a term that selects another
// namespace's pods keeps them Pending.
const affinityQuotaName = "vpg-infra-cross-namespace-affinity"

// The limits of a declared namespace that no manifest sets, and those of a
// container that declares none. The CPU limit of such a container is
// kube.DefaultServiceCPU.
const (
	namespaceEphemeralStorage = "20Gi"
	defaultMemory             = "128Mi"
	defaultEphemeralStorage   = "256Mi"
)

// objectCounts is the most objects of each kind a declared namespace holds. It
// holds no volume claim, since a claim's data is on one node and in no backup.
// The Job count includes the finished Jobs a CronJob keeps. Every object is kept
// in the datastore that the namespaces share.
var objectCounts = map[string]string{
	"persistentvolumeclaims": "0",
	"pods":                   "50",
	// "pods" leaves out the finished ones, which count/pods holds: 50 running,
	// and 60 Jobs of up to 7 pods each.
	"count/pods":             "500",
	"services":               "30",
	"configmaps":             "50",
	"secrets":                "50",
	"count/deployments.apps": "20",
	// 20 Deployments keeping 10 old ReplicaSets each, plus rollouts.
	"count/replicasets.apps":             "250",
	"count/statefulsets.apps":            "20",
	"count/daemonsets.apps":              "20",
	"count/serviceaccounts":              "50",
	"count/jobs.batch":                   "60",
	"count/cronjobs.batch":               "10",
	"count/ingressroutes.traefik.io":     "50",
	"count/middlewares.traefik.io":       "50",
	"count/certificates.cert-manager.io": "20",

	"count/httproutes.gateway.networking.k8s.io":     "100",
	"count/httproutes.policy.linkerd.io":             "100",
	"count/servers.policy.linkerd.io":                "100",
	"count/authorizationpolicies.policy.linkerd.io":  "100",
	"count/meshtlsauthentications.policy.linkerd.io": "100",
	"count/networkauthentications.policy.linkerd.io": "100",
}

// declared is the namespace n, whose callers may ask for at most limit, with its
// quotas and the defaults of its containers.
func declared(n resource.Namespace, limit resource.RateLimit, manifestID string) []kube.Object {
	namespace := object(namespaceKind, n.Name, manifestID)
	namespace.SetLabels(map[string]string{
		kube.LabelManifest: manifestID,
		labelDeclared:      "true",
		podSecurityLabel:   "restricted",
	})
	namespace.SetAnnotations(map[string]string{
		annotationDeployManifest:  n.Manifest,
		annotationRepository:      n.Repository,
		annotationDomains:         strings.Join(n.Domains, ","),
		annotationGlobalResources: strings.Join(n.GlobalResources, ","),
		annotationMaxRequests:     strconv.Itoa(limit.RequestsPerSecond),
		annotationMaxBurst:        strconv.Itoa(limit.Burst),
		// Linkerd gives these to every pod of the namespace.
		"linkerd.io/inject":                    "enabled",
		"config.linkerd.io/proxy-memory-limit": kube.SidecarMemory,
		"config.linkerd.io/proxy-cpu-limit":    kube.SidecarCPU,
	})

	hard := map[string]any{
		"limits.memory":            n.Memory,
		"limits.cpu":               n.CPU,
		"limits.ephemeral-storage": namespaceEphemeralStorage,
	}
	for name, count := range objectCounts {
		hard[name] = count
	}
	quota := object(resourceQuotaKind, limitsName, manifestID)
	quota.SetNamespace(n.Name)
	quota.Object["spec"] = map[string]any{"hard": hard}

	// A term with namespaces or namespaceSelector puts a pod in this scope, even
	// one that selects only the pod's own namespace.
	affinity := object(resourceQuotaKind, affinityQuotaName, manifestID)
	affinity.SetNamespace(n.Name)
	affinity.Object["spec"] = map[string]any{
		"hard": map[string]any{"pods": "0"},
		"scopeSelector": map[string]any{"matchExpressions": []any{map[string]any{
			"scopeName": "CrossNamespacePodAffinity",
			"operator":  "Exists",
		}}},
	}

	// A quota on a limit refuses a container that does not set it.
	defaults := object(limitRangeKind, limitsName, manifestID)
	defaults.SetNamespace(n.Name)
	defaults.Object["spec"] = map[string]any{"limits": []any{map[string]any{
		"type": "Container",
		"default": map[string]any{
			"memory":            defaultMemory,
			"cpu":               kube.DefaultServiceCPU,
			"ephemeral-storage": defaultEphemeralStorage,
		},
		"min": map[string]any{
			"memory":            minMemory,
			"cpu":               minCPU,
			"ephemeral-storage": minEphemeralStorage,
		},
	}}}

	return []kube.Object{namespace, quota, affinity, defaults}
}

---
sidebar_position: 3
---

# Namespace

A closed place on the cluster with its own limits. The cloud manifest declares it and names the one
manifest that may deploy into it. One manifest may own several namespaces.

```yaml
kind: namespace
name: shop
manifest: 01BX5ZZKBKACTAV9WEVGEMMVRZ
repository: example/shop
release_repositories:
  - example/shop-web
memory: 2Gi
cpu: 2
global_resources:
  - global/postgres/main
domains:
  - shop.example.com
max_rate_limit:
  requests_per_second: 100
  burst: 200
```

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | The namespace's name |
| `manifest` | yes | The `id` of the infra manifest that owns the namespace. It is not the cloud manifest's own id |
| `repository` | yes | The GitHub repository of that manifest, as `owner/name` |
| `release_repositories` | no | Other repositories that release into the namespace, each as `owner/name`, none listed twice |
| `memory` | yes | The memory limit of the namespace |
| `cpu` | yes | The CPU limit of the namespace |
| `global_resources` | no | The shared services the namespace may use, as `global/<kind>/<name>`. Each is declared in the cloud manifest |
| `domains` | no | The domain names of the namespace |
| `max_rate_limit` | no | The highest rate limit of the namespace: `requests_per_second` and `burst`. Default: the cluster's `default_rate_limit`. When the key is present, the block needs both fields |

## Repositories

Namespaces with the same `manifest` name the same `repository`, and a `repository` serves one
`manifest`. GitHub repository names ignore case, so `Example/Shop` and `example/shop` are one
repository. These two rules do not cover `release_repositories`.

## Reserved names

No namespace is called `global`, `mgmt`, `default`, `traefik`, `cert-manager`, `linkerd`,
`cnpg-system` or `vpg-infra`, starts with `kube-`, or has the cluster's name. `global` is built in: it belongs to the
cloud manifest and holds the shared services. `vpg-infra` holds the tool's own objects. No infra
manifest puts a resource in a reserved namespace.

## What is not compared

`validate` reads one manifest at a time, so it does not check an infra manifest against the namespace
that names it: not its id, its memory or CPU, its domains, its shared services or its rate limits. It
does not compare any rate limit with `max_rate_limit`.

Two namespaces may list the same domain. `validate` does not compare the public paths of services in
different manifests, so their owners keep them apart.

## On the cluster

This is what a declared namespace is held to on the cluster. No command deploys a manifest.

### Limits

| Limit | Value |
|-------|-------|
| Memory and CPU, as the sum of the containers' limits | `memory` and `cpu` |
| Ephemeral storage, as the sum of the containers' limits | 20Gi |
| Volume claims | 0 |
| Pods that have not finished | 50 |
| Pods, counting finished ones | 500 |
| Services | 30 |
| ConfigMaps, Secrets | 50 each |
| Deployments | 20 |
| ReplicaSets, counting the old ones a Deployment keeps | 250 |
| StatefulSets, DaemonSets | 20 each |
| ServiceAccounts | 50 |
| Jobs, counting finished ones, such as those a CronJob keeps | 60 |
| CronJobs | 10 |
| IngressRoutes, Middlewares | 50 each |
| Certificates | 20 |
| Gateway API `HTTPRoute` | 100 |
| Linkerd `HTTPRoute`, `Server`, `AuthorizationPolicy`, `MeshTLSAuthentication`, `NetworkAuthentication` | 100 each |

A container that sets no limit gets 128Mi of memory, 500m of CPU and 256Mi of ephemeral storage. Each pod is
in the Linkerd mesh, and its proxy's 64Mi and 100m count against `memory` and `cpu`.

A container's limits cannot be zero: its requests and limits are at least 1Mi of memory, 1m of CPU and 1Mi of
ephemeral storage.

### What is refused

- A pod that does not meet the Pod Security
  [`restricted`](https://kubernetes.io/docs/concepts/security/pod-security-standards/#restricted) level, or
  names a priority class.
- A pod with a pod affinity or anti-affinity term that sets `namespaces` or `namespaceSelector`, even one that
  selects only its own namespace. A term without either applies to the namespace's own pods and is allowed.
- A Service of a type other than `ClusterIP`, or with `externalIPs` or `externalName`.
- An `IngressRoute`, unless all of this holds:
  - Its only entry point is `websecure`, and `tls` sets `secretName` only.
  - A route sets only `match`, `kind`, `services` and `middlewares`.
  - `match` is ``Host(`<host>`)``, optionally followed by ``&& PathRegexp(`<regexp>`)`` and then
    ``&& Method(`<METHOD>`)``.
  - The host is one of `domains`, or one label under `<name>.<base_domain>`.
  - It sends to Services of the namespace, and names at least one `ratelimit-*` Middleware of the namespace.
- A `Middleware` that is not called `ratelimit-*`, or sets anything but `rateLimit.average` and
  `rateLimit.burst`, within `max_rate_limit`.
- A `Certificate` for a host of another namespace, from an issuer other than the ClusterIssuer `letsencrypt`,
  or that sets more than `secretName`, `dnsNames`, `issuerRef` and `privateKey`.
- A certificate (`tls.crt`) written into a Secret by anyone but cert-manager.
- `Endpoints` and `EndpointSlices` that Kubernetes does not write.
- Other Traefik, Ingress, Gateway API and cert-manager kinds. An `HTTPRoute` of a Linkerd `Server` of the
  namespace is allowed, and sets only `parentRefs` and `rules`.
- A Linkerd `ServiceProfile`, and a `policy.linkerd.io` `HTTPRoute` unless every parent is a `Server` of the
  namespace. Either could send a Service's traffic to a Service of another namespace.

These checks apply when an object is written. One that is already there stays when you remove a domain or
lower `max_rate_limit`.

### Network

A pod is reached by the pods of its namespace, by Traefik and by Linkerd. It reaches DNS, the pods of its
namespace, Linkerd, the PostgreSQL servers in `global_resources` on port 5432, and public addresses. It does
not reach other namespaces, private addresses, the cloud's metadata service or the addresses and pod ranges of the nodes,
so a domain that points at a node is not reachable from a pod. These refusals start once k3s has applied the
pod's network rules, which is shortly after the pod starts.

Three gaps remain. Until its rules apply, a new pod's traffic is unrestricted, and a connection it opens then
stays open. The [node firewall rule](#what-the-cluster-needs) keeps it from the cloud's metadata service, the
processes of the nodes and private addresses outside the cluster's own pod and service ranges, but not from the
addresses the rule excepts for system pods, or from pods that have no ingress policy of their own, such as
system services like Traefik, cert-manager, CloudNativePG and those in `kube-system`. k3s always
lets pods reach the processes of a node on ports 30000 to 32767. A node added to the cluster is reachable from
the pods until the cloud manifest is deployed with it.

### What the cluster needs

- Traefik in the namespace `traefik`, with `providers.kubernetesCRD.safeNaming: true`. Without it, the
  `<namespace>-<name>` names of two namespaces can collide.
- Linkerd, with its CNI plugin, in `linkerd`; CloudNativePG in `cnpg-system`; cert-manager in `cert-manager`, running as the service account `cert-manager`.
- A ClusterIssuer named `letsencrypt`. An HTTP-01 solver needs `serviceType: ClusterIP`, since a `NodePort`
  Service is refused; a DNS-01 solver needs no Service.
- PostgreSQL pods in `global` outside the mesh.
- Each node reporting its public IP address.
- On each node, an always-on firewall rule that stops pods reaching the cloud's metadata service
  (169.254.0.0/16), the processes of the nodes that pods have no reason to call, and private addresses outside
  the cluster's own pod and service ranges, except those a system pod needs, such as the DNS resolver that
  cluster DNS forwards to. The rule cannot tell pods apart, so each exception applies to every pod. Server setup
  adds it; this tool does not. Without it, a new pod reaches them before its network rules apply.
- Permission to list nodes for whoever deploys the cloud manifest.
- No PriorityClass with `globalDefault: true`. With one, the API server gives every pod that class, and the
  priority-class policy refuses every pod of the declared namespaces.
- A deploy role that cannot write NetworkPolicies, ResourceQuotas, LimitRanges, the Namespace object,
  `*/status` or k3s `HelmChart` objects, and cannot create a kind that the [limits](#limits) do not count.

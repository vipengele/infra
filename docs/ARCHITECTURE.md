# Architecture

Read this before moving a module boundary, adding a dependency between modules or adding a component.
Terms in bold are defined in [CONTEXT.md](../CONTEXT.md) and in the fuller
[glossary](../source/infra/internal/CONTEXT.md). The reasons are in [adr/](adr/), and the rules named
here are in `.agentic-toolkit/definitions/rules/`.

## Overview

`vpg-infra` is a command-line tool built from one Go module. Its commands create a manifest, check it and
manage its vaults (ADR 0048), report the version, update the binary from this repository's releases and
print shell completion. No command connects to a cluster.

## Code map

The Go module is `source/infra/`, and the paths below are inside it.

```mermaid
flowchart LR
  cmd[cmd/vpg-infra] --> selfupdate[internal/selfupdate]
  selfupdate --> releases[GitHub releases]
  cmd --> validate[internal/validate]
  cmd --> manifest[internal/manifest]
  cmd --> resource[internal/resource]
  cmd --> secretstore[internal/secretstore]
  cmd --> yamldoc[internal/yamldoc]
  validate --> manifest
  validate --> resource
  validate --> yamldoc
  validate --> pathglob[internal/pathglob]
  validate --> granttemplate[internal/granttemplate]
  resource --> manifest
  resource --> yamldoc
  resource --> pathglob
  resource --> secretstore
  manifest --> yamldoc
  secretstore --> yamldoc
  examples --> validate
  validate --> kube[internal/kube]
  namespaces[internal/namespaces] --> validate
  namespaces --> kube
  namespaces --> resource
  postgresql[internal/postgresql] --> kube
  kube --> resource
  kube --> apimachinery[k8s.io/apimachinery]
```

| Where | Purpose | Depends on |
|---|---|---|
| `cmd/vpg-infra` | the entry point and its commands | `selfupdate`, `manifest`, `resource`, `validate`, `secretstore`, `yamldoc`, the `go.vipengele.org` CLI and update libraries |
| `internal/manifest` | load the entry file and the files it includes, from inside its folder only | `yamldoc` |
| `internal/resource` | one type per kind of resource, and the checks of each on its own | `manifest`, `yamldoc`, `pathglob`, `secretstore` |
| `internal/validate` | the checks that span resources, and the difference between a cloud and an infra manifest | `manifest`, `resource`, `yamldoc`, `pathglob`, `granttemplate`, `kube` |
| `internal/kube` | the contract between the deploy engine and the components: objects, labels, apply order, the caller record | `resource`, `k8s.io/apimachinery` |
| `internal/namespaces` | the component of namespaces. For the cloud manifest: `global`, `vpg-infra` and each declared namespace, with its quota, its container defaults, the network policies and the admission policies. It reads the addresses of the cluster's nodes | `kube`, `resource`, `validate`, `k8s.io/apimachinery` |
| `internal/postgresql` | the component of PostgreSQL, which renders nothing | `kube` |
| `internal/k3stest` | the throwaway cluster of the tests with the build tag `k3s`: `cluster.sh` installs it, the package connects to it | `k8s.io/client-go`, `k8s.io/apimachinery` |
| `schemas` | JSON schemas that describe the resource documents to editors; `validate` does not read them | nothing |
| `examples` | example manifests, valid and broken, and the test that checks them | `validate` |
| `internal/selfupdate` | which releases the binary updates from, the key they are verified against and the asset names | the `go.vipengele.org` CLI and update libraries |
| `internal/secretstore` | age keys and encryption, which the vaults use, and the environment-wide secret store (ADR 0017), which no command uses | `yamldoc` |
| `internal/yamldoc` | the one YAML reader and the reference syntax; it also rewrites one entry of a mapping in a file, keeping the rest | nothing in the module |
| `internal/pathglob` | the path glob syntax: parse, compile to a regex, detect overlap and containment | nothing in the module |
| `internal/granttemplate` | parse and fill a grant's output templates (ADR 0025) | nothing in the module |

Outside the module: `action.yml` installs the CLI in a consumer's CI, `scripts/install.sh` is the
installer, and `website/` is the user documentation.

## Invariants

- **Invariant:** YAML is decoded only in `internal/yamldoc`. (`TestYamldocIsTheOnlyReader`)
- **Invariant:** loading a manifest reads nothing outside the entry file's folder, and `validate`
  resolves no `env:` or `vault:` value.
- **Invariant:** `validate`, `init` and the `secret` commands make no network connection, and none reads a
  private key.
- **Invariant:** the installer is rendered from the same configuration the CLI updates itself with, so
  both trust one key and name the same assets. (`TestInstallScriptIsWhatInstallscriptRenders`)
- **Invariant:** the assets the release build publishes are the ones the CLI selects.
  (`TestGoReleaserAssetsAreTheOnesBaseSelects`)
- **Invariant:** the release lookup sends no token from the environment.
  (`TestBaseLooksUpReleasesWithoutAToken`)
- **Invariant:** the secrets a tool consumes for itself live in the store's reserved namespace, never
  under a service. (rule `reserved-secrets-live-outside-service-namespace`)
- **Invariant:** the network of a declared namespace is closed in both directions, and no address a node
  reports is open to it, once k3s has applied
  a pod's policies, except on ports 30000 to 32767, which k3s always admits
  ([threat model](THREAT_MODEL.md#the-cluster)). (`TestNamespacesAreIsolated`, with the build tag `k3s`)
- **Invariant:** an admission policy that cannot be evaluated refuses the request.

## What the cluster must have

The objects `internal/namespaces` renders confine a namespace only on a cluster set up as follows. What they
refuse is in the [threat model](THREAT_MODEL.md#the-cluster).

| Requirement | Without it |
|---|---|
| Traefik in the namespace `traefik`, Linkerd in `linkerd`, CloudNativePG in `cnpg-system` | the network policies refuse their traffic |
| cert-manager running as the service account `cert-manager` of the namespace `cert-manager` | the admission policies refuse the TLS secrets and challenge routes it writes |
| Linkerd installed with its CNI plugin | the `restricted` level refuses the init container of a meshed pod |
| Traefik with `providers.kubernetesCRD.safeNaming: true` | the `<namespace>-<name>` names of two namespaces can collide |
| A ClusterIssuer named `letsencrypt`, whose HTTP-01 solver, if it has one, sets `serviceType: ClusterIP`; a DNS-01 solver needs no Service | no certificate is issued: the policies refuse the `NodePort` Service a solver creates by default |
| The database pods of `global` outside the mesh | a meshed pod is reached on the port of its proxy, which the network policies refuse |
| Each node reporting its public IP address | the pods of a declared namespace can reach the node at that address |
| On each node, an always-on firewall rule, set by server setup and not by this tool, that stops pods reaching the cloud metadata service (169.254.0.0/16), the processes of the nodes that pods have no reason to call, and private addresses outside the cluster's own pod and service ranges, except those a system pod needs, such as the DNS resolver that cluster DNS forwards to. The rule cannot tell pods apart, so each exception applies to every pod | a new pod reaches them before its network policies apply |
| Permission to list nodes for whoever deploys the cloud manifest | the namespaces cannot be rendered |
| No PriorityClass with `globalDefault: true` | the API server gives every pod that class, and the priority-class policy refuses every pod of the declared namespaces |

## Boundaries

The binary meets the outside at this repository's GitHub releases and at the manifest files it reads, which
may come from an unmerged pull request. What crosses and who is trusted is in the
[threat model](THREAT_MODEL.md).

## Cross-cutting concerns

- **Configuration**: environment variables carry the `VPG_INFRA` prefix.
- **Documentation**: a change to what a user types or observes changes `website/docs/` in the same pull
  request. (rule `update-public-docs-with-resource-changes`)
- **Release**: toleo versions the module and signs its checksums. (ADR 0046)

## What this is not

- Not a set of CI pipelines: the consumer owns the workflow, and this repository ships one install action.

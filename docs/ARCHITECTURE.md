# Architecture

Read this before moving a module boundary, adding a dependency between modules or adding a component.
Terms in bold are defined in [CONTEXT.md](../CONTEXT.md) and in the fuller
[glossary](../source/infra/internal/CONTEXT.md). The reasons are in [adr/](adr/), and the rules named
here are in `.agentic-toolkit/definitions/rules/`.

## Overview

`vpg-infra` is a command-line tool built from one Go module. Its commands create a manifest, check it and
manage its vaults (ADR 0048), deploy the cloud manifest, store a vault key in the cluster, report the
version, update the binary from this repository's releases and print shell completion. Only `deploy` and
`vault key set` connect to a cluster, with the SSH access of the person who runs them.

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
  cmd --> connect[internal/connect]
  cmd --> deploy[internal/deploy]
  cmd --> kube
  cmd --> namespaces
  cmd --> postgresql
  connect --> resource
  connect --> yamldoc
  deploy --> kube
  deploy --> resource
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
| `cmd/vpg-infra` | the entry point and its commands; `deploy` also runs `git` on the manifest's checkout | `selfupdate`, `manifest`, `resource`, `validate`, `secretstore`, `yamldoc`, `connect`, `deploy`, `kube`, `namespaces`, `postgresql`, `filippo.io/age`, `k8s.io/client-go`, the `go.vipengele.org` CLI and update libraries |
| `internal/manifest` | load the entry file and the files it includes, from inside its folder only | `yamldoc` |
| `internal/resource` | one type per kind of resource, and the checks of each on its own | `manifest`, `yamldoc`, `pathglob`, `secretstore` |
| `internal/validate` | the checks that span resources, and the difference between a cloud and an infra manifest | `manifest`, `resource`, `yamldoc`, `pathglob`, `granttemplate`, `kube` |
| `internal/kube` | the contract between the deploy engine and the components: objects, labels, apply order, the caller record | `resource`, `k8s.io/apimachinery` |
| `internal/connect` | a tunnel to the cluster's API through the system's `ssh`, with the node's kubeconfig held in memory | `resource`, `yamldoc`, `k8s.io/client-go` |
| `internal/deploy` | the deploy engine: prerequisites, the lock and version record, apply, removal, and storing a vault key | `kube`, `resource`, `k8s.io/client-go`, `k8s.io/apimachinery`, `filippo.io/age`, `golang.org/x/mod` |
| `internal/namespaces` | the component of namespaces: `global` and `vpg-infra` for the cloud manifest | `kube`, `resource`, `validate`, `k8s.io/apimachinery` |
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
- **Invariant:** the cluster is the only record of what was deployed (ADR 0048). `internal/deploy` removes
  nothing unless every component rendered and every object applied.
- **Invariant:** the installer is rendered from the same configuration the CLI updates itself with, so
  both trust one key and name the same assets. (`TestInstallScriptIsWhatInstallscriptRenders`)
- **Invariant:** the assets the release build publishes are the ones the CLI selects.
  (`TestGoReleaserAssetsAreTheOnesBaseSelects`)
- **Invariant:** the release lookup sends no token from the environment.
  (`TestBaseLooksUpReleasesWithoutAToken`)
- **Invariant:** the secrets a tool consumes for itself live in the store's reserved namespace, never
  under a service. (rule `reserved-secrets-live-outside-service-namespace`)

## Boundaries

The binary meets the outside at this repository's GitHub releases, at the manifest files it reads, which
may come from an unmerged pull request, at the system's `git` and `ssh`, and at the cluster it reaches
through `ssh`. What crosses and who is trusted is in the
[threat model](THREAT_MODEL.md).

## Cross-cutting concerns

- **Configuration**: environment variables carry the `VPG_INFRA` prefix.
- **Documentation**: a change to what a user types or observes changes `website/docs/` in the same pull
  request. (rule `update-public-docs-with-resource-changes`)
- **Release**: toleo versions the module and signs its checksums. (ADR 0046)

## What this is not

- Not a set of CI pipelines: the consumer owns the workflow, and this repository ships one install action.

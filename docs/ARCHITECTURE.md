# Architecture

Read this before moving a module boundary, adding a dependency between modules or adding a component.
Terms in bold are defined in [CONTEXT.md](../CONTEXT.md) and in the fuller
[glossary](../source/infra/internal/CONTEXT.md). The reasons are in [adr/](adr/), and the rules named
here are in `.agentic-toolkit/definitions/rules/`.

## Overview

`vipengele-infra` turns a tree of YAML **Resource** folders into running infrastructure. The CLI validates
the tree and runs a Pulumi program in its own process. The program creates cloud resources through
**Provider**s and configures each server over SSH. On the server, the **Agent** starts each service with
its secrets. A separate path delivers a service's build to servers that already exist (ADR 0007).

## Code map

The Go module is `source/infra/`, and the paths below are inside it.

```mermaid
flowchart LR
  yaml[resource folders] --> loader
  loader --> validate
  loader --> program
  validate -->|refuses an invalid tree| cmd[cmd/vipengele-infra]
  cmd --> program
  program --> registry --> providers
  program -->|SSH| host[servers]
  cmd -->|releases and certificates over SSH| host
  host --> agent[cmd/vipengele-infra-agent]
```

The table covers the main packages, so one it does not name may still exist.

| Where | Purpose | Depends on |
|---|---|---|
| `cmd/vipengele-infra` | every command, the Pulumi engine and state, and the SSH pushes outside a deploy | most packages, and `program` |
| `cmd/vipengele-infra-agent`, `internal/agent` | what runs on a server: decrypt, drop privilege, start the service | `hostpaths`, `hostsecrets`, `meshpaths`, `yamldoc` |
| `program` | the Pulumi program: orders and creates everything a deploy makes | most of `internal`; providers through `registry` |
| `internal/types` | the resource specs and the provider interfaces | `meshnginx` |
| `internal/loader`, `internal/yamldoc` | read the resource tree; the one YAML reader | `loader` on `postgres`, `regions`, `sizes`, `types`, `yamldoc` |
| `internal/validate`, `schemas` | every check made before a deploy | `loader` and the packages whose rules it applies |
| `internal/registry` | picks the provider for a name | `providers/hetzner`, `providers/cloudflare` |
| `providers/hetzner`, `providers/cloudflare` | one cloud each | `types`, `naming`, `tags`; `hetzner` also the proxy renderers and `remote` |
| `internal/nginx`, `meshnginx`, `postgres`, `otelcol`, `crowdsec`, `dbbackup` | render configuration and install scripts for a server, without calling Pulumi | little else |
| `internal/secretstore`, `internal/pki`, `internal/meshcert` | encrypted secrets, certificate store, and the one bridge between them | `meshcert` on the other two |
| `internal/agehost`, `internal/hostsecrets` | encrypt a service's secrets to one server | `hostsecrets` on `agehost` |
| `internal/release`, `internal/r2` | stored builds and which one each server runs | `release` on `r2`, `yamldoc` |
| `internal/hostpaths`, `internal/meshpaths`, `internal/naming`, `internal/meshplan` | the single source of every name, path, port and grouping that two sides must agree on | `meshplan` on `meshpaths`, `naming`, `pki`, `regions`, `types` |

Outside the module: `action.yml` installs the CLI in a consumer's CI, `scripts/install.sh` is the
installer, and `website/` is the user documentation.

## Invariants

- **Invariant:** `deploy` validates the tree it is about to apply before it touches state, and an
  unresolved gateway reference fails it. (rule `deploy-validates-and-never-skips-an-unresolved-gateway`)
- **Invariant:** YAML is decoded only in `internal/yamldoc`. (`TestYamldocIsTheOnlyReader`)
- **Invariant:** the agent builds static, without cgo. (`TestStaticNoCgoBuild`)
- **Invariant:** a change to the agent's descriptor fields raises `SupportedVersion`, since the CLI and
  the agents on servers differ in version. (rule `bump-descriptor-supported-version-on-schema-change`)
- **Invariant:** `pki renew` never runs Pulumi, so renewing a certificate cannot ship an infrastructure
  change. (rule `pki-renew-never-runs-pulumi`)
- **Invariant:** only `internal/meshcert` decrypts an intermediate key and signs a certificate with it.
  (rule `meshcert-is-pki-secretstore-bridge`)
- **Invariant:** a database credential reaches a service only through a grant.
  (ADR 0025, `TestResolveRefDatabaseIsRejected`)
- **Invariant:** no credential or network is needed to validate a grant.
  (rule `grantable-fieldnames-must-be-credential-free`)
- **Invariant:** the public proxy and the mesh proxy are two processes, because the mesh one holds the
  services' keys. (ADR 0032)
- **Invariant:** mesh membership, egress ports and gateway routes are derived in one place and never
  written by hand. (ADR 0034, rules `mesh-host-grouping-is-single-sourced`,
  `mesh-egress-port-assignment-is-single-sourced` and `gateway-routes-are-derived-from-public-paths`)
- **Invariant:** a command that deletes state on a server has no `Triggers`, so changing its script never
  runs the old delete. (ADR 0042, `program/adr0042_test.go`)
- **Invariant:** an **Ephemeral environment** reads its source's definition and names everything after
  itself; it never shares a network, and it is only ever created new. (ADR 0028, rules
  `ephemeral-identity-vs-config-source`, `ephemeral-network-segregation` and
  `ephemeral-up-create-only-not-upsert`)
- **Invariant:** no resident daemon of this tool runs on a server. The agent replaces itself with the
  service it starts. (ADR 0041)

## Boundaries

The tool meets the outside at the cloud and DNS APIs (through Pulumi), the servers (SSH), the Pulumi state
backend, the storage that holds builds and backups (`internal/r2`), Grafana (`program/grafana.go`) and the
download hosts of the software it installs. What crosses each and who is trusted is in the
[threat model](THREAT_MODEL.md).

## Cross-cutting concerns

- **Order**: Pulumi runs whatever is not linked by a dependency at the same time. A step on a server that
  must follow another says so with `DependsOn`. (rule `mesh-config-lands-before-callers-restart`)
- **Configuration**: provider credentials come from the process environment through `env:` references; the
  tool keeps no list of secret names.
- **Documentation**: a change to what an operator writes, or to how it behaves, changes `website/docs/` in
  the same pull request. (rule `update-public-docs-with-resource-changes`)
- **Release**: toleo versions the module and signs its checksums. (ADR 0046)

## What this is not

- Not a deployment: definitions and encrypted secrets live in the consumer's repository. (ADR 0017)
- Not a secrets service: nothing is fetched when a service starts. (ADR 0035)
- Not a Pulumi provider: it uses published plugins and builds none.
- Not a set of CI pipelines: the consumer owns the workflow, and this repository ships one install action.

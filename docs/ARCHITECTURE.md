# Architecture

Read this before moving a module boundary, adding a dependency between modules or adding a component.
Terms in bold are defined in [CONTEXT.md](../CONTEXT.md) and in the fuller
[glossary](../source/infra/internal/CONTEXT.md). The reasons are in [adr/](adr/), and the rules named
here are in `.agentic-toolkit/definitions/rules/`.

## Overview

`vpg-infra` is a command-line tool built from one Go module. Its commands report the version, update the
binary from this repository's releases and print shell completion.

## Code map

The Go module is `source/infra/`, and the paths below are inside it.

```mermaid
flowchart LR
  cmd[cmd/vpg-infra] --> selfupdate[internal/selfupdate]
  selfupdate --> releases[GitHub releases]
  secretstore[internal/secretstore] --> yamldoc[internal/yamldoc]
  pathglob[internal/pathglob]
  granttemplate[internal/granttemplate]
```

| Where | Purpose | Depends on |
|---|---|---|
| `cmd/vpg-infra` | the entry point and its commands | `selfupdate`, the `go.vipengele.org` CLI and update libraries |
| `internal/selfupdate` | which releases the binary updates from, the key they are verified against and the asset names | the same libraries |
| `internal/secretstore` | the encrypted secret store committed to git (ADR 0017) | `yamldoc` |
| `internal/yamldoc` | the one YAML reader and the reference syntax | nothing in the module |
| `internal/pathglob` | the path glob syntax: parse, compile to a regex, detect overlap | nothing in the module |
| `internal/granttemplate` | parse and fill a grant's output templates (ADR 0025) | nothing in the module |

No command uses `secretstore`, `yamldoc`, `pathglob` or `granttemplate`.

Outside the module: `action.yml` installs the CLI in a consumer's CI, `scripts/install.sh` is the
installer, and `website/` is the user documentation.

## Invariants

- **Invariant:** YAML is decoded only in `internal/yamldoc`. (`TestYamldocIsTheOnlyReader`)
- **Invariant:** the installer is rendered from the same configuration the CLI updates itself with, so
  both trust one key and name the same assets. (`TestInstallScriptIsWhatInstallscriptRenders`)
- **Invariant:** the assets the release build publishes are the ones the CLI selects.
  (`TestGoReleaserAssetsAreTheOnesBaseSelects`)
- **Invariant:** the release lookup sends no token from the environment.
  (`TestBaseLooksUpReleasesWithoutAToken`)
- **Invariant:** the secrets a tool consumes for itself live in the store's reserved namespace, never
  under a service. (rule `reserved-secrets-live-outside-service-namespace`)

## Boundaries

The binary meets the outside at this repository's GitHub releases. What crosses and who is trusted is in
the [threat model](THREAT_MODEL.md).

## Cross-cutting concerns

- **Configuration**: environment variables carry the `VPG_INFRA` prefix.
- **Documentation**: a change to what a user types or observes changes `website/docs/` in the same pull
  request. (rule `update-public-docs-with-resource-changes`)
- **Release**: toleo versions the module and signs its checksums. (ADR 0046)

## What this is not

- Not a set of CI pipelines: the consumer owns the workflow, and this repository ships one install action.

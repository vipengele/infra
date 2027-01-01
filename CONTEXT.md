# vipengele-infra

A Go toolchain that turns declarative infrastructure definitions (YAML resource folders) into real deployments, through Pulumi and GitHub Actions. It ships two statically-linked binaries: the `vipengele-infra` CLI and the `vipengele-infra-agent` that runs on each host.

The full glossary of the infrastructure domain (resources, regions, ingress, mesh, secrets, releases) is [source/infra/internal/CONTEXT.md](./source/infra/internal/CONTEXT.md). This file holds the terms needed to read the repository's layout and the rest of the documentation.

## Language

**Environment**:
A top-level deployment target the whole configuration is scoped to (`prd`, `dev`). Every command takes exactly one.
_Avoid_: stage, tier

**Ephemeral environment**:
A TTL-bounded, network-segregated clone of a source **Environment**, created on demand and torn down by reaping. It deploys the source's definition under its own isolated identity.
_Avoid_: preview environment, staging

**Resource**:
A named folder under `resources/<env>/` holding a `manifest.yaml` and its sidecar files: a network, compute, database, service, ingress or gateway. Validated against the JSON schemas in `source/infra/schemas`.
_Avoid_: object, component

**Region target**:
An abstract region an **Environment** deploys into. The shared resource set is defined once and instantiated into every region target.
_Avoid_: region, unqualified

**Provider**:
The implementation of a resource type against one cloud (Hetzner for compute and networking, Cloudflare for DNS and ingress). The toolkit defines the interfaces; providers satisfy them.
_Avoid_: plugin, backend

**Mesh**:
The mTLS layer that lets services on different hosts call one another by name, with certificates minted from the repository's own PKI.
_Avoid_: service mesh, VPN

**Agent**:
`vipengele-infra-agent`, the binary on each host that runs as every service's systemd `ExecStart`, decrypts that service's secrets at start and then runs the service.
_Avoid_: daemon, sidecar

**Release**:
A published version of the toolkit, cut by toleo from the module at `source/infra`, with the CLI and agent binaries attached and a signed `checksums.txt`.
_Avoid_: deployment (a **Deployment** applies resources to an environment; a release ships the tool)

## Language on k3s

These terms describe deployment on k3s ([ADR 0047](./docs/adr/0047-k3s-is-the-runtime-of-the-next-major-version.md), [ADR 0048](./docs/adr/0048-resources-belong-to-namespaces-owned-by-one-manifest.md)). Where one shares a word with a term above, the one here is meant for k3s.

**Manifest**:
A set of **Resource**s, listed by one entry file and deployed together. It carries a generated id that stays with it wherever its files are kept.
_Avoid_: stack, project, repository (a repository may hold it, but is not it)

**Cloud manifest**:
The **Manifest** that declares the **Cluster**, its **Namespace**s, its **Shared service**s and their **Vault**.
_Avoid_: configuration repository, root config

**Infra manifest**:
A **Manifest** that declares the services, databases and **Vault**s of one or more **Namespace**s.
_Avoid_: project manifest

**Cluster**:
The k3s cluster that a **Cloud manifest** describes.
_Avoid_: server, environment

**Namespace**:
A closed place on the **Cluster** with its own limits. The **Cloud manifest** declares it and names the one **Manifest** that may put resources in it; one **Manifest** may hold several.
_Avoid_: project, container

**Global namespace**:
The built-in **Namespace** named `global`, owned by the **Cloud manifest**, where **Shared service**s live.
_Avoid_: shared namespace

**Shared service**:
A resource in the **Global namespace** that other **Namespace**s may be allowed to use, such as a PostgreSQL server.
_Avoid_: global service, core service

**Vault**:
The encrypted secrets of one **Namespace**. A service receives only the entries it names.
_Avoid_: secret store, per-service secrets

**Resource reference**:
A resource named as `<namespace>/<kind>/<name>`.
_Avoid_: bare name

## Example dialogue

> **Dev:** I changed a service's manifest. What reads it?
> **Domain expert:** `vipengele-infra validate` checks the **Resource** against its schema, and `deploy` hands the validated set to the Pulumi program, which instantiates it into every **Region target** of the **Environment**.
> **Dev:** And the secrets that service needs?
> **Domain expert:** They are age-encrypted to the host and delivered with the deployment. The **Agent** decrypts them when the service starts, so no plaintext is ever baked into an artifact.

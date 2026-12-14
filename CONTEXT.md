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

## Example dialogue

> **Dev:** I changed a service's manifest. What reads it?
> **Domain expert:** `vipengele-infra validate` checks the **Resource** against its schema, and `deploy` hands the validated set to the Pulumi program, which instantiates it into every **Region target** of the **Environment**.
> **Dev:** And the secrets that service needs?
> **Domain expert:** They are age-encrypted to the host and delivered with the deployment. The **Agent** decrypts them when the service starts, so no plaintext is ever baked into an artifact.

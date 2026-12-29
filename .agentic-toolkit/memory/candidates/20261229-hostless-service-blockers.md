---
about: "what binds a service to a VM: SSH-realized provisioning, host-keyed release manifest, A-records to compute IPs, private-network-only postgres and regional mesh"
saw:
  - source/infra/program/program.go
  - source/infra/internal/validate/validate.go
  - source/infra/internal/release/manifest.go
  - source/infra/providers/cloudflare/dns.go
  - source/infra/internal/postgres/config.go
  - source/infra/internal/types/types.go
---

validate.go (checkService) requires a resolved host with deploy_user plus `user`; schemas/service.json
requires host, user, pki. release.Manifest is keyed by host (manifest.go SetDeployment).
cloudflare/dns.go emits only type A from ComputeOutputs.PublicIP; derivedRecords never sets Proxied.
postgres/config.go:42-66 listens on localhost+private IP and admits only the network CIDR.
program.Run requires the deploy SSH key on every run (resolveDeployKey). registry.go knows only
hetzner and cloudflare; a new Pulumi plugin must be added to stdPlugins (cmd/.../plugins.go) and
mirrored in vipengele/infra-toolchain-mirror.

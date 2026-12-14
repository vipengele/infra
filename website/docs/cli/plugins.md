---
sidebar_position: 5
---

# vipengele-infra plugins

Manage Pulumi provider plugin binaries.

## vipengele-infra plugins install

Download and install the provider plugins for the current release.

```bash
vipengele-infra plugins install [--version <tag>]
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--version` | (current vipengele-infra version) | Plugin release tag to download |

### What it installs

The standard Pulumi provider plugins the project needs — `pulumi-resource-hcloud` (Hetzner),
`pulumi-resource-cloudflare`, and `pulumi-resource-random` (stable per-service database passwords) —
downloaded from their published releases. Self-hosted PostgreSQL (ADR-0036) ships no custom plugin.

### Example

```bash
# Install plugins matching the current vipengele-infra version
vipengele-infra plugins install

# Install a specific version
vipengele-infra plugins install --version v1.2.0
```

### In GitHub Actions

The [install action](/github-actions/overview#the-install-action) runs `vipengele-infra plugins install`
automatically after downloading the binary.

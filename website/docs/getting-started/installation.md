---
sidebar_position: 2
---

# Installation

## Download the binary

Download the latest `vipengele-infra` binary from the
[GitHub Releases](https://github.com/vipengele/infra/releases) page.

```bash
# macOS (Apple Silicon)
curl -L https://github.com/vipengele/infra/releases/latest/download/vipengele-infra_latest_darwin_arm64.tar.gz \
  | tar -xz vipengele-infra
chmod +x vipengele-infra
sudo mv vipengele-infra /usr/local/bin/

# macOS (Intel)
curl -L https://github.com/vipengele/infra/releases/latest/download/vipengele-infra_latest_darwin_amd64.tar.gz \
  | tar -xz vipengele-infra
chmod +x vipengele-infra && sudo mv vipengele-infra /usr/local/bin/

# Linux (amd64)
curl -L https://github.com/vipengele/infra/releases/latest/download/vipengele-infra_latest_linux_amd64.tar.gz \
  | tar -xz vipengele-infra
chmod +x vipengele-infra && sudo mv vipengele-infra /usr/local/bin/
```

## Install Pulumi provider plugins

After installing `vipengele-infra`, install the provider plugins it needs:

```bash
vipengele-infra plugins install
```

This downloads the standard published Pulumi provider plugins your project needs (for example
`pulumi-random`) and places them on `$PATH`. vipengele-infra builds no provider plugins of its own. The
Hetzner and Cloudflare providers use the standard Pulumi SDK and require no additional installation.

## Verify

```bash
vipengele-infra --version
```

## GitHub Actions

For CI use, add the install action to your workflow:

```yaml
- uses: vipengele/infra@v6
```

This downloads `vipengele-infra` and runs `vipengele-infra plugins install` automatically.
See [GitHub Actions: Overview](/github-actions/overview) for the full reusable workflow setup.

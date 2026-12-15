# vipengele-infra

[![gt CI](https://github.com/vipengele/infra/actions/workflows/ci-orchestration.yml/badge.svg)](https://github.com/vipengele/infra/actions/workflows/ci-orchestration.yml)
[![Release](https://github.com/vipengele/infra/actions/workflows/toleo.yml/badge.svg)](https://github.com/vipengele/infra/actions/workflows/toleo.yml)
[![codecov](https://codecov.io/gh/vipengele/infra/graph/badge.svg)](https://codecov.io/gh/vipengele/infra)
[![Semgrep](https://img.shields.io/badge/semgrep-scanned-1B2733?logo=semgrep)](https://semgrep.dev/orgs/wardnet/findings?repo=vipengele/infra)
[![Docs](https://img.shields.io/badge/docs-vipengele.github.io%2Finfra-blue)](https://vipengele.github.io/infra/)

**vipengele-infra** turns declarative YAML resource definitions into real cloud deployments using Pulumi and GitHub Actions. It enforces an opinionated multi-region, multi-provider infrastructure model with built-in runtime secret delivery for services.

📖 **Full documentation:** [vipengele.github.io/infra](https://vipengele.github.io/infra/)

## Quick install

```bash
# macOS (Apple Silicon) and Linux — installs to ~/.local/bin by default
curl -fsSL https://github.com/vipengele/infra/releases/latest/download/install.sh | sh

vipengele-infra plugins install
```

Every release's `checksums.txt` is signed with minisign. `install.sh` verifies the signature against the
release key it embeds when `minisign` is on `PATH`; without it, the script refuses to install unless you set
`VIPENGELE_INFRA_ALLOW_UNSIGNED=1` or answer its prompt, so install `minisign` first.

Set `VIPENGELE_INFRA_VERSION` / `VIPENGELE_INFRA_INSTALL_DIR` to pin a version or change the destination. Once
installed, `vipengele-infra update` upgrades the CLI in place. While a newer release exists, vipengele-infra
prints a one-line notice after each command (the version check itself runs at most once a day,
and never in CI or non-interactive runs).

See [Installation](https://vipengele.github.io/infra/getting-started/installation) for all platforms.

## Binaries

This repository builds two statically-linked, fully self-contained binaries:

| Binary | Purpose | Platforms |
|--------|---------|-----------|
| `vipengele-infra` | The CLI you invoke directly | linux amd64/arm64, darwin arm64 |
| `vipengele-infra-agent` | On-host runtime agent — the systemd ExecStart for every service; decrypts its host-key-encrypted secrets at start, drops privilege, execs the service | linux amd64/arm64 |

`vipengele-infra-agent` is downloaded onto each host by `vipengele-infra deploy` (pinned to the deploying vipengele-infra version) — you never invoke it directly. vipengele-infra builds no provider plugins of its own; `vipengele-infra plugins install` fetches the standard published Pulumi plugins a project needs.

## In GitHub Actions

vipengele-infra ships **one** action — it installs the CLI. You own your workflow and inject your providers'
secrets as env vars:

```yaml
- uses: vipengele/infra@v6   # installs the latest vipengele-infra release
- run: vipengele-infra deploy prd --yes
```

See [GitHub Actions: Overview](https://vipengele.github.io/infra/github-actions/overview) for starter
workflows and the bring-your-own-workflow model.

# vpg-infra

[![gt CI](https://github.com/vipengele/infra/actions/workflows/ci-orchestration.yml/badge.svg)](https://github.com/vipengele/infra/actions/workflows/ci-orchestration.yml)
[![Release](https://github.com/vipengele/infra/actions/workflows/toleo.yml/badge.svg)](https://github.com/vipengele/infra/actions/workflows/toleo.yml)
[![codecov](https://codecov.io/gh/vipengele/infra/graph/badge.svg)](https://codecov.io/gh/vipengele/infra)
[![Semgrep](https://img.shields.io/badge/semgrep-scanned-1B2733?logo=semgrep)](https://semgrep.dev/orgs/wardnet/findings?repo=vipengele/infra)
[![Docs](https://img.shields.io/badge/docs-vipengele.github.io%2Finfra-blue)](https://vipengele.github.io/infra/)

**vpg-infra** is the command-line tool of vipengele/infra. Its commands are `version`, `update` and
`completion`.

📖 **Full documentation:** [vipengele.github.io/infra](https://vipengele.github.io/infra/)

## Quick install

```bash
# macOS (Apple Silicon) and Linux — installs to ~/.local/bin by default
curl -fsSL https://github.com/vipengele/infra/releases/latest/download/install.sh | sh
```

Every release's `checksums.txt` is signed with minisign. `install.sh` verifies the signature against the
release key it embeds when `minisign` is on `PATH`; without it, the script refuses to install unless you set
`VPG_INFRA_ALLOW_UNSIGNED=1` or answer its prompt, so install `minisign` first.

Set `VPG_INFRA_VERSION` / `VPG_INFRA_INSTALL_DIR` to pin a version or change the destination. Once
installed, `vpg-infra update` upgrades the CLI in place. While a newer release exists, vpg-infra
prints a one-line notice after a command (the version check itself runs at most once a day,
and never in CI or non-interactive runs).

See [Installation](https://vipengele.github.io/infra/getting-started/installation) for all platforms.

## In GitHub Actions

One action installs the CLI. You own your workflow:

```yaml
- uses: vipengele/infra@v7   # installs the latest vpg-infra release
- run: vpg-infra version
```

---
sidebar_position: 2
---

# Installation

## Install the binary

The installer downloads the release binary for your platform (macOS on Apple Silicon, Linux on amd64
or arm64), verifies it, installs it to `~/.local/bin` and installs the shell completion:

```bash
curl -fsSL https://github.com/vipengele/infra/releases/latest/download/install.sh | sh
```

Every release's `checksums.txt` is signed with minisign (`checksums.txt.minisig`). The installer checks
that signature against the release key it embeds, then checks the binary against `checksums.txt`.
Install [minisign](https://jedisct1.github.io/minisign/) first so the signature can be verified; without
it the script asks before installing, and refuses when there is no terminal to ask, unless you set
`VPG_INFRA_ALLOW_UNSIGNED=1`.

| Variable | Effect |
|----------|--------|
| `VPG_INFRA_VERSION` | Install this release (`v7.0.0` or `7.0.0`) instead of the latest |
| `VPG_INFRA_INSTALL_DIR` | Install here instead of `~/.local/bin` |
| `VPG_INFRA_BASE_URL` | Download releases from this server instead of `https://github.com` |
| `VPG_INFRA_NO_COMPLETION` | Set to `1` to skip installing the shell completion |
| `VPG_INFRA_ALLOW_UNSIGNED` | Set to `1` to install on the checksum alone when minisign is missing |

To download by hand, fetch `vpg-infra_<version>_<os>_<arch>` (a raw binary), `checksums.txt` and
`checksums.txt.minisig` from the release page and verify them yourself.

## Verify

```bash
vpg-infra version
```

## Update

`vpg-infra update` replaces the binary with the latest release, after a confirmation that `--yes`
answers in advance. It verifies the release the same way the installer does. `--to <version>` installs a
named release, and `--check` only reports whether a newer release exists. A binary built from source is
not updated.

A one-line notice after a command says when a newer release exists. The check runs at most once a day,
only on a terminal, and never in CI or on a development build. Set `VPG_INFRA_NO_UPDATE_CHECK` to any
value to turn it off.

`vpg-infra deploy` also asks for the latest release, on every run and also in CI, and warns when a newer
one exists. `VPG_INFRA_NO_UPDATE_CHECK` does not turn that off.

## GitHub Actions

For CI use, add the install action to your workflow:

```yaml
- uses: vipengele/infra@v7
```

It installs the latest release. The `version` input pins one (`version: v7.0.0`). The action verifies the
release signature, and installs minisign for that on Linux runners (x86_64 and aarch64); on any other
runner, install minisign in an earlier step.

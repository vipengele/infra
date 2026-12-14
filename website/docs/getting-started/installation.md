---
sidebar_position: 2
---

# Installation

## Install the binary

The installer downloads the release binary for your platform (macOS on Apple Silicon, Linux on amd64
or arm64), verifies it and installs it to `~/.local/bin`:

```bash
curl -fsSL https://github.com/vipengele/infra/releases/latest/download/install.sh | sh
```

Every release's `checksums.txt` is signed with minisign (`checksums.txt.minisig`). The installer checks
that signature against the release key it embeds, then checks the binary against `checksums.txt`.
Install [minisign](https://jedisct1.github.io/minisign/) first so the signature can be verified; without
it the script refuses to install unless you set `VIPENGELE_INFRA_ALLOW_UNSIGNED=1`.

| Variable | Effect |
|----------|--------|
| `VIPENGELE_INFRA_VERSION` | Install this release (`v7.0.0` or `7.0.0`) instead of the latest |
| `VIPENGELE_INFRA_INSTALL_DIR` | Install here instead of `~/.local/bin` |
| `VIPENGELE_INFRA_NO_COMPLETION` | Set to `1` to skip installing the shell completion |
| `VIPENGELE_INFRA_ALLOW_UNSIGNED` | Set to `1` to install on the checksum alone when minisign is missing |

To download by hand, fetch `vipengele-infra_<version>_<os>_<arch>` (a raw binary), `checksums.txt` and
`checksums.txt.minisig` from the release page and verify them yourself.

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
vipengele-infra version
```

## Update

`vipengele-infra update` replaces the binary with the latest release after verifying it the same way the
installer does; `vipengele-infra update --check` only reports whether a newer release exists. See
[update](/cli/update).

## GitHub Actions

For CI use, add the install action to your workflow:

```yaml
- uses: vipengele/infra@v6
```

This downloads `vipengele-infra` and runs `vipengele-infra plugins install` automatically.
See [GitHub Actions: Overview](/github-actions/overview) for the full reusable workflow setup.

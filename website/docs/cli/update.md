---
sidebar_position: 12
---

# vipengele-infra update

Replace the running binary with the latest release, or the one `--to` names. The release's
`checksums.txt` is verified against its minisign signature and the key built into the binary, and the
binary against `checksums.txt`, before anything is replaced.

## Usage

```bash
vipengele-infra update [--check] [--to <version>] [--yes]
```

Run `vipengele-infra update --help` for the full flag list. A binary built from source (`dev`) is
refused: update it with git.

## Background check

After every command except `update` and `version`, a one-line notice on stderr says when a newer release
exists. The check runs at most once a day, only on a terminal, and never in CI or on a development
build. `VIPENGELE_INFRA_NO_UPDATE_CHECK=1` turns it off for one invocation.

After updating, run `vipengele-infra plugins install` to update the matching provider plugins.

## Global flags

Every command takes `--dir`/`-d` (resources directory, default `./resources`), `--config`/`-c` (project
config file, default `./vipengele-infra.yaml`), `--verbose`/`-v`, `--quiet`/`-q` and `--no-color`.
`vipengele-infra completion <shell>` prints the shell completion.

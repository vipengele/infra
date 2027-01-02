---
slug: /
sidebar_position: 1
---

# Introduction

**vpg-infra** is the command-line tool of [vipengele/infra](https://github.com/vipengele/infra). It is one
statically-linked binary for Linux (amd64 and arm64) and macOS (Apple Silicon).

It reads [manifests](../resources/manifest.md): YAML files that declare a k3s cluster, and the services and
databases of its namespaces. It checks them and manages their encrypted secrets. No command deploys them.

| Command | What it does |
|---------|--------------|
| [`vpg-infra init`](../commands/init.md) | Create a manifest's entry file |
| [`vpg-infra validate`](../commands/validate.md) | Check a manifest and the files it includes |
| [`vpg-infra secret`](../commands/secret.md) | Manage the vaults of a manifest |
| `vpg-infra version` | Print the version and build information |
| `vpg-infra update` | Replace the binary with a release |
| `vpg-infra completion <shell>` | Print the completion script for bash, zsh, fish or powershell |

`vpg-infra <command> --help` lists a command's flags, and `--json` makes output machine-readable.

## Next

- [Installation](/getting-started/installation)
- [Checking pull requests](/getting-started/pull-requests)

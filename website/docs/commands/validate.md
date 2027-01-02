---
sidebar_position: 2
---

# vpg-infra validate

Checks a [manifest](../resources/manifest.md) and the files it includes.

```bash
vpg-infra validate
vpg-infra validate -f infra/vpg-infra.yaml
```

| Flag | Default | Meaning |
|------|---------|---------|
| `-f`, `--file` | `vpg-infra.yaml` | The manifest's entry file |

It reads the manifest's files only. It needs no network, no key and no environment variable, and it
changes nothing.

## What it checks

- The entry file and the `include` lines, and that the included files declare at least one resource.
- The fields and formats of each resource, as its page describes.
- That names are used once, that a namespace has one vault, and that each manifest holds only what belongs
  to it.
- That references within the manifest exist, and that `vault:KEY` entries are in the vault.
- The paths, rate limits, grants and environment of services.

A reference into the other manifest is not followed. For example, the `server` of a database is declared in
the cloud manifest.

## Output

Every problem is reported at once, each with its file, line and resource:

```text
infra/services.yaml:44: shop/service/web: public_paths.0: overlaps a public path of shop/service/api, which shares a domain
```

The exit status is zero when the manifest is valid. A warning, such as a vault entry nothing reads, does not
change it. No message quotes an environment value or a vault value.

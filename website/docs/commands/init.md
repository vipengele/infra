---
sidebar_position: 1
---

# vpg-infra init

Creates the entry file of a [manifest](../resources/manifest.md) with a new id.

```bash
vpg-infra init
vpg-infra init -f infra/vpg-infra.yaml
```

| Flag | Default | Meaning |
|------|---------|---------|
| `-f`, `--file` | `vpg-infra.yaml` | The entry file to create |

`--file` names the file, not its folder: a value that ends in `/` is refused. The folder must exist. An existing
file is never overwritten.

A symlinked folder on the absolute path of `--file` is refused. That path includes the one the current directory
was entered by.

- In a git checkout, every folder below the outermost one that holds `.git` is checked. That folder and those
  above it may be symlinks.
- Outside a git checkout only the last folder, the one the file goes in, is checked: a symlink above it is
  followed.

The new file includes `"*.yaml"`: every file ending in `.yaml` beside it. Give the manifest its own folder,
or narrow `include`, so that no other YAML file is read as a resource. The manifest is valid once one of the
included files declares a resource.

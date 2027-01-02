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

The folder must exist. An existing file is never overwritten.

A folder that is a symlink is refused. In a relative path this covers every folder of the path. An absolute path
below the current directory is checked from there down, any other only in its last folder.

The new file includes `"*.yaml"`: every file ending in `.yaml` beside it. Give the manifest its own folder,
or narrow `include`, so that no other YAML file is read as a resource. The manifest is valid once one of the
included files declares a resource.

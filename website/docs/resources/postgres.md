---
sidebar_position: 4
---

# PostgreSQL server

A database server, shared by the namespaces. It belongs to `global`, so the cloud manifest declares it.

```yaml
kind: postgres
name: main
namespace: global
version: 18
memory: 1Gi
storage: 20Gi
backup:
  keep: 30d
```

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | The server's name, referred to as `global/postgres/<name>` |
| `namespace` | yes | `global` |
| `version` | yes | `17` or `18` |
| `memory` | yes | The server's memory |
| `storage` | yes | The size of its volume |
| `backup.keep` | no | How long backups are kept, as a number of days such as `30d`. Required when `backup` is present |
| `protect` | no | Marks the server as one that is not deleted when it leaves the files. Default: `true` |

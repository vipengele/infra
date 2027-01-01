---
sidebar_position: 5
---

# Database

A database on a shared PostgreSQL server. An infra manifest declares it in one of its namespaces. A
[service](service.md) of the same namespace reaches it through a grant.

```yaml
kind: database
name: orders
namespace: shop
server: global/postgres/main
```

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | The database's name |
| `namespace` | yes | The namespace it belongs to |
| `server` | yes | The server, as `global/postgres/<name>` |
| `protect` | no | Marks the database as one that is not deleted when it leaves the files. Default: `true` |

The server is declared in the cloud manifest, so `validate` checks the form of `server` and not that the
server exists.

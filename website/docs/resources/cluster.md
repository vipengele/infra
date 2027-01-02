---
sidebar_position: 2
---

# Cluster

The k3s cluster that a cloud manifest describes. A cloud manifest holds exactly one.

```yaml
kind: cluster
name: main
base_domain: example.com
min_version: v7.0.0
backups:
  endpoint: https://s3.example.com
  bucket: example-backups
  access_key_id: vault:BACKUP_ACCESS_KEY_ID
  secret_access_key: vault:BACKUP_SECRET_ACCESS_KEY
default_rate_limit:
  requests_per_second: 20
  burst: 40
```

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | The cluster's name. No namespace may take it |
| `base_domain` | yes | A lower-case domain name with at least one dot |
| `min_version` | no | The oldest `vpg-infra` version that may deploy this cluster, as `vX.Y.Z`. [`deploy`](../commands/deploy.md) refuses an older one; `validate` checks the format only |
| `backups.endpoint` | yes | The object store that holds database backups |
| `backups.bucket` | yes | The bucket in it |
| `backups.access_key_id` | yes | `vault:KEY`, an entry of the `global` [vault](vault.md) |
| `backups.secret_access_key` | yes | `vault:KEY`, an entry of the `global` vault |
| `default_rate_limit` | no | `requests_per_second` and `burst`, both whole numbers above zero. Default: 20 and 40. When the key is present, the block needs both fields |

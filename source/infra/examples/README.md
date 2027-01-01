# Example manifests

- `cloud/` is a cloud manifest: the cluster, a namespace, a database server and the global vault.
- `infra/` is an infra manifest: two services, a database and the vault of the namespace `shop`.
- `bad/` holds one broken file of each kind. Each replaces the file of the same name in `cloud/` or
  `infra/`, and `vpg-infra validate` rejects the result.

```bash
vpg-infra validate -f cloud/vpg-infra.yaml
vpg-infra validate -f infra/vpg-infra.yaml
```

The private keys of the vaults are not kept anywhere, so the values in them cannot be read.

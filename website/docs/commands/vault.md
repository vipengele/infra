---
sidebar_position: 5
---

# vpg-infra vault

Stores the private key of a namespace's [vault](../resources/vault.md) in the cluster. Create the vault and
its key with [`secret init`](secret.md#init).

## key set

```bash
vpg-infra vault key set global                  # asks for the key
vpg-infra vault key set shop < shop.key
vpg-infra vault key set shop -f cloud/vpg-infra.yaml
```

| Flag | Default | Meaning |
|------|---------|---------|
| `-f`, `--file` | `vpg-infra.yaml` | The cloud manifest's entry file, which names the cluster |

The namespace is `global` or one the cloud manifest declares.

The key (`AGE-SECRET-KEY-...`) is read from the standard input, or from a prompt that does not show it.
Never pass it as an argument. Before reading it, the command shows on the standard error the host the key
will be stored at, the cluster's name under its `base_domain`, unless `--quiet` is given. Check it. When the cloud manifest holds the vault of the namespace, the key must match
its `recipient`. Otherwise, a key that matches the `recipient` of another namespace's vault in the cloud
manifest is refused. A vault that the cloud manifest does not hold is not compared.

The command connects over SSH, with the same [access](deploy.md#access) as `deploy`, and stores the key in
the Secret `vpg-infra-vault-key` of the namespace. It creates the namespace if it is missing, without limits.
Running it again replaces the key.

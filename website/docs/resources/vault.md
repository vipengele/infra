---
sidebar_position: 6
---

# Vault

The encrypted secrets of one namespace, each value encrypted with [age](https://age-encryption.org) to the
vault's public key. A namespace has one vault. The cloud manifest holds the vault of `global` only, and an
infra manifest holds the vaults of its own namespaces.

```yaml
kind: vault
namespace: shop
recipient: age1...
secrets:
  PAYMENT_API_KEY: |
    -----BEGIN AGE ENCRYPTED FILE-----
    ...
    -----END AGE ENCRYPTED FILE-----
```

| Field | Required | Meaning |
|-------|----------|---------|
| `namespace` | yes | The namespace the secrets belong to |
| `recipient` | yes | The age public key, `age1...` |
| `secrets` | yes | A map of name to armored age ciphertext. `{}` when empty |

Write a vault with the [`secret`](../commands/secret.md) commands. The private key is not in the manifest.

## Using a secret

A value `vault:KEY` reads the entry `KEY` of the vault of the resource's own namespace: in a service's
`environment`, and in the backup keys of the cluster, which read the `global` vault. A service receives
only the entries it names. A value two namespaces need is stored in both vaults.

`validate` checks that every `vault:KEY` has an entry and that every entry is an armored age file with a
well-formed header, and warns about an entry nothing reads. It does not have the private key, so it cannot
tell whether an entry was encrypted to the `recipient`, and it cannot detect a wrong header MAC or a damaged
payload.

## Who can read it

Whoever holds the private key can read every value in the vault. Whoever can commit to the repository can
replace a value or the `recipient`, so review every change to a vault. Replacing the `recipient` does not
reveal the values already stored, but whoever replaces it can read the values set from then on. Run
[`secret set`](../commands/secret.md#set) only on a checkout whose `recipient` you have reviewed or checked:
the command prints it before it reads the value, unless `--quiet` is given.

---
about: "no command decrypts a vault: the key env var has no caller, vaults have one key each, and Validate returns no loaded resources"
saw:
  - source/infra/internal/secretstore/age.go
  - source/infra/internal/validate/validate.go
  - docs/ARCHITECTURE.md
---

- `secretstore.Decrypt` and `IdentityFromEnv` (`VPG_INFRA_SECRETS_KEY`, age.go) have no non-test caller:
  `git grep -n 'IdentityFromEnv\|Decrypt(' -- source/infra`.
- `secret init` generates a new key pair per vault (cmd/vpg-infra/secret.go `initVault`), so one variable
  holds the key of one vault.
- ARCHITECTURE.md invariant: `validate`, `init` and `secret` read no private key and make no connection.
- `validate.Validate` returns only warnings and an error; the manifest id, the Set and the cloud/infra
  classification stay inside the package.

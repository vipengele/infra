---
about: "a replaced vault recipient cannot be detected from the stored values"
saw:
  - source/infra/internal/secretstore/age.go
  - docs/THREAT_MODEL.md
---

- An age X25519 stanza does not name its recipient, so without the private key nothing shows which key
  a stored entry is encrypted to (age.go `Encrypt`).
- A fingerprint stored beside each entry is computed from the public key, so whoever swaps
  `recipient` can rewrite it. A guard needs state outside the repository (docs/THREAT_MODEL.md,
  accepted risks).

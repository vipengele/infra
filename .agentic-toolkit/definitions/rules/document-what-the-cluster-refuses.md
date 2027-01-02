---
description: A change to what a declared namespace is held to updates the threat model, the architecture and the namespace page.
---
# Update the cluster documents with any change to what a declared namespace is held to

No command shows these limits to an owner or a reviewer, and the tests pass with the documents stale.

## Applies to

Quotas, defaults, network policies and admission policies in `source/infra/internal/namespaces`. Update:

- `docs/THREAT_MODEL.md`, "The cluster": what is refused and what is not covered.
- `docs/ARCHITECTURE.md`, "What the cluster must have": what the objects rely on.
- `website/docs/resources/namespace.md`, "On the cluster": both, for the namespace's owner.

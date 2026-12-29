---
about: "how the removed Neon provider worked, when it went, and the defects it carried that a re-add must not copy"
saw:
  - docs/adr/0036-self-hosted-postgres-and-cluster-database-split.md
  - source/infra/internal/pgrole/pgrole.go
---

Removed in c6dc3c8 (2026-07-06, first tag v5.0.0), reason: free-tier limit (ADR-0036 Context). Read
with `git show c6dc3c8~1:providers/neon/...` (clone is shallow until `git fetch --unshallow`).

- Own `pulumi-resource-neon` binary over the Neon REST API; one project per (container, region), a
  branch + owner role + database per database spec; per-service role via API then GRANTs over pgx.
- `NeonDatabase.Delete` refused branch "main", which was the adapter's default branch.
- The `NeonDatabase` resource ID was the branch ID and Delete removed the whole branch, so databases
  sharing a branch were destroyed together.
- `NeonRole.Diff` ignored owner URI and API key, because Neon URIs are not byte-stable.
- HTTP 423 (project locked) needed retry with backoff (ed96fc7).
- Its grants keyed default privileges to the owner, not the role creating tables; `pgrole` fixes that
  but now assumes a superuser session.

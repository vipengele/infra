---
about: "the retained managed database seam is not wired: validate accepts a managed provider, deploy rejects it, and several paths assume self-hosted"
saw:
  - source/infra/program/dbcluster.go
  - source/infra/internal/registry/registry.go
  - source/infra/internal/validate/validate.go
  - source/infra/program/program.go
  - source/infra/internal/grafanaalert/builtin.go
---

- `program/dbcluster.go` `provisionDatabaseClusters` errors on any non-self-hosted provider and never
  calls `reg.Database` (`grep -rn 'reg\.Database(' source/infra` -> 0 hits), so registering a provider
  in `registry.Database` alone does nothing.
- `validate.resolvedProviderErr` accepts any provider listed in the regions.yaml providers block
  (fixtures use `provider: neon`), so validate passes and deploy fails.
- `validate.go` grant check rejects `database/global/*` from a regional service for every provider.
- `program.go` `hasDatabase` counts managed clusters too, so the Grafana "Postgres Metrics Missing"
  built-in (NoDataAlerting) would fire in a managed-only env (read, not run).

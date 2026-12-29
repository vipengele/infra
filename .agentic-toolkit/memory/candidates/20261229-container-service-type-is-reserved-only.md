---
about: "service type: container is accepted with only a warning and would be provisioned as raw; the only recorded plan is pull-based delivery, with no platform named"
saw:
  - docs/adr/0004-compute-kind-and-service.md
  - docs/adr/0007-provision-deployment-split.md
  - source/infra/internal/validate/validate.go
  - source/infra/program/program.go
  - source/infra/schemas/service.json
---

ADR-0004 reserves `compute.kind=cluster` and service `type: container` on a vm host. ADR-0007 says
`container` delivery is pull-based and deferred. validate.go:1961 only appends a warning;
`grep -rn '\.Type ==\|s\.Type' program internal cmd` shows no branch on ServiceSpec.Type outside
validate, so `provisionServices` (program.go:627) treats it as raw. `git log --all -S'Cloud Run'`
and `-S'serverless'` show no serverless-container plan in this repo (the serverless hit is Neon).

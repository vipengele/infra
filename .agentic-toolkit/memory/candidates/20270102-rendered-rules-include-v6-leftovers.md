---
about: "the rendered .claude/rules and .agents/rules hold rules about deleted version 6 code; the tracked rules are in .agentic-toolkit/definitions/rules"
saw:
  - .agentic-toolkit/definitions/rules/*.md
  - source/infra/internal/*
---

- `diff <(ls .claude/rules) <(ls .agentic-toolkit/definitions/rules)`: 45 rendered files against 6
  sources. `never-quote-manifest-content-in-errors` and `update-resource-docs-with-manifest-changes`
  are missing from the rendered set, and the rendered `redact-url-parse-errors` and
  `update-public-docs-with-resource-changes` carry version 6 text.
- The rules that name `program/`, `providers/`, `internal/agent` and the like describe packages that
  do not exist under `source/infra/internal/`.
- AGENTS.md indexes the 45 rendered rules, so read `.agentic-toolkit/definitions/rules/` instead.

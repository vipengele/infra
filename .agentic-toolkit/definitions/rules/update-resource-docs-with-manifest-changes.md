---
description: A change to a manifest field or check updates the kind's page under website/docs/resources, its schema and the examples.
---
# Update a resource kind's docs, schema and examples with any change to its fields or checks

The website is what an operator reads before writing a manifest, and the build passes without it.
`TestSchemasMatchTypes` compares field names, types and required fields, not patterns or other checks.

## Applies to

`source/infra/internal/manifest`, `source/infra/internal/resource` and `source/infra/internal/validate`.
The pages are `website/docs/resources/<kind>.md` (`manifest.md` for the entry file), the schemas are
`source/infra/schemas/<kind>.json`, and the examples are `source/infra/examples/`.

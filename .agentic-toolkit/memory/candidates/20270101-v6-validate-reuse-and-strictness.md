---
about: "v6 validate: manifests are strict only through JSON Schema; grant and naming pull Pulumi via types, so only pathglob, yamldoc, secretstore and schemas are clean to reuse"
saw:
  - source/infra/internal/validate/validate.go
  - source/infra/internal/yamldoc/yamldoc.go
  - source/infra/internal/grant/grant.go
  - source/infra/internal/naming/naming.go
  - source/infra/internal/loader/loader.go
---

- Manifests are decoded with `Document.Decode` (non-strict), in `readFolders` (validate.go:112) and
  `loadTypeFromFolders` (loader.go:173). Unknown keys are rejected only by `additionalProperties: false`
  in schemas/*.json. Files with no schema (variables.yaml, regions.yaml, vipengele-infra.yaml,
  secrets.enc.yaml) silently drop unknown keys.
- `compileSchemas` (validate.go:1282) names every schema by hand; a new schema file is not picked up.
- Schema errors carry a JSON pointer, no line number (validate.go:1337).
- `go list -f '{{.Imports}}'`: grant imports pulumi and internal/types; naming imports internal/types,
  which imports pulumi; loader imports types. pathglob, yamldoc, schemas and secretstore do not.
  `grant.ParseTemplate`/`FieldNames` are credential-free but live in the Pulumi-importing package.

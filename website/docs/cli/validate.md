---
sidebar_position: 1
---

# vipengele-infra validate

Validate all resource definitions for an environment against their JSON schemas. Also reads
`vipengele-infra.yaml` to resolve [project-level provider defaults](/configuration/vipengele-infra-yaml#providers):
a resource that omits `provider:` is checked against the default for its class, and a "no provider
configured" error is raised if neither a per-resource value nor a default is present.

## Usage

```bash
vipengele-infra validate <env> [flags]
```

## Arguments

| Argument | Description |
|----------|-------------|
| `env` | Environment name (e.g. `prd`, `dev`). Resolves to `resources/<env>/`. |

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--dir` / `-d` | `./resources` | Path to the resources directory |
| `--config` / `-c` | `./vipengele-infra.yaml` | Path to the project config file |

## Output

Reports each invalid file with its path and schema errors:

```
resources/prd/regional/compute/bridge/manifest.yaml: no provider configured for class "compute"
resources/prd/regional/network/ingress/manifest.yaml: valid

validation failed
```

Exits `0` on success, non-zero on any validation error.

## Example

```bash
vipengele-infra validate prd
vipengele-infra validate dev --dir ./infra/resources
```

## When to run

Always run `vipengele-infra validate` before opening a PR. The CI workflow calls it automatically
via the `validate` reusable workflow.

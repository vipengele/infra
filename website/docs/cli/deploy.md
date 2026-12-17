---
sidebar_position: 3
---

# vipengele-infra deploy

Deploy (apply) infrastructure changes for a stack using the Pulumi Automation API.

## Usage

```bash
vipengele-infra deploy <env> [flags]
```

The environment is a required positional argument (e.g. `prd`) — it is the Pulumi stack name.

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--stack-config` | `vipengele-infra.<env>.yaml` | Path to the stack config file (optional; a missing default file means no extra config) |
| `--yes` / `-y` | `false` | Auto-approve without interactive prompt |
| `--output` / `-o` | `""` (human) | Output format: `""` for human-readable, `json` for structured JSON |
| `--ssh-key` | `$VIPENGELE_INFRA_DEPLOY_KEY` | SSH deploy key used by the post-deploy [mesh baseline](#mesh-baseline) trigger (only needed when the env has mesh services) |
| `--config` / `-c` | `./vipengele-infra.yaml` | Path to the project config file |
| `--dir` / `-d` | `./resources` | Path to the resources directory |

## Interactive confirmation

Without `--yes`, vipengele-infra prompts:

```
Deploy stack "prd"? Type 'yes' to confirm:
```

Use `--yes` in CI or scripted contexts: when stdin is not a terminal the prompt cannot be answered,
and `deploy` fails rather than exiting 0 having applied nothing.

## Secret delivery

For each service whose container declares secrets, `deploy` resolves every `environment.yaml` entry
(plus any `grants:` outputs) into one plaintext map, age-encrypts it directly to the host's own SSH
key, and writes a secret-free `descriptor.yaml` plus that encrypted `secrets.age` onto the host over
SSH. `vipengele-infra-agent` decrypts `secrets.age` locally at boot and injects the values as environment
variables; no secret value is baked into any artifact and there is no runtime fetch from any backend.
See [Secrets → How secrets reach a service](../resources/secrets#how-secrets-reach-a-service).

## Mesh baseline

When the environment has mesh services (any service with `pki:`), `deploy` runs one more step after a
successful `up`: it mints the environment's mesh leaf material (the same core as
[`vipengele-infra pki renew`](./pki)) and SSHes each mesh host to push its updated `leaf.age` directly, then
unconditionally reload-or-restarts the mesh proxy — so the per-host proxies pick up real leaves
immediately instead of serving their self-signed placeholder certificates. The step needs
`VIPENGELE_INFRA_SECRETS_KEY` (already required for secret delivery) and the deploy SSH key (`--ssh-key` /
`VIPENGELE_INFRA_DEPLOY_KEY`). A failed push is reported per host; rerun `vipengele-infra pki renew` to retry. See
[How a renewed leaf reaches a running host](./pki#how-a-renewed-leaf-reaches-a-running-host).

## State management

After a successful deploy, vipengele-infra:

- Writes the deploy descriptor to `deploy/<env>.yaml`
- If using `git-branch` backend: commits and pushes updated Pulumi state to the state branch

## JSON output

```json
{
  "environment": "prd",
  "summary": {
    "create": 2,
    "update": 1,
    "delete": 0,
    "same": 4
  }
}
```

## Examples

```bash
# Interactive deploy
vipengele-infra deploy --stack prd --stack-config vipengele-infra.prd.yaml

# CI deploy (auto-approve, JSON output)
vipengele-infra deploy --stack prd --stack-config vipengele-infra.prd.yaml --yes --output json
```

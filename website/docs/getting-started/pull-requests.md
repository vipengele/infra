---
sidebar_position: 3
---

# Checking pull requests

[`vpg-infra validate`](../commands/validate.md) needs no secret and no network, so it can run on every pull
request, one from a fork included. This workflow uses the install action:

```yaml
name: validate
on: pull_request

permissions:
  contents: read

jobs:
  validate:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: vipengele/infra@v7
      - run: vpg-infra validate
```

The workflow runs once `v7.0.0` of vipengele/infra is released.

For a manifest in a folder, name its entry file: `vpg-infra validate -f infra/vpg-infra.yaml`.

Use the `pull_request` trigger. `pull_request_target` gives the job secrets and a write token, which a check
of unreviewed files has no use for.

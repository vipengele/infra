---
sidebar_position: 4
---

# vpg-infra deploy

Makes the cluster match the cloud manifest.

```bash
vpg-infra deploy
vpg-infra deploy -f cloud/vpg-infra.yaml
```

| Flag | Default | Meaning |
|------|---------|---------|
| `-f`, `--file` | `vpg-infra.yaml` | The cloud manifest's entry file |

Only the cloud [manifest](../resources/manifest.md) can be deployed: an infra manifest is refused.

:::note
`deploy` creates the namespaces `global` and `vpg-infra`. It does not create the declared
[namespaces](../resources/namespace.md) or [PostgreSQL servers](../resources/postgres.md), and applies no
limit, permission or release restriction.
:::

## Access

`deploy` runs your system's `ssh` to `<cluster name>.<base_domain>`, as in `main.example.com`, so your SSH
configuration, keys, agent and known hosts apply.

- The host key must already be known. Run `ssh main.example.com` once, check the key and accept it.
- The SSH user is `root` or has passwordless `sudo`, because the command reads
  `/etc/rancher/k3s/k3s.yaml` on the node.
- `deploy` then acts as the cluster's administrator, through a tunnel that lasts as long as the command.
  It does not write the kubeconfig to disk.

There is no login for CI: a person runs `deploy` with their own SSH access.

## The commit

The manifest is in a git checkout, and `git` is installed. `deploy` refuses a manifest whose folder holds
uncommitted or untracked files, and a manifest with a file that git does not track, an ignored one included.

## Checks before it changes anything

- The manifest passes [`validate`](validate.md).
- The cluster has cert-manager, trust-manager, Linkerd and Traefik. `deploy` does not install them.
- Every vault that has entries has the private key of its recipient in the cluster. Store it with
  [`vault key set`](vault.md).
- `vpg-infra` is not older than the cluster's [`min_version`](../resources/cluster.md), nor than the
  version that last deployed the manifest. A build without a release version is refused where there is a
  version to compare it with.
- The time of the checked-out commit is not earlier than that of the commit last deployed, nor more than
  5 minutes ahead of your clock. To reset the comparison with the last deploy, remove the annotation
  `vpg-infra.vipengele.org/commit-time` from the manifest's Lease in the `vpg-infra` namespace, which the
  refusal names.
- No other deploy of the manifest is running. After a deploy that died, the next one waits about a minute.

A deploy that fails partway counts as the last one: its version and commit are recorded before the first
object is applied.

## What it changes

`deploy` applies the manifest's objects, and then removes those the manifest no longer holds. When an object
fails to apply, nothing is removed; run `deploy` again once the cause is fixed.

- An object that was changed or deleted by hand is restored. A field added by hand that the files do not set
  stays.
- A protected object is kept, and so is a namespace that holds one, with everything of the manifest in it.
  Setting `protect: false` takes effect once a deploy has applied it: remove the resource from the files in a
  later deploy.

## Output

Each object removed is printed as `removed <kind> <namespace>/<name>`, and each one kept as
`kept ...: ... is protected`. A warning says when a newer `vpg-infra` release exists.

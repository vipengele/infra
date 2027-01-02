---
sidebar_position: 3
---

# Namespace

A closed place on the cluster with its own limits. The cloud manifest declares it and names the one
manifest that may deploy into it. One manifest may own several namespaces.

```yaml
kind: namespace
name: shop
manifest: 01BX5ZZKBKACTAV9WEVGEMMVRZ
repository: example/shop
release_repositories:
  - example/shop-web
memory: 2Gi
cpu: 2
global_resources:
  - global/postgres/main
domains:
  - shop.example.com
max_rate_limit:
  requests_per_second: 100
  burst: 200
```

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | The namespace's name |
| `manifest` | yes | The `id` of the infra manifest that owns the namespace. It is not the cloud manifest's own id |
| `repository` | yes | The GitHub repository of that manifest, as `owner/name` |
| `release_repositories` | no | Other repositories that release into the namespace, each as `owner/name`, none listed twice |
| `memory` | yes | The memory limit of the namespace |
| `cpu` | yes | The CPU limit of the namespace |
| `global_resources` | no | The shared services the namespace may use, as `global/<kind>/<name>`. Each is declared in the cloud manifest |
| `domains` | no | The domain names of the namespace |
| `max_rate_limit` | no | The highest rate limit of the namespace: `requests_per_second` and `burst`. When the key is present, the block needs both fields |

## Repositories

Namespaces with the same `manifest` name the same `repository`, and a `repository` serves one
`manifest`. GitHub repository names ignore case, so `Example/Shop` and `example/shop` are one
repository. These two rules do not cover `release_repositories`.

## Reserved names

No namespace is called `global`, `mgmt`, `default`, `traefik`, `cert-manager`, `linkerd`,
`cnpg-system` or `vpg-infra`, starts with `kube-`, or has the cluster's name. `global` is built in: it belongs to the
cloud manifest and holds the shared services. `vpg-infra` holds the tool's own objects. No infra
manifest puts a resource in a reserved namespace.

## What is not compared

`validate` reads one manifest at a time, so it does not check an infra manifest against the namespace
that names it: not its id, its memory or CPU, its domains, its shared services or its rate limits. It
does not compare any rate limit with `max_rate_limit`.

Two namespaces may list the same domain. `validate` does not compare the public paths of services in
different manifests, so their owners keep them apart.

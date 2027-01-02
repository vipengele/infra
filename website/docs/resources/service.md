---
sidebar_position: 7
---

# Service

A long-running program in a namespace of an infra manifest.

```yaml
kind: service
name: api
namespace: shop
port: 8080
health_path: /healthz
memory: 256Mi
cpu: 500m
environment:
  LOG_LEVEL: info
  PAYMENT_API_KEY: vault:PAYMENT_API_KEY
domains:
  - shop.example.com
public_paths:
  - /v1/**
internal_paths:
  - /internal/**
allowed_services:
  - shop/service/web
rate_limits:
  - path: /v1/**
    requests_per_second: 20
    burst: 40
  - path: /v1/login
    requests_per_second: 1
    burst: 5
grants:
  - resource: shop/database/orders
    permission: rw
    outputs:
      DATABASE_URL: "{URL}"
```

This example lets `shop/service/web` call its internal paths, so the manifest declares that service too.

| Field | Required | Meaning |
|-------|----------|---------|
| `name` | yes | The service's name |
| `namespace` | yes | The namespace it belongs to |
| `port` | yes | The port it listens on, 1 to 65535 |
| `health_path` | yes | The path that reports its health: an exact path, without `*` |
| `memory` | yes | Its memory |
| `cpu` | no | Its CPU |
| `environment` | no | Environment variables |
| `domains` | no | The domain names it answers on |
| `public_paths` | no | The paths open to the internet |
| `internal_paths` | no | The paths open to `allowed_services` only |
| `allowed_services` | no | The services that may call the internal paths, as `<namespace>/service/<name>` |
| `rate_limits` | no | Limits per path: `path`, `requests_per_second` and `burst` |
| `grants` | no | Access to databases |

## Environment

A value is a literal, `env:NAME` (an environment variable, whose name is letters, digits and `_` and does not start with a digit) or `vault:KEY` (an entry of the namespace's
[vault](vault.md)). Every value is a string, so quote numbers and booleans: `PORT: "8080"`.

A name holds letters, digits and `_` and does not start with a digit. Names starting with `VPG_INFRA_` are
reserved. A name is used once across `environment` and the outputs of the grants.

## Paths

A path starts with `/`, is not `/` itself and does not end with `/`. A segment holds the characters
`A-Za-z0-9._-` and `*`, which stands for one or more characters within the segment. A last segment `**`
takes the path itself and everything below it: `/v1/**` covers `/v1` and `/v1/users/7`. `/**` alone is
rejected.

- `internal_paths` needs `allowed_services`, and `allowed_services` needs `internal_paths`.
- An internal path does not overlap a public path of the same service.
- Two services of one manifest that share a domain have no overlapping public paths, so that a request has one
  destination.
- `allowed_services` names services of the same namespace, declared in this manifest.

## Rate limits

Each `path` of a rate limit lies inside one of the `public_paths`. Limits may nest, and the innermost one
applies: above, `/v1/login` has its own limit and the rest of `/v1/**` the wider one. Any other overlap,
the same path twice included, is rejected. `requests_per_second` and `burst` are whole numbers above zero.

## Grants

```yaml
grants:
  - resource: shop/database/orders
    permission: ro
    outputs:
      DB_USER: "{USER}"
      DATABASE_URL: "postgres://{USER}:{PASSWORD}@{HOST}:{PORT}/{DBNAME}"
```

| Field | Required | Meaning |
|-------|----------|---------|
| `resource` | yes | A database of the service's own namespace, declared in this manifest |
| `permission` | yes | `ro` or `rw` |
| `outputs` | yes | Environment variable name to template. At least one |

A template holds at least one of `{USER}`, `{PASSWORD}`, `{HOST}`, `{PORT}`, `{DBNAME}` and `{URL}`, and no
other field. A service has one grant per database.

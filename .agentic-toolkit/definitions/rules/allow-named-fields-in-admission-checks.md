---
description: An admission check on an object that can claim a host or change the proxy names the fields it allows, not the ones it forbids.
---
# Name the allowed fields in an admission check, never the forbidden ones

A later version of an API adds fields that a list of forbidden ones does not name, so a namespace could
use them to claim another namespace's host or change the proxy.

## Applies to

Admission policies in `source/infra/internal/namespaces` for routes, middlewares, certificates and other
objects that can claim a host or change the proxy.

## Example

```go
onlyFields("object.spec", "entryPoints", "routes", "tls") // RIGHT: any other field is refused
"!has(object.spec.tls.options)"                           // WRONG: every other field is let through
```

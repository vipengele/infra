# The tool's own secrets live in the store's reserved namespace, not under a service

The secret store (`source/infra/internal/secretstore.Store`) has two disjoint
two-level maps:

- **`Services`** (`services:` in `secrets.enc.yaml`): service secrets, keyed by
  (service, KEY), reached through `Get`/`Set`/`Delete`/`Keys`.
- **`Reserved`** (`reserved:`): environment-level secrets that belong to no
  service, keyed by (namespace, KEY), reached through
  `GetReserved`/`SetReserved`/`DeleteReserved`/`ReservedKeys`.

A secret the tool consumes for itself goes in `Reserved`. Never model it as a
service with a magic name (that steals a plausible name from the user), and never
as a mangled sentinel name. A user may then give a service any name without
colliding.

Secrets are keyed by the **service** that uses them, never by a grouping of
services: a value two services need is stored twice, so a secret's blast radius is
the unit that rotates it. `Load` rejects a store with a `containers:` block, since a
non-strict decode would otherwise drop it and serve no secrets from it.

## Applies to

`source/infra/internal/secretstore/store.go` (the `Services`/`Reserved` split and
the shared `ns*` helpers) and any code that reads or writes a store.

---
sidebar_position: 1
---

# Manifest

A manifest is a set of resources, listed by one entry file and deployed as a whole. File names and folders
mean nothing: a resource is what its document says.

There are two sorts:

| Manifest | Holds |
|----------|-------|
| Cloud manifest | one [cluster](cluster.md), the [namespaces](namespace.md), the [PostgreSQL servers](postgres.md) and the [vault](vault.md) of `global` |
| Infra manifest | [services](service.md), [databases](database.md) and the vaults of their namespaces |

A manifest that declares a cluster, a namespace or a PostgreSQL server, or that declares a `global` vault
and no service or database, is checked as a cloud manifest. Any other is checked as an infra manifest.

[`validate`](../commands/validate.md) checks a manifest. [`deploy`](../commands/deploy.md) deploys the cloud
manifest only; no command deploys an infra manifest.

## Entry file

The entry file is `vpg-infra.yaml` unless `--file` names another. [`init`](../commands/init.md) creates it.

```yaml
kind: manifest
id: 01ARZ3NDEKTSV4RRFFQ69G5FAV
include:
  - "*.yaml"
```

| Field | Required | Meaning |
|-------|----------|---------|
| `kind` | yes | `manifest` |
| `id` | yes | A ULID in upper case. It identifies the manifest wherever its files are kept, so never copy it into another manifest |
| `include` | yes | File names or globs, relative to the entry file's folder |

The entry file holds the manifest document and nothing else. An `include` item with no value, such as a `-`
with nothing after it, is an error.

## Included files

- A file holds one or more YAML documents separated by `---`. Every document states its `kind`.
- An unknown kind or an unknown field is an error.
- Every item of a list has a value: a `-` with nothing after it, or a `null`, is an error.
- Each `include` line must match at least one file. A glob may match the entry file, which is read once.
- A path must stay inside the entry file's folder, symlinks included, and name regular files.
- Each file and folder name that an `include` line names or matches holds only the letters `A` to `Z` in
  either case, digits, `.`, `_` and `-`. The one exception is the entry file: a glob may match it whatever
  its name.
- `**` is not supported. `*` does not cross a `/`.
- As in a shell, a glob skips a file or folder whose name starts with `.`, unless that part of the pattern
  starts with `.` too, as in `.*.yaml`.

## Names and references

A name is lower-case letters, digits and `-`, starts with a letter, ends with a letter or a digit, and is
at most 63 characters long. A resource is referred to as `<namespace>/<kind>/<name>`, such as
`shop/database/orders`. A name is used once per namespace and kind.

Sizes are a whole number of `Mi` or `Gi`, such as `512Mi`. CPU is a number above zero, such as `2` or
`0.5`, or millicores, such as `500m`.

## Example

The repository holds a
[cloud manifest and an infra manifest](https://github.com/vipengele/infra/tree/main/source/infra/examples)
that pass `validate`, and a broken file of each kind.

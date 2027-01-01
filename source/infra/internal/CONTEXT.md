# Packages

The language of the packages under `internal/`.

## Language

**Environment**:
A top-level target that configuration is scoped to (`prd`, `dev`). Each has its own secret store.
_Avoid_: stage, tier

**Secret store**:
The file `resources/<env>/secrets.enc.yaml`: one age ciphertext per value, all encrypted to the X25519
recipient the file records. Only the holder of the matching identity, `VPG_INFRA_SECRETS_KEY`, reads
them (ADR-0017).
_Avoid_: vault, secrets service

**Service secret**:
A value in the **Secret store** keyed by (service, KEY).

**Reserved namespace**:
The part of the **Secret store** for values that belong to no service, keyed by (namespace, KEY).

**Reference**:
A whole YAML value written `<scheme>:<key>`: `env:NAME`, `vault:KEY` or
`ref:<type>/<name>.<output>`. A value with no scheme is a literal. A reference is never interpolated
into other text.

**Chain**:
The ordered resolvers a caller passes when it reads a document. The chain decides which **Reference**
schemes the document can reach; reading a document resolves nothing.

**Grant**:
A service's declared, permissioned (`ro` or `rw`) access to a resource, delivered as credential material
(ADR-0025).
_Avoid_: conflating with a `ref:` **Reference**, which only reads an existing output

**Field**:
A named piece of credential material a **Grant** produces: a **value** field (a string) or a **file**
field (a path to a file).

**Output template**:
The text of one environment variable a **Grant** materializes, with `{FIELD}` placeholders. A file-field
template is the placeholder alone.

**Path glob**:
A restricted absolute-path pattern in which `*` matches within one segment and a final `**` matches any
suffix. Two globs **overlap** when one request path matches both.

## Flagged ambiguities

- **"Reference"**: the `<scheme>:<key>` syntax as a whole, not only the `ref:` scheme.

# A grant output template for a file field contains only the placeholder

A file-field output template (for example `{CERT}` or `{KEY}`) is exactly the
placeholder and nothing else: no prefix, no suffix. The field resolves to the path
of a file, so literal text around it yields a path that does not parse. Value-field
templates (for example `{USER}:{PASSWORD}@{HOST}:{PORT}/{DBNAME}`) compose literals
and placeholders freely. The two kinds never appear in one template.

## Applies to

`source/infra/internal/granttemplate` and any code that validates grant `outputs:`
templates. A template that references a file field passes only when
`!HasLiteral()` and `len(Fields()) == 1`.

## Example

```yaml
outputs:
  CA_CERT: "{CERT}"       # CORRECT: a bare placeholder
  CA_CERT: "path={CERT}"  # WRONG: literal text mixed with a file field
```

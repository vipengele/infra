---
description: Never quote a value from a manifest file in an error or warning; show a name only after checking its characters.
---
# Never quote a value from a manifest file in an error or warning

A manifest is read from unmerged pull requests and its messages land in CI logs. A quoted value can leak
a secret pasted in the wrong place, and unchecked text can forge log lines.

## Applies to

Code in `source/infra/` that reports on a manifest's content or on command arguments: say what is wanted,
with the file and line. Show a name only after a name pattern or `yamldoc.PlainName` accepts it. Errors
from `pathglob.Parse`, `granttemplate.ParseTemplate`, `yaml.v3` and `os.Root` can carry file text, so
replace or redact them.

## Example

```go
c.fail(src, id, fmt.Sprintf("bad path %q", path), "public_paths") // WRONG
c.fail(src, id, "want an absolute path", "public_paths")          // RIGHT
```

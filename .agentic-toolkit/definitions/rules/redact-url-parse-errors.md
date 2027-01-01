# Never let url.Parse errors echo the input URL in error messages

`url.Parse` returns `*url.Error`, whose `Error()` method embeds the raw input
verbatim, including any password in the userinfo component. Wrapping such an error
directly with `%w` or `%v` leaks the credential into terminal output, logs and CI
output. Unwrap it with `errors.As(err, &ue)` and emit only `ue.Err` (the parse
reason), saying that the URL is redacted.

## Applies to

Any code in `source/infra/` that calls `url.Parse` on a value that can contain a
password (a connection URI, an endpoint override with credentials).

## Example

```go
// WRONG: leaks the raw URI, password included, into the error message
u, err := url.Parse(raw)
if err != nil {
    return fmt.Errorf("parse URL: %w", err) // *url.Error embeds raw verbatim
}

// CORRECT: emit only the parse reason
u, err := url.Parse(raw)
if err != nil {
    var ue *url.Error
    if errors.As(err, &ue) {
        return fmt.Errorf("parse URL: %v (url redacted)", ue.Err)
    }
    return errors.New("parse URL: invalid (url redacted)")
}
```

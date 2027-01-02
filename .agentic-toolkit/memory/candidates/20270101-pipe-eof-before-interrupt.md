---
about: "an interrupt does not reliably reach a command's context before a piped input ends"
saw:
  - source/infra/cmd/vpg-infra/secret.go
---

- Ctrl-C kills the producer and the CLI together, and the CLI library cancels ctx asynchronously, so
  `io.ReadAll` can return a partial value with a nil error while `ctx.Err()` is still nil
  (secret.go `readValue`).
- `signal.Reset` and `signal.Notify` do not remove the race: a pipe's EOF does not say whether the
  writer finished. `readValue` waits `interruptWait` for the cancellation, which bounds the window
  without closing it.

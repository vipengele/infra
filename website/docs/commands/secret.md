---
sidebar_position: 3
---

# vpg-infra secret

Manages the [vaults](../resources/vault.md) of a manifest. The commands work on its files only: none needs a
private key or a network.

| Command | What it does |
|---------|--------------|
| `vpg-infra secret init <namespace>` | Create the vault of a namespace and print its private key |
| `vpg-infra secret set <namespace> <KEY>` | Add or replace a secret |
| `vpg-infra secret ls <namespace>` | List the names of the secrets |
| `vpg-infra secret rm <namespace> <KEY>` | Remove a secret |

Each takes `-f`, `--file`, the manifest's entry file (default `vpg-infra.yaml`).

`init`, `set` and `rm` do not write through a symlink. They refuse a vault file that is one, and a symlinked
folder on the absolute path of `--file`, which includes the path the current directory was entered by:

- In a git checkout, every folder below the outermost one that holds `.git` is checked. That folder and those
  above it may be symlinks.
- Outside a git checkout only the last folder, the manifest's own, is checked: a symlink above it is followed.

## init

```bash
vpg-infra secret init shop
vpg-infra secret init shop -o vaults/shop.yaml
```

`-o`, `--output` names the new file relative to the manifest's folder, not to the current one. The default
is `vault-<namespace>.yaml`. The folder must exist, the file must not, and the manifest's `include` must
match it. A namespace that already has a vault is refused.

The private key (`AGE-SECRET-KEY-...`) is the only thing written to the standard output. It is shown once
and stored nowhere: keep it somewhere safe, out of the repository and out of CI logs. Without it the
secrets cannot be read.

## set

```bash
vpg-infra secret set shop PAYMENT_API_KEY              # asks for the value
vpg-infra secret set shop TLS_KEY < key.pem            # reads the file
```

`KEY` holds letters, digits and `_` and does not start with a digit. The value is read from the standard
input, without one newline at its end. An empty value is refused. Never pass a value as an argument.

At a terminal the command asks for a single line and does not show it. Backspace removes a character, Ctrl-U
clears the line, and Ctrl-C stops the command with exit code 130 and stores nothing. Pipe a value the prompt
refuses:

- one of more than one line, whether or not a paste of it ends in a newline;
- one of 1000 bytes or more, because a terminal can drop part of a long line;
- one with a control character other than a tab, which a key such as an arrow or Ctrl-Z sends.

A pasted line that ends in a newline is submitted as if you had pressed Enter; without one, press Enter
yourself. The command asks the terminal to mark where a paste starts and ends (bracketed paste), and waits
for the end of a marked paste however slowly it arrives. If the end never arrives, press Ctrl-C.

Redirecting the standard error does not change this. Without the marks, because the terminal does not support
them, a paste counts as finished once nothing arrives for 100 ms after its first line. If a slow connection
pauses a paste of more lines for longer than that, the first line is stored and the rest goes to your shell.
Pipe the value there.

A Ctrl-C that cuts a piped value short stops the write, but one the command learns of more than 100 ms after
the input ends is missed, so set the secret again after interrupting.

The value is encrypted to the `recipient` written in the vault file. The command shows that key and the file
on the standard error before it reads the value, and names the key again once the secret is set; `--quiet`
hides both lines. Anyone who can change the file can put their own key there, so check that the key is the one
you expect, above all in a checkout you have not reviewed.

While it writes, the command holds a `.<vault file>.tmp` file beside the vault. A command that is killed can
leave it behind, and later writes are refused until you delete it.

Only the entry is rewritten; the rest of the file is kept as it was. A file that uses YAML anchors, aliases
or tags is not rewritten: edit it by hand.

## ls and rm

```bash
vpg-infra secret ls shop
vpg-infra secret rm shop PAYMENT_API_KEY
```

`ls` prints names, never values.

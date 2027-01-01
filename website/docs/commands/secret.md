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
input, without one newline at its end. At a terminal the command asks for a single line and does not show
it, so pipe a value of more than one line. A paste of several lines is refused, but one of two lines that
does not end in a newline is not recognised and only its first line is stored. A terminal cuts a long line
off, so an answer of 1000 bytes or more is refused: pipe such a value too. An empty value is refused. Never
pass a value as an argument.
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

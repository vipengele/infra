# Threat model

Read this before writing, reviewing or triaging code that touches access, secrets, personal data,
logging, untrusted input or network exposure. To report a vulnerability, see
[SECURITY.md](../SECURITY.md).

Paths under `internal/` and `cmd/` are in `source/infra/`. ADRs are in
[adr/](adr/), and the repository's written rules are in `.agentic-toolkit/definitions/rules/`.

## What this is and where it runs

`vpg-infra` is a command-line tool a user runs on their own machine or in their own CI. It creates and
checks manifests (ADR 0048), manages their vaults, deploys the cloud manifest, reports its version, prints
shell completion and replaces itself with a release of this repository. Only `deploy` and `vault key set`
connect to a cluster, over the user's SSH access. While they run, `ssh` listens on a loopback port that
tunnels to the cluster's API; otherwise nothing listens.
`scripts/install.sh` and `action.yml` install it.

## What we protect

1. The release signing key, which decides what the installer and `vpg-infra update` accept.
2. The machine or CI job that installs and runs the binary.
3. The private key of each vault, an age key that decrypts every value of one namespace.
4. The secret values themselves.
5. Administrator access to the cluster.

## Who is trusted

- **The maintainers of this repository**, to merge and to release.
- **The user** who runs the tool, with their environment, credentials and machine.

Trust in a party does not extend to the content of a change under review. That is untrusted whoever
wrote it.

## Untrusted input

| Input | Enters at | Before it is used |
|---|---|---|
| This project's own release binaries | `scripts/install.sh`, `internal/selfupdate` | the release's minisign signature, then the checksum |
| A pull request, a fork or an issue | CI | it runs without stored secrets, as the next section says |
| A manifest and the files it includes | `internal/manifest`, `internal/resource`, `internal/validate`, the `secret` commands | as "Untrusted manifests" says |
| The cloud manifest that names a cluster | `deploy`, `vault key set` | read as "Untrusted manifests" says, then acted on as "Reaching and changing a cluster" says |
| The node's kubeconfig | `internal/connect` | `ssh` checks the host key, and decoding refuses any field but the expected ones |
| The minisign download | `action.yml`, `.github/workflows/toleo-ship.yml` | a SHA-256 pinned in this repository |

## Untrusted manifests

A consumer runs `vpg-infra validate` on pull requests, so every file of a manifest is treated as written by
an attacker.

- Only files inside the entry file's folder are read, through `os.Root`, so neither a path nor a symlink
  leaves it. Only regular files are opened.
- Nothing is executed and no `env:` or `vault:` value is resolved. `validate` needs no network connection and
  no key.
- A message does not quote a value from a file, so a secret pasted where it does not belong stays out of the
  CI log. Names of files and of unknown fields do appear.
- A file built to be large or slow to check costs the time of its own CI job.

## Vaults

- `secret init` prints the new private key to the standard output, once, and stores it nowhere. Run it on a
  user's machine, never in CI, where the log would keep the key.
- `secret set` reads the value from the standard input or a hidden prompt, never from an argument, and no
  message quotes an argument that is not a well-formed name.
- `secret set` encrypts to the `recipient` written in the vault file, and shows that key on the standard error
  before it reads the value, unless `--quiet` is given. On an unreviewed checkout the key can be the
  author's, so check it.
- `validate` does not decrypt, so it does not show that an entry is encrypted to the `recipient`.
- The commands write only inside the manifest's folder and not through a symlink inside it. `init`, which
  creates the entry file where the user says, overwrites nothing.
- The commands that write refuse a manifest folder reached through a symlink below the outermost folder on its
  absolute path that holds `.git`, so a symlink committed to a checkout cannot redirect a write. Outside a git
  checkout, such as in an unpacked archive, only the manifest's own folder is checked: a symlink above it is
  followed.

## Reaching and changing a cluster

- `ssh` is the system's, so the user's configuration, keys, agent and known hosts apply, except that the
  host key must already be known and no shared connection is reused. The host is the cluster's name under
  its `base_domain`, passed after `--`.
- The node's administrator kubeconfig is read over that session, held in memory, never written to disk and
  quoted in no error. A kubeconfig that would run a program, read a local file, name a proxy or turn off the
  check of the server's certificate is refused.
- `deploy` and `vault key set` act with the manifest as it is on disk and with the user's administrator
  access: run them only on a reviewed checkout of the cloud manifest.
- `deploy` runs `git` in the nearest folder, at or above the manifest's, that holds `.git`. `git` honours the
  user's own configuration and that of their clone's `.git`, which no commit can change. A repository formed
  by tracked files, whose configuration could name programs to run, is never used.
- `vault key set` reads the private key from the standard input or a hidden prompt, and stores it in a
  Secret of the namespace. Before it reads the key, it shows on the standard error the host the manifest
  names, where the key will be stored, unless `--quiet` is given. No message quotes the key or an argument
  that is not valid. It compares the key with the `recipient` of the namespace's vault in the cloud manifest
  or, when it holds none, refuses a key that matches another vault's there. It is compared with no vault
  outside the cloud manifest.

## Secrets in CI

- A stored secret is available only through a GitHub environment, and only when that environment is
  protected to `main`. This has no exception for tags. The `GITHUB_TOKEN` of a job is not a stored secret.
- A release is the merge of a toleo release pull request into `main` (ADR 0046). Nothing is released from
  a hand-made tag.

## Logs, errors and output

- May be logged: opaque internal IDs, and request or user objects once redacted. IP addresses may appear
  in server logs and audit records.
- Never logged: credentials, session and reset tokens, and contact details, email addresses included.
- A method that takes an ID as input assumes it is opaque, so the ID is safe to log. Passing an email
  address, a name or another contact detail as an ID is the caller's error.
- An error from `url.Parse` is never printed or wrapped as it arrived: it repeats the URL, password
  included (rule `redact-url-parse-errors`).
- A decrypted secret is returned in memory and never written to disk.
- The one credential printed is the private key `secret init` creates, which is its output.

## Mechanisms to reuse

- **Secrets in git**: a vault per namespace, encrypted with `internal/secretstore` and rewritten with
  `internal/yamldoc`. In the environment-wide store of `internal/secretstore`, secrets a tool consumes for
  itself go in its reserved namespace, never under a service.
- **Reading a manifest**: `internal/manifest`. An error about a file's content goes through the redaction of
  `internal/yamldoc`.
- **Release verification**: `internal/selfupdate` holds the one trusted public key. The release lookup is
  unauthenticated, so a token in the environment is never sent.

## Accepted risks

| Risk | Why it is accepted | Holds as long as |
|---|---|---|
| Anyone who can commit to a consumer repository can replace a secret or a vault's `recipient`. Whoever changes the `recipient` can read the values set from then on, but not those already stored | encrypting needs only the public key | changes to vaults are reviewed before they merge, and `secret set` runs only on a checkout whose `recipient` was reviewed or checked (the command prints it) |
| Anyone with administrator rights on a cluster, or root on its node, can read every secret a manifest puts there (ADR 0048) | the cluster holds the secrets its services run with; encryption at rest protects a copy of the datastore only | those rights are held only by people trusted with every secret |
| Whoever can change the cloud manifest's `name` or `base_domain` chooses the host that receives a vault key and the administrator writes of `deploy` and `vault key set` | the manifest is what names the cluster, and `ssh` refuses a host whose key is not already known | both commands run only on a reviewed checkout, and `ssh` trusts only host keys the user checked |
| CI runs the owner's own tools, such as `gt` and `toleo`, at moving versions | their owner is this repository's owner | every third-party action or download is pinned |
| Dependabot's minor and patch updates merge without being read | the waiting period gives a bad release time to surface | the waiting period and passing checks stay, and a person merges a major version |
| Once added, a dependency is trusted in every job, its install scripts included, even where a job publishes or signs | adding a dependency means vetting it | it was vetted when it was added |

## Judging a finding

1. Does the attacker it needs already hold a trusted position above, without going through a change
   under review? Then it is a correctness bug at most, not a vulnerability.
2. Does untrusted input reach something it can harm, without the handling stated above? Then it is a
   vulnerability.
3. Is its whole harm an accepted risk, under the stated condition? Then it is settled.
4. Is it not covered here? Say so, and judge it on its own.

# Threat model

Read this before writing, reviewing or triaging code that touches access, secrets, personal data,
logging, untrusted input or network exposure. To report a vulnerability, see
[SECURITY.md](../SECURITY.md).

Paths under `internal/` and `cmd/` are in `source/infra/`. ADRs are in
[adr/](adr/), and the repository's written rules are in `.agentic-toolkit/definitions/rules/`.

## What this is and where it runs

`vpg-infra` is a command-line tool a user runs on their own machine or in their own CI. It reports its
version, prints shell completion and replaces itself with a release of this repository. It listens on no
network. `scripts/install.sh` and `action.yml` install it.

## What we protect

1. The release signing key, which decides what the installer and `vpg-infra update` accept.
2. The machine or CI job that installs and runs the binary.
3. `VPG_INFRA_SECRETS_KEY`, which decrypts every value in an environment's secret store (ADR 0017).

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
| The minisign download | `action.yml`, `.github/workflows/toleo-ship.yml` | a SHA-256 pinned in this repository |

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

## Mechanisms to reuse

- **Secrets in git**: `internal/secretstore`. Secrets a tool consumes for itself go in its reserved
  namespace, never under a service.
- **Release verification**: `internal/selfupdate` holds the one trusted public key. The release lookup is
  unauthenticated, so a token in the environment is never sent.

## Accepted risks

| Risk | Why it is accepted | Holds as long as |
|---|---|---|
| Anyone who can commit to a consumer repository can replace a secret, though not read one | encrypting needs only the public key (ADR 0017) | changes to the store are reviewed before they merge |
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

# Threat model

Read this before writing, reviewing or triaging code that touches access, secrets, personal data,
logging, untrusted input or network exposure. To report a vulnerability, see
[SECURITY.md](../SECURITY.md).

Paths under `internal/`, `cmd/`, `program/` and `providers/` are in `source/infra/`. ADRs are in
[adr/](adr/), and the repository's written rules are in `.agentic-toolkit/definitions/rules/`.

## What this is and where it runs

`vipengele-infra` is a command-line tool an operator runs on their own machine or in their own CI. It
reads the YAML in a consumer repository and creates servers, networks and DNS records, then configures
the servers over SSH. `vipengele-infra-agent` runs on each server as root: it decrypts one service's
secrets, drops to the service's user and starts it. Neither binary listens on a network, but the tool
configures the proxies, firewalls and databases that do.

This repository holds no deployment. The definitions, encrypted secrets and state it works on belong to
the consumer (ADR 0017).

## What we protect

1. `VIPENGELE_INFRA_SECRETS_KEY`, which decrypts every secret of an environment and the keys that sign
   service certificates (ADRs 0017 and 0024).
2. The deploy SSH key, which gives password-less root on every server (`internal/cloudinit/provision.sh`).
3. The offline PKI root key, `VIPENGELE_INFRA_PKI_ROOT_KEY`, which signs every intermediate (ADR 0024).
4. The cloud, DNS and storage credentials in the process environment, and the Pulumi state and its
   passphrase.
5. The release signing key, which decides what the installer and `vipengele-infra update` accept.
6. The secrets and data of each deployed service, and their isolation from one another.

## Who is trusted

- **The maintainers of this repository**, to merge and to release.
- **The operator** who runs or configures the tool, with their environment, credentials and servers.
- **The YAML in a consumer's repository, once it is merged.** It can run commands as root on the servers,
  so it is trusted as code is. In a pull request it is not.
- **First-party services on the same server** trust each other as mesh callers (ADR 0032). This does not
  extend to each other's secrets or database roles.

Trust in a party does not extend to the content of a change under review. That is untrusted whoever
wrote it.

## Untrusted input

| Input | Enters at | Before it is used |
|---|---|---|
| Requests from the internet | the ingress proxy, `internal/nginx` | TLS ends here; a path nobody declared public is a 404 at the gateway (ADR 0034) |
| `X-Forwarded-For` from a client | `internal/nginx` | the gateway recovers the client address from the ingress alone, so a forged entry is dropped (ADR 0045) |
| Calls between servers over the mesh | `internal/meshnginx` | the client certificate is verified, then the callee's `allowed_services` and paths (ADRs 0032 and 0034) |
| A pull request, a fork or an issue, here or in a consumer's repository | CI | it runs without stored secrets, as the next section says |
| Third-party software for servers and for the deploy | `internal/nginx`, `internal/postgres`, `internal/crowdsec`, `internal/otelcol`, `cmd/vipengele-infra/plugins.go` | the publisher's checksum or package-signing key, fetched over HTTPS |
| This project's own release binaries | `scripts/install.sh`, `internal/selfupdate` | the release's minisign signature, then the checksum |
| Names and content placed in a command that runs on a server | `internal/remote` | `remote.Quote` for a value, base64 through `WriteFileScriptMode` for a file |
| Names and passwords placed in SQL | `internal/pgrole` | `QuoteIdent` and `QuoteLiteral` |

## Secrets in CI

- A stored secret is available only through a GitHub environment, and only when that environment is
  protected to `main`. This has no exception for tags. The `GITHUB_TOKEN` of a job is not a stored secret.
- In a consumer's repository, an unmerged pull request runs `validate` only, which needs no credentials.
  `preview` with credentials and `deploy` run from `main` only.
- A release is the merge of a toleo release pull request into `main` (ADR 0046). Nothing is released from
  a hand-made tag.

## What a deployed server exposes

| Reachable from | What | Check in front |
|---|---|---|
| the internet | SSH on 22, on every server (`providers/hetzner/compute.go`) | key authentication |
| the internet | 80, 443 and the route ports of an ingress, and any port in `compute.firewall.inbound` | the service's own authentication; the gateway forwards a caller's token without checking it (ADR 0032) |
| the internet | the health port, plain HTTP | exact host name and declared paths only (ADR 0034) |
| the internet, global scope only | the mesh gateway | mutual TLS (ADR 0032) |
| the private network | mesh proxies, exposed ports, cross-server backends, PostgreSQL | the firewall admits the network's own range only; PostgreSQL also asks for a password (`internal/postgres/config.go`) |

An API gateway is never public: an ingress fronts it (ADR 0045). A port in `exposed_ports` is never
opened to the internet (rule `exposed-ports-are-private-only`).

## Logs, errors and output

- May be logged: opaque internal IDs, and request or user objects once redacted. IP addresses may appear
  in server logs and audit records.
- Never logged: credentials, session and reset tokens, and contact details, email addresses included.
- A method that takes an ID as input assumes it is opaque, so the ID is safe to log. Passing an email
  address, a name or another contact detail as an ID is the caller's error.
- An error from `url.Parse` is never printed or wrapped as it arrived: it repeats the URL, password
  included (rule `redact-url-parse-errors`).
- A secret value handed to Pulumi is wrapped in `pulumi.ToSecret`, so it is encrypted in state and masked
  in output. A trigger that detects a changed secret goes through `safeTrigger` in `program/program.go`,
  which keeps its hash and never the value.
- A service's secrets reach a server as ciphertext and are decrypted only into the service's environment,
  or into files held in memory (ADR 0035). They must never reach the disk in the clear, the journal or
  an argument list (ADR 0010).

## Mechanisms to reuse

- **Secrets in git**: `internal/secretstore`. Secrets the tool itself consumes go in its reserved
  namespace, never under a service.
- **Secrets to a server**: `internal/hostsecrets`, encrypted to that server's own SSH host key and
  scoped to one service. The mesh proxy's certificate file is the one that covers a whole server
  (ADR 0035).
- **Certificates**: `internal/meshcert` is the only place that decrypts an intermediate key and signs.
- **Database access**: a `grants:` entry, which makes a role for that service alone. The owner's
  credential is never published (ADR 0025).
- **Root key custody**: every step that starts or finishes a root rotation proves it holds the offline
  key (rule `cold-root-custody-gates-begin-and-finalize`).
- **Privilege drop**: `internal/agent/exec.go`, which refuses to start a service as root.

## Accepted risks

| Risk | Why it is accepted | Holds as long as |
|---|---|---|
| A process on a server can call the mesh as another service on it, because the caller is identified by a loopback port | the services are first-party, few, and trust each other (ADR 0032) | services sharing a server trust each other, and the gateway shares one only with services of equal trust |
| Anyone who can commit to a consumer repository can replace a secret, though not read one | encrypting needs only the public key (ADR 0017) | changes to the store are reviewed before they merge |
| The credentials of the tool's own helpers (metrics export, database monitoring, backup upload) sit unencrypted on the servers that use them | they start without the agent, and the server has no hardware to protect a key (ADRs 0031, 0036 and 0037) | each file is `0600`, owned by the one user that reads it, and its credential serves that helper only |
| Nothing records who read a secret | there is no central store to record it (ADR 0035) | the deployment is self-hosted with one tenant |
| A changed binary on a server is detected, not prevented | the deploy user needs root (ADR 0041) | the check is described as evidence of drift, never as protection from an attacker |
| Traffic between servers in a private network can be unencrypted: a proxy to a service or to the API gateway, and PostgreSQL connections | every service on the network is first-party | the network belongs to one environment, and those ports are closed to the internet |
| Third-party software relies on a checksum or key its publisher serves over HTTPS | the publisher is already trusted to write it | it covers third-party software only, never this project's own binaries |
| CI runs the owner's own tools, such as `gt` and `toleo`, at moving versions | their owner is this repository's owner | every third-party action or download is pinned |
| Dependabot's minor and patch updates merge without being read | the waiting period gives a bad release time to surface | the waiting period and passing checks stay, and a person merges a major version |
| Once added, a dependency is trusted in every job, its install scripts included, even where a job publishes or signs | adding a dependency means vetting it | it was vetted when it was added |

## Out of scope

- Hiding a server's own secrets from someone who is root on it. Nothing on the server can (ADR 0017).
  Reaching another server's secrets from there is in scope.

## Judging a finding

1. Does the attacker it needs already hold a trusted position above, without going through a change
   under review? Then it is a correctness bug at most, not a vulnerability.
2. Does untrusted input reach something it can harm, without the handling stated above? Then it is a
   vulnerability.
3. Is its whole harm an accepted risk, under the stated condition? Then it is settled.
4. Is it not covered here? Say so, and judge it on its own.

# Threat model

Read this before writing, reviewing or triaging code that touches access, secrets, personal data,
logging, untrusted input or network exposure. To report a vulnerability, see
[SECURITY.md](../SECURITY.md).

Paths under `internal/` and `cmd/` are in `source/infra/`. ADRs are in
[adr/](adr/), and the repository's written rules are in `.agentic-toolkit/definitions/rules/`.

## What this is and where it runs

`vpg-infra` is a command-line tool a user runs on their own machine or in their own CI. It creates and
checks manifests (ADR 0048), manages their vaults, reports its version, prints shell completion and
replaces itself with a release of this repository. It listens on no network and connects to no cluster.
`scripts/install.sh` and `action.yml` install it.

`internal/namespaces` renders the objects that keep the namespaces of a k3s cluster apart. No command
applies them. [The cluster](#the-cluster) says what a cluster holding them refuses.

## What we protect

1. The release signing key, which decides what the installer and `vpg-infra update` accept.
2. The machine or CI job that installs and runs the binary.
3. The private key of each vault, an age key that decrypts every value of one namespace.
4. The secret values themselves.
5. Each declared namespace of a cluster, and the cluster's nodes, from what runs in or is written to another
   namespace.

## Who is trusted

- **The maintainers of this repository**, to merge and to release.
- **The user** who runs the tool, with their environment, credentials and machine.
- **The owner of an infra manifest**, within the namespaces the cloud manifest declares for it and no
  further (ADR 0048).
- **The administrators of a cluster**, and root on its nodes, with everything on it.

Trust in a party does not extend to the content of a change under review. That is untrusted whoever
wrote it.

## Untrusted input

| Input | Enters at | Before it is used |
|---|---|---|
| This project's own release binaries | `scripts/install.sh`, `internal/selfupdate` | the release's minisign signature, then the checksum |
| A pull request, a fork or an issue | CI | it runs without stored secrets, as the next section says |
| A manifest and the files it includes | `internal/manifest`, `internal/resource`, `internal/validate`, the `secret` commands | as the next section says |
| The minisign download | `action.yml`, `.github/workflows/toleo-ship.yml` | a SHA-256 pinned in this repository |
| The pods and objects of a declared namespace | the Kubernetes API server and the cluster's network | as [The cluster](#the-cluster) says |

## Untrusted manifests

A consumer runs `vpg-infra validate` on pull requests, so every file of a manifest is treated as written by
an attacker.

- Only files inside the entry file's folder are read, through `os.Root`, so neither a path nor a symlink
  leaves it. Only regular files are opened.
- Nothing is executed, no `env:` or `vault:` value is resolved, and no network connection or key is needed.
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

## The cluster

For a cloud manifest, `internal/namespaces` renders `global`, `vpg-infra` and each declared namespace. A
cluster that holds these objects, and has what the [architecture](ARCHITECTURE.md#what-the-cluster-must-have)
lists, refuses the following. The admission policies check every caller, administrators included, with these
exceptions: they check the service accounts of `kube-system` for the priority class only, and do not check
cert-manager's for TLS secrets or other kinds. The network refusals start only once k3s has applied a pod's
network policies, shortly after the pod starts.

In a declared namespace:

- **Pods**: one that does not meet the Pod Security `restricted` level, or names a priority class, and one with a pod affinity
  or anti-affinity term that sets `namespaces` or `namespaceSelector`, which could keep another namespace's pods
  from being scheduled.
- **Quota**: more than the namespace's `memory` and `cpu` in limits, 20Gi of ephemeral storage in limits, more
  objects of a kind than the quota counts, or any volume claim. A container without limits gets default ones,
  and a container's limits cannot be zero: each container asks for at least 1Mi of memory, 1m of CPU and 1Mi
  of ephemeral storage.
- **Services**: any type but `ClusterIP`, `externalIPs` and `externalName`.
- **Routes**: an `IngressRoute` on an entry point other than `websecure`, without a TLS secret, for a host
  that is neither a listed domain nor one label under `<namespace>.<base domain>`, to a Service of another
  namespace, or without a `ratelimit-*` Middleware. A Middleware is a rate limit within the namespace's
  maximum and nothing else.
- **Certificates**: one for a host that is not the namespace's or from an issuer other than the ClusterIssuer
  `letsencrypt`, and a `tls.crt` in a Secret written by anyone but cert-manager.
- **Endpoints and other kinds**: `Endpoints` and `EndpointSlices` written by hand, and the other Traefik,
  Ingress, Gateway API and cert-manager kinds that could claim a host or change the proxy. A Linkerd
  `ServiceProfile`, and a `policy.linkerd.io` `HTTPRoute` with a parent that is not a `Server` of the
  namespace: either could send a Service's traffic to a Service of another namespace. An allowed `HTTPRoute`
  sets only `parentRefs` and `rules`.
- **Network, in**: everything but its own pods, Traefik and Linkerd.
- **Network, out**: everything but DNS, its own pods, Linkerd, the database servers it lists on port 5432, and
  public addresses other than those of the nodes and their pod ranges.

In `global`, a pod must meet the `restricted` level, and is reached only by CloudNativePG and, for a database
server on port 5432, by the namespaces that list it.

What this does not cover. These are known gaps, not accepted risks: a finding about one is judged on its own
unless [Accepted risks](#accepted-risks) lists it.

- k3s applies a pod's network policies only after the pod has started, and until then its traffic is
  unrestricted. A connection opened in that time stays open. The node firewall rule the
  [architecture](ARCHITECTURE.md#what-the-cluster-must-have) requires keeps a new pod from the cloud metadata
  service, the processes of the nodes and private addresses outside the cluster's own pod and service ranges.
  It cannot tell pods apart, so a new pod also reaches every address the rule excepts for a system pod, and the
  pods that have no ingress policy of their own, such as those of Traefik, cert-manager, CloudNativePG and
  `kube-system`.
- k3s always admits pod traffic to the processes of a node on ports 30000 to 32767.
- Only the addresses and pod ranges that nodes report are closed. A node added to the cluster is open to the
  pods until the cloud manifest is deployed with it, and so is a public pod range that no node holds in
  `spec.podCIDRs`.
- The admission policies and the Pod Security level check writes. An object already there stays after its
  domain is removed or a maximum is lowered.
- Two namespaces that list the same domain can both route it.
- No pod of `global` reaches another one there, so a database replica could not reach its primary. What the
  pods of `global` reach is not limited.
- `vpg-infra` has no network policy.
- The admission policies do not check NetworkPolicies, quotas, LimitRanges, the Namespace object, the
  `status` of an object or k3s `HelmChart` objects. The role that deploys into a namespace must not be able to
  write any of them: one more NetworkPolicy opens the network, the admission policies and the Pod Security
  level read the labels and annotations of the Namespace, the status of a Service can claim an address, and
  k3s installs a `HelmChart` with rights of its own. The role must not create a kind the quota does not count
  either: nothing else limits how many of its objects a namespace puts in the datastore all namespaces share.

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
| CI runs the owner's own tools, such as `gt` and `toleo`, at moving versions | their owner is this repository's owner | every third-party action or download is pinned |
| Dependabot's minor and patch updates merge without being read | the waiting period gives a bad release time to surface | the waiting period and passing checks stay, and a person merges a major version |
| Once added, a dependency is trusted in every job, its install scripts included, even where a job publishes or signs | adding a dependency means vetting it | it was vetted when it was added |
| Anyone who may deploy into one declared namespace can use up the limit Let's Encrypt sets on new certificates for the whole base domain, and other namespaces then get none for a new host until it refills | namespaces order their own certificates; closing it needs certificates issued by the cloud manifest | every repository that may deploy into a namespace belongs to the cluster's owner |

## Judging a finding

1. Does the attacker it needs already hold a trusted position above, without going through a change
   under review? Then it is a correctness bug at most, not a vulnerability. A trusted position counts only
   within its stated scope: the owner of an infra manifest is untrusted for anything outside the namespaces
   declared for it.
2. Does untrusted input reach something it can harm, without the handling stated above? Then it is a
   vulnerability.
3. Is its whole harm an accepted risk, under the stated condition? Then it is settled.
4. Is it not covered here? Say so, and judge it on its own.

---
status: accepted
date: 2027-01-02
issue: "#447"
---

# CI logs in without a stored key, and the cluster enforces the limits

Several private repositories deploy to one cluster. On private repositories of
the GitHub Free plan there are no protected environments, so any pushed branch
can read every stored secret. Nothing that gives access is therefore stored in
GitHub.

Each run makes an SSH key pair in memory and gets a GitHub OIDC token bound to
it. `vpg-infra-sshd`, a program of its own on each node, checks the token and
opens a tunnel to the Kubernetes API. The API checks a GitHub token itself and
names the caller after the repository and what started the run: a push to `main`
may deploy, a `pull_request_target` run may preview, and nothing else gets in.

The rule for both is that the run's ref is `refs/heads/main` and the numeric id of
its owner is listed. A preview needs the ref too: a pull request against another
branch otherwise runs that branch's workflow. `push` and `workflow_dispatch`
deploy. A login to the node is answered with
`command="/bin/false",restrict,port-forwarding,permitopen="127.0.0.1:6443"`, so it
can forward to the Kubernetes API and do nothing else.

`vpg-infra` runs on the caller's side, in CI or on the owner's machine. Because
the caller's code cannot be what limits it, the cluster does: each repository is
granted rights in its own namespaces only, quotas bound memory and CPU, and
admission policies refuse what a namespace is not allowed, including privileged
pods and access to the node. A preview caller may send only dry runs and reads no
secret. Vault keys are cluster secrets that only the owning repository's caller
reads.

The cluster records the version of `vpg-infra` that last applied each manifest
and refuses an older one.

## Considered options

- **A deploy key in GitHub for each manifest.** Rejected: a pushed branch can
  read it.
- **Run the engine on the node.** Rejected: every node and cluster would need
  each new version installed, and infra's code, not the cluster, would be the
  only thing holding one repository back from another.
- **Refuse any version behind the latest release.** Rejected: every release
  would stop every pinned pipeline.

## Consequences

- Write access to a repository's `main` is the right to deploy what it owns.
- A rule that is missing in the cluster allows what it should forbid, so each
  forbidden action needs a test against a real cluster.
- `vpg-infra-sshd` reads input from anyone who can reach the node before they
  are authenticated.
- The token claims of a `pull_request_target` run, k3s accepting GitHub's tokens
  and the login itself are untested; they are proven before anything is built on
  them.
- This supersedes the part of ADR 0048 that speaks of a deploy key.

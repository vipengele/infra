# vpg-infra

A Go command-line tool, built from the module at `source/infra` and published as the `vpg-infra` binary.

The glossary of the module's packages (secret store, references, grants, path globs) is
[source/infra/internal/CONTEXT.md](./source/infra/internal/CONTEXT.md). This file holds the terms needed
to read the repository's layout and the rest of the documentation.

## Language

**Release**:
A published version of the tool, cut by toleo from the module at `source/infra`, with the binaries
attached and a signed `checksums.txt`.
_Avoid_: deployment

**Installer**:
`scripts/install.sh`, which every release carries. It verifies a release and installs its binary.

**Install action**:
`action.yml`, the GitHub action that installs the binary in a consumer's CI.
_Avoid_: pipeline (the consumer owns the workflow)

## Language on k3s

These terms describe deployment on k3s ([ADR 0047](./docs/adr/0047-k3s-is-the-runtime-of-the-next-major-version.md), [ADR 0048](./docs/adr/0048-resources-belong-to-namespaces-owned-by-one-manifest.md), [ADR 0049](./docs/adr/0049-keyless-access-and-limits-enforced-by-the-cluster.md)). Where one shares a word with a term above, the one here is meant for k3s.

**Manifest**:
A set of **Resource**s, listed by one entry file and deployed together. It carries a generated id that stays with it wherever its files are kept.
_Avoid_: stack, project, repository (a repository may hold it, but is not it)

**Resource**:
One YAML document of a **Manifest**, of one kind: cluster, namespace, postgres, database, service or vault.

**Entry file**:
The file, `vpg-infra.yaml` by default, that holds a **Manifest**'s id and lists the files of its **Resource**s.
_Avoid_: index, root file

**Cloud manifest**:
The **Manifest** that declares the **Cluster**, its **Namespace**s, its **Shared service**s and their **Vault**.
_Avoid_: configuration repository, root config

**Infra manifest**:
A **Manifest** that declares the services, databases and **Vault**s of one or more **Namespace**s.
_Avoid_: project manifest

**Cluster**:
The k3s cluster that a **Cloud manifest** describes.
_Avoid_: server, environment

**Deploy**:
Making the **Cluster** match a **Manifest**: applying its objects and removing those it no longer holds.
_Avoid_: release

**Protected**:
Kept by a **Deploy** even when it has left the **Manifest**, until a **Deploy** has applied `protect: false`.

**Namespace**:
A closed place on the **Cluster** with its own limits. The **Cloud manifest** declares it and names the one **Manifest** that may put resources in it and that manifest's repository; one **Manifest** may hold several.
_Avoid_: project, container

**Deploy repository**:
The one repository a **Namespace** names as allowed to put its **Manifest**'s resources there.
_Avoid_: project repository

**Release repository**:
A repository a **Namespace** lists as allowed to change the images of its services, and nothing else.
_Avoid_: code repository

**Global namespace**:
The built-in **Namespace** named `global`, owned by the **Cloud manifest**, where **Shared service**s live.
_Avoid_: shared namespace

**Shared service**:
A resource in the **Global namespace** that other **Namespace**s may be allowed to use, such as a PostgreSQL server.
_Avoid_: global service, core service

**Vault**:
The encrypted secrets of one **Namespace**. A service receives only the entries it names.
_Avoid_: secret store, per-service secrets

**Recipient**:
The age public key a **Vault**'s secrets are encrypted to. The matching private key is the **Vault key**.

**Vault key**:
The private age key of one **Vault**, kept by a person and on the **Cluster**, and out of the **Manifest** and GitHub.
_Avoid_: master key

**Public path**:
A path of a service open to the internet.

**Internal path**:
A path of a service open only to the services it names, its allowed services.

**Caller**:
Who the **Cluster** sees when a run connects: a repository, and whether it may deploy or only preview.
_Avoid_: deploy key, user

**Resource reference**:
A resource named as `<namespace>/<kind>/<name>`.
_Avoid_: bare name

## Example dialogue

> **Dev:** I changed the names of the release assets. What breaks?
> **Domain expert:** The **Installer** and `vpg-infra update` both select assets by name from the same
> configuration, so change it there and regenerate the script. The **Install action** runs the
> **Installer**, so it follows.

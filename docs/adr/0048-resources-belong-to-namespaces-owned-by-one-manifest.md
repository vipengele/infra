---
status: accepted
date: 2027-01-01
issue: "#446"
---

# Resources belong to namespaces, and each namespace is owned by one manifest

Version 7 reads YAML resources, not a folder layout. An entry file of
`kind: manifest` carries a generated id and includes the files that make up the
manifest; file names and locations mean nothing. Every resource states its
namespace and is referred to as `<namespace>/<kind>/<name>`. The cloud manifest
declares each namespace with its limits and the id of the one manifest that may
deploy into it. One manifest may own several namespaces.

Beside that id, the cloud manifest names the GitHub repository the manifest
deploys from, and a repository serves one manifest id. A caller's deploy group
is derived from its repository alone, so two manifests in one repository would
share one deploy identity.

Without a stored state, the cluster is the record of what was deployed: every
object carries the id of the manifest that created it, and a deploy removes the
objects of its manifest that the files no longer hold. Databases and database
servers are the exception. They are protected until a deploy has applied
`protect: false`, and only then does removing them from the files delete them.

The tool is `vpg-infra`, and it reads no version 6 files. Secrets are encrypted
in a vault per namespace, and a service receives only the entries it names.

Version 6 code is removed before version 7 is built, which replaces the
piece-by-piece order of ADR 0047. The vault per namespace supersedes ADR 0040.

## Considered options

- **Own a namespace by repository instead of by manifest id.** Rejected: moving
  the files would lose ownership. The id decides ownership and travels with them.
- **Let the first deploy claim a namespace.** Rejected: any deploy key could
  claim a name nobody has used yet, and limits would have nowhere to live.
- **A folder per resource and a fixed layout.** Rejected: where a file sits
  should not change what it declares.
- **Read every YAML file in a folder, with no entry file.** Rejected: an entry
  file says what is meant to be deployed. The cost is that a forgotten include
  removes resources, which `preview` has to show.
- **Secrets per service, as in ADR 0040.** Rejected: a value two services need
  is then stored twice. A service still receives only what it names.

## Consequences

- Moving a namespace to another manifest is a change in the cloud manifest.
- Moving a manifest to another repository needs a change in the cloud manifest.
- One repository cannot hold two infra manifests.
- Two copies of one manifest with the same id and the same deploy key look like
  one manifest to the cluster.
- Anyone with administrator rights on the cluster, or root on its node, can read
  every secret. Encryption at rest protects a copy of the datastore only.

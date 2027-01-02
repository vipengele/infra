---
status: accepted
date: 2027-01-02
issue: "#448"
---

# A namespace names its repositories, and its limits are a hard ceiling

A namespace in the cloud manifest names the one repository that may deploy into
it and lists the repositories that may release into it. A release repository
changes only the images of the namespace's services. Only the cloud manifest can
widen who gets in. The manifest id still says which objects belong to which
manifest (ADR 0048); the repository says who may send them (ADR 0049).

The memory and CPU of a namespace bound everything that runs in it, the mesh
sidecars and the extra copy a release starts included.

## Considered options

- **A service names its release repository.** Rejected: the project's own
  repository would hand out access.
- **Limits that cover the services' own total, with room added on top.**
  Rejected: a namespace would use more than its file says, and the node's worst
  case could not be read from the files.

## Consequences

- A release repository runs code of its choice with a service's secrets.
- A namespace is sized with room to release; a set of services that leaves none
  is refused before it is applied.

---
status: accepted
date: 2027-01-01
issue: "#437"
---

# k3s is the runtime of the next major version

The next major version of vipengele-infra runs every service as a container on
k3s, a small Kubernetes distribution, and translates its own manifests into
Kubernetes objects. Version 6 runs services as systemd units and builds its own
proxy, mesh and on-server agent around them. That fits one product on a few
servers. It does not fit several projects that share servers and must not reach
each other, which needs closed spaces, limits for each project, and deploys
without downtime. Kubernetes has all three.

Version 6 is unchanged by this decision, and so are the ADRs that describe it.
The new version supersedes them one by one as it replaces what they describe.

## What runs beside k3s

- **Traefik** is the web entry point, in a namespace of its own and in the mesh.
  k3s's bundled copy is turned off, because Linkerd skips `kube-system`.
- **cert-manager** gets the Let's Encrypt certificates.
- **Linkerd**, its open source edge release at a fixed version, authenticates
  calls between services and enforces the allowed services and declared paths.
- **CloudNativePG** with its Barman Cloud plugin runs PostgreSQL and backs it up
  to R2.

## What was measured

One server with 8 cores and 16 GB of memory was set up by hand on 1 January 2027
(#437), with k3s 1.36.8, Traefik 3.8.3, cert-manager 1.22.0, Linkerd
edge-26.12.5, CloudNativePG 1.31.0, its plugin 0.16.0 and PostgreSQL 18.7. The
database was nearly empty and nothing was under load.

| Check | Result |
|---|---|
| Backup and restore | A server built only from R2 had the row written before the full backup and the one written after it, 50 seconds after the start |
| Calls between services | Only the allowed service got through, and only on its declared path. Another service, another project and a pod outside the mesh were refused, also straight to the pod |
| Memory | 0.6 GB before k3s, 2.1 GB with everything except PostgreSQL, 2.6 GB at the peak with two PostgreSQL servers |
| Reboot | Everything came back without help |
| Deploy | 10 deploys under traffic without a failed request in 11,402. With a broken version, the old one kept answering |
| Restricted key | An SSH key could run one command and nothing else |

Linkerd uses about 116 MiB, plus 11 to 13 MiB for each pod in the mesh. An idle
PostgreSQL server uses about 80 MiB, and the backup helper beside it up to
145 MiB during a backup.

## Considered options

- **Docker on the server.** Rejected: closed projects, limits for a whole
  project, deploys without downtime and services on several nodes would all be
  ours to build and maintain.
- **k3s without a mesh.** Rejected: its network rules see where a call comes
  from, but not which service makes it or which path it asks for, so it would be
  weaker than the mesh of ADR 0032 and ADR 0034.

## Consequences

- k3s and the parts beside it have to be upgraded regularly, and a fault is
  harder to trace than with a systemd unit.
- One node is a single point of failure. Surviving its loss takes three
  controlling nodes.
- Linkerd's open source project publishes no stable releases, so the edge
  version is fixed and each update has to be tested.

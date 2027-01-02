---
about: "forced-command SSH keys, a Linux user per key and namespace closing were tried only by hand in #437; no ADR or code covers the forced-command keys or server-side apply"
saw:
  - docs/adr/0047-k3s-is-the-runtime-of-the-next-major-version.md
  - docs/adr/0048-resources-belong-to-namespaces-owned-by-one-manifest.md
  - docs/THREAT_MODEL.md
---

- Issue #437 results: a restricted SSH key ran one command only (shell, other commands, file copies,
  port forwarding refused); each project's key needs its own Linux user; Linkerd rules cover only
  meshed pods, so each namespace also needs a network rule; health checks need their own open route.
- `source/infra/internal/namespaces` renders each namespace's NetworkPolicy, ResourceQuota and LimitRange;
  `grep -rniE 'forced.command|server.side' docs/adr source` finds nothing about the SSH keys.
- Issue #455 decisions: infra does not set up servers, CI deploys over SSH, tests run on a k3s
  cluster that exists only for the CI run. ADR 0048 rejects locking a namespace to a repository and
  first-deploy claiming.

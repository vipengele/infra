---
about: "no SSH, retry, S3 or output-streaming code survives the removal of version 6; it is readable only from 59ae719~1"
saw:
  - source/infra/go.mod
---

- go.mod has no SSH, S3 or Kubernetes dependency.
- `git show 59ae719~1:<path>` under source/infra: internal/remote/remote.go (shell quoting, atomic remote
  write, built on pulumi-command), cmd/vipengele-infra/sshpush.go (exec of `ssh`, stdin streaming),
  internal/r2/r2.go (R2 client, checksum settings R2 needs), internal/dbbackup/ (pg_dump/restore scripts),
  internal/output/ (Pulumi event printer).

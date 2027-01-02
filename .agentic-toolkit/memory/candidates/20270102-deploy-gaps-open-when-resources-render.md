---
about: "gaps in deploy's checkout checks are harmless only while the cloud manifest renders two fixed namespaces"
saw:
  - source/infra/cmd/vpg-infra/git.go
  - source/infra/cmd/vpg-infra/deploy.go
  - source/infra/internal/namespaces/namespaces.go
---

- `commitTime` (git.go) relies on `git status`, which reports nothing for skip-worktree (sparse checkout)
  or assume-unchanged entries.
- deploy.go loads the manifest before `commitTime` reads HEAD, so a checkout that moves in between records
  one commit's time with another's content.
- Neither changes the cluster while `namespaces.Render` renders only `global` and `vpg-infra`. Once a
  component renders declared resources, both can remove or misapply objects.

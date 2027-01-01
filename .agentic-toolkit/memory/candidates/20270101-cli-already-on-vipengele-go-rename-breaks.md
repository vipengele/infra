---
about: "the CLI's identity name derives the release asset names, so a binary installed under another name cannot self-update across a rename"
saw:
  - source/infra/internal/selfupdate/selfupdate.go
  - source/infra/.goreleaser.yml
  - action.yml
---

- Release asset names derive from `Identity().Name` (selfupdate.go, `AssetTemplate`
  `{name}_{version}_{os}_{arch}`), so a `vipengele-infra` install finds no asset in a release that
  publishes only `vpg-infra`.
- action.yml fetches install.sh from `releases/latest`, so the action and the latest release have to
  name the same binary.

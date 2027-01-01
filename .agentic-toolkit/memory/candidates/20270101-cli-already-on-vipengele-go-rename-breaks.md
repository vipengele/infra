---
about: "infra already builds its CLI on vipengele/go cli/core, cli/spec and update; renaming the binary strands installed v6 self-update and the v6 action"
saw:
  - source/infra/go.mod
  - source/infra/cmd/vipengele-infra/app.go
  - source/infra/internal/selfupdate/selfupdate.go
  - source/infra/.goreleaser.yml
  - action.yml
---

- go.mod pins cli/core v0.4.0, cli/spec v0.3.1, update v0.2.1; app.go:59-74 builds the App from them.
  Config (cmd/vipengele-infra/config.go), logging, and output (internal/output) are infra's own.
- Release asset names derive from Identity.Name (selfupdate.go `{name}_{version}_{os}_{arch}`), so an
  installed vipengele-infra cannot update to a release that publishes only another name.
- action.yml:155 fetches install.sh from releases/latest and action.yml:161 runs `vipengele-infra`, so a
  renamed latest release breaks users of `vipengele/infra@v6` who do not pin `version`.
- update/goreleaser.Render of vipengele/go emits one build; infra ships the CLI and the agent and is
  released by toleo (ADR-0046), not by vipengele/go's release-tool.yml.

# vipengele-infra — agent guide

vipengele-infra is a Go toolchain that turns declarative infrastructure definitions into real deployments
via Pulumi and GitHub Actions. This repository builds two statically-linked binaries: the `vipengele-infra`
CLI and the `vipengele-infra-agent` on-host runtime agent (every service's systemd ExecStart). It builds no
Pulumi provider plugins of its own — the standard published plugins a project needs are fetched by
`vipengele-infra plugins install`.

## Layout

The Go module lives under `source/infra`; nothing at the repository root builds. Run the commands
below from there. `action.yml`, `scripts/`, `docs/` and `website/` stay at the root.

## Commands

```sh
cd source/infra
go build ./...                 # build all binaries
go test -race ./...            # run tests (race detector on, as CI does)
golangci-lint run ./...        # lint — must be clean before a PR
go run ./cmd/vipengele-infra           # run the CLI locally

# Release build dry-run (produces dist/ — two binaries × os/arch):
go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean
```
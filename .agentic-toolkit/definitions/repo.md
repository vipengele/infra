# vpg-infra — agent guide

This repository builds one statically-linked binary, `vpg-infra`, a command-line tool whose commands are
`init`, `validate`, `secret`, `deploy`, `vault`, `version`, `update` and `completion`. It creates and checks
manifests, the YAML files that declare a k3s cluster and what runs on it, manages their vaults and deploys
the cloud manifest. Only `deploy` and `vault key set` connect to a cluster, over SSH.

## Layout

The Go module lives under `source/infra`; nothing at the repository root builds. Run the commands
below from there. `action.yml`, `scripts/`, `docs/` and `website/` stay at the root.
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) maps the module's packages, schemas and examples.

## Commands

```sh
cd source/infra
go build ./...                 # build
go test -race ./...            # run tests (race detector on, as CI does)
golangci-lint run ./...        # lint — must be clean before a PR
go run ./cmd/vpg-infra         # run the CLI locally

# Release build dry-run (produces dist/):
go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean
```

Tests with the build tag `k3s` need a cluster, and the commands above leave them out. They are skipped
unless `VPG_INFRA_TEST_KUBECONFIG` is set. `internal/k3stest/cluster.sh` installs the cluster, as root,
on a throwaway Linux amd64 machine only:

```sh
sudo internal/k3stest/cluster.sh
VPG_INFRA_TEST_KUBECONFIG=/etc/rancher/k3s/k3s.yaml go test -tags k3s ./...
```

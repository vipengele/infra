# A change to user-facing behaviour must update the public docs

A change to what a user types or observes must update the user documentation in the
**same** pull request. That covers:

- adding, removing or renaming a `vpg-infra` command or flag;
- a `VPG_INFRA_*` environment variable, or a default;
- what the installer or `vpg-infra update` does, verifies or refuses;
- an input of the install action, or what the action needs from a runner;
- the platforms a release is built for.

## Applies to

`source/infra/cmd/vpg-infra`, `source/infra/internal/selfupdate`, `scripts/install.sh`,
`action.yml` and `source/infra/.goreleaser.yml`. The pages are
`website/docs/getting-started/intro.md`, `website/docs/getting-started/installation.md`
and `README.md`.

The agent-facing documents (`AGENTS.md`, `.agentic-toolkit/definitions/`,
`source/infra/internal/CONTEXT.md`) serve a different reader and are **not** a
substitute.

## Why

The website and the README are what a user reads. A command or variable that ships
without them is undiscoverable, and the build and tests pass all the same.

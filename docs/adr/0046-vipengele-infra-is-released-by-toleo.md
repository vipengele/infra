---
status: accepted
date: 2026-12-14
issue: "TBD"
---

# vipengele-infra is released by toleo

vipengele-infra is released by toleo, the release tool the other vipengele
repositories use, instead of a hand-pushed tag that started a goreleaser
workflow and a hand-moved floating major tag. `.toleo.yaml` declares one
`language: go` module at `source/infra`, with bare `vX.Y.Z` tags,
`float_major: true` and `distribution: assets`. A release is the merge of the
release pull request `toleo release` opens: the pipeline builds with goreleaser
(`--skip=publish`), attaches the files to a draft Release, signs `checksums.txt`
with minisign and makes the Release public, moving the major tag.

The Go module sits under `source/infra` so no Go file is at the repository root.
Its path is `go.vipengele.org/infra/v6`: toleo counts only the majors a module
path admits, so with the unsuffixed path it read the current version as the last
`v1` tag instead of `v6.2.1`. The suffix is text in `go.mod` and the imports,
not a directory. The commits since `v6.2.1` are breaking, so the first toleo
release is `v7.0.0`, and toleo's major migration rewrites the path to `/v7` in
that release pull request.

The release assets keep the names the previous release used
(`vipengele-infra_<v>_<os>_<arch>[.tar.gz]`, `vipengele-infra-agent_<v>_linux_<arch>`,
`checksums.txt`, `install.sh`), so `vipengele-infra deploy` still downloads the
agent from the raw archive. They gain `checksums.txt.minisig`.

## Considered options

- **Keep the tag-driven workflow.** Rejected: it is a second release mechanism no
  other repository uses, and its floating-tag step was manual and easy to skip.
- **Keep the unsuffixed module path and change toleo to count every major.**
  Rejected: it makes toleo accept a module path that Go's own rules reject at v6.

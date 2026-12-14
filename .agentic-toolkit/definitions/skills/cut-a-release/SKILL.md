---
name: cut-a-release
description: >
  Cut a new release of vipengele-infra. Trigger when the user asks to release,
  ship a version, cut or tag a release, or bump the version. toleo releases
  vipengele-infra: a release is the merge of a release pull request; nobody
  pushes a tag.
---

# cut-a-release

toleo releases vipengele-infra. `toleo release` opens a release pull request, and
merging it builds, tags, signs and publishes. **Never run `git tag` or push a
tag**, and never move the floating major tag by hand: the pipeline does both.
The pipeline is `.github/workflows/toleo.yml`; `.toleo.yaml` configures it and
`toleo repo sync` renders it.

## Steps

1. **Work in a worktree** and run `git fetch origin --tags --force`. Read
   `origin/main`, not `main`, and make the worktree current with `origin/main`:
   toleo refuses a stale base.
2. **Look at the plan.** `toleo status` shows the current version, the suggested
   next one and the bump level. A `type!:` subject or `BREAKING CHANGE` footer is
   a major bump (which also moves the module path to `/vN`: toleo rewrites it in
   the release pull request); a `feat` a minor; only fixes a patch. If the user
   named a version that disagrees, say so before overriding
   (`toleo release --bump source/infra=vX.Y.Z`).
3. **Open the release pull request** with `toleo release`. It pushes
   `toleo/release` and opens the PR with `source/infra/CHANGELOG.md` and
   `.toleo/release.yaml`. Its `release-pr` and validate jobs must pass; a PR that
   is not up to date with `main` fails toleo's tree-drift check, so update it
   rather than retrying.
4. **Merge it** (squash) only when the user says to. The merge starts
   `toleo.yml`: build runs goreleaser (`source/infra/.goreleaser.yml`), tag attaches
   the files to a draft Release, ship signs `checksums.txt` with minisign, announce
   makes the Release public and moves the major tag.
5. **After the merge**, watch the run (`gh run list --workflow toleo.yml`). A run
   that stops partway is repeated with `gh workflow run toleo.yml --ref main`,
   never fixed by retagging.

## Check afterwards

- `git fetch origin --tags --force`: the new `vX.Y.Z` tag exists and the major
  tag (`vN`) points at the same commit. Consumers pin `uses: vipengele/infra@vN`,
  so a major tag that did not move leaves them on the previous release.
- The Release is public and lists: `checksums.txt`, `checksums.txt.minisig`,
  `install.sh`, the CLI archives `vipengele-infra_<v>_{linux_amd64,linux_arm64,darwin_arm64}.tar.gz`
  and the raw binaries `vipengele-infra_<v>_{linux_amd64,linux_arm64,darwin_arm64}`
  and `vipengele-infra-agent_<v>_{linux_amd64,linux_arm64}`.
- The agent has no darwin build and ships raw only: `vipengele-infra deploy` pulls
  it from the raw archive. The CLI has no darwin_amd64.
- There are no `pulumi-resource-*` assets: `vipengele-infra plugins install` pulls
  the standard provider plugins from their own upstream releases.

## How consumers pick it up

`action.yml` defaults `version: latest` and installs from
`releases/latest/download/install.sh`, so any repository using
`uses: vipengele/infra@<major>` with no `version:` pin gets the new release on
its next run once the Release is public.

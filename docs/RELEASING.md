# Releasing `betterado` to the Terraform Registry

The provider is published as `parsoFish/betterado`. **A release is a merge to `main`.** Nobody pushes a
tag or edits a version file by hand, and nothing needs a commit after the merge.

## What makes a merge publish

The version is the first `## [` heading of `CHANGELOG.md`.

- `## [Unreleased]` on top: the merge publishes nothing.
- `## [X.Y.Z]` on top (semantic version, no date): the merge publishes `vX.Y.Z`, unless a GitHub release
  `vX.Y.Z` already exists. The date of a release is the date of its tag.

Any pull request may name a version. For a major version, also update the version constraint of the
install snippet (`README.md`, `templates/index.md.tmpl`, `examples/provider/provider.tf`, then `make docs`).

## What the release workflow does

[`release.yml`](../.github/workflows/release.yml) runs on every push to `main`, one run at a time:

1. Checks out the full history, sets up Go from `.go-version`, runs `make tools`, imports the signing key.
2. Runs `scripts/release.sh publish`, the only release logic. With no version, or an existing GitHub
   release, it says so and stops. Otherwise it creates the tag `vX.Y.Z` at the merge commit, pushes it, and
   runs [GoReleaser](../.goreleaser.yml): 13 archives, `SHA256SUMS`, its signature and the registry
   manifest, attached to the GitHub release. The release notes are the whole changelog section of the
   version, uncut. `release.sh check` fails when the section is over 100,000 characters (GitHub rejects a
   body over 125,000), so a long section is shortened in the pull request: per-type reference belongs in a
   guide under `templates/guides/`, with a link from the section.
3. The `verify` job runs only when step 2 published. It polls the Terraform Registry versions API for the
   version (up to 30 minutes), then runs `terraform init` against it in an empty folder, which downloads the
   archive and verifies its signature. This replaces a manual post-merge checklist.

## Rehearsing

- `make release-check` (also part of `make check` and PR CI): validates the top heading, that the version is
  newer than every existing `v*` tag (or an unreleased tag at an ancestor), the notes, `goreleaser check`,
  and a snapshot build of every archive. Its last line is `release-check: merging publishes vX.Y.Z` or
  `release-check: merging publishes nothing`. Without network or `gh` sign-in it checks tags only and says so.
- `RELEASE_DRY_RUN=1 scripts/release.sh publish` prints every command the publish step would run, in order,
  and runs none that writes.

## When a run fails

Re-run it from the Actions page (or `gh run rerun`). `publish` is idempotent: an existing GitHub release
ends it, a tag at the same commit is reused, so a re-run never needs a commit. If the failure was in the
repository (a broken `.goreleaser.yml`, say), merge the fix: while the version has no published release its
tag has not been consumed, so the run of the fix moves the tag from the earlier merge to the fix's commit
and publishes from there. Never delete or move a tag by hand. A run of an older commit than the tag
refuses ("not an ancestor of HEAD"): re-run the newer run. If `verify` times out, re-run only that job and
check the registry's webhook for the repository.

A cancelled run is not a failed one, and nothing goes red: GitHub keeps one waiting run per concurrency
group, so when merges land while a release run is busy, a newer waiting run cancels an older waiting one,
and a merge that named a version can lose its run. After a merge that should have published, check that the
release exists; if its run shows as cancelled, re-run that run (it checks out its own merge commit).

## A published version cannot be changed

A registry version cannot be replaced or withdrawn from the repository side. A mistake is fixed by the
next version: a pull request that fixes it and names the next patch version, saying so at the top of its
changelog section.

## One-time setup (done; kept for a new key or namespace)

1. A GPG key for signing: `gpg --full-generate-key`; export the public key (`gpg --armor --export <KEY_ID>`)
   and the private key (`gpg --armor --export-secret-keys <KEY_ID>`).
2. Repository secrets (Settings, Secrets and variables, Actions): `GPG_PRIVATE_KEY` and `PASSPHRASE`.
   Delete the exported files afterwards.
3. On <https://registry.terraform.io>: sign in with the GitHub account that owns the repository, publish the
   provider, and add the public key under the namespace's GPG keys.

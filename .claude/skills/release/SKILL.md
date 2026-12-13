---
name: release
description: Prepare a release of the provider (choose the version, write the changelog heading and upgrade notes, prove what the merge would publish) and hand it to the maintainer to merge. Use when asked to cut, prepare, rehearse or recover a release, or to check what merging a pull request would publish.
---

# release

A release is a merge to `main`, and a published registry version can be neither changed nor withdrawn.
So an agent prepares and proves; only the maintainer merges (rule 12 of `AGENTS.md`). Never create a tag or a
GitHub release, never push to `main`, never edit a version file (there is none). The full mechanics, and
the one-time signing setup, are in `docs/RELEASING.md`; do not restate them in a pull request.

## 1. Decide the version

The version is the first `## [` heading of `CHANGELOG.md`. It must be above every existing `v*` tag
(`git tag -l 'v*'`; `release-check` enforces it).

- Major: anything the schema contract refuses (a removed, renamed, retyped or newly required thing,
  `azuredevops/internal/provider/testdata/schema_breaks_allowed.txt`), or a behaviour a person must act on.
- Minor: new types, new optional attributes, a deprecation.
- Patch: fixes only. A mistake in a published version is fixed by the next patch, said at the top of its section.

## 2. Write the changelog

- Change `## [Unreleased]` to `## [X.Y.Z]`. No date: the date is the release's, and a heading with one is
  refused. Headings of older versions keep theirs. If the top heading is already a published version, a change
  that waits for the next release goes under a new `## [Unreleased]` above it, which publishes nothing.
- The section says what a person upgrading sees or must do, under `###` headings. For a major version it
  has `### Upgrading from <previous>` and the version constraint of the install snippet moves
  (`README.md`, `templates/index.md.tmpl`, `examples/provider/provider.tf`), then `make docs`; the schema
  baseline is regenerated (`add-resource`, step 4) and `schema_breaks_allowed.txt` is emptied.
- The GitHub release body is the whole section, never cut, and `scripts/release.sh check` fails (saying how
  long the section is) over 100,000 characters. Keep what a person upgrading must read in the section and
  move per-type reference to a guide in `templates/guides/`, linked from it. `scripts/release.sh notes` prints exactly what would be published.

## 3. Prove it

```bash
make check             # the whole gate; release-check is part of it
make release-check     # the last line is exactly 'release-check: merging publishes vX.Y.Z' or '... publishes nothing'
RELEASE_DRY_RUN=1 scripts/release.sh publish   # every command the merge would run, in order; none that writes
```

`release-check` also runs `goreleaser check` and a snapshot build of every archive (into `dist/`, not
published). Without network or a `gh` sign-in it falls back to the tag lookup and says so; it never needs a
token. The same job runs in pull request CI, on forks and Dependabot without secrets. A pull request meant to
publish nothing keeps `## [Unreleased]` on top, and its last line must say so.

## 4. Hand over

Open the pull request, wait for the `check` job, and tell the maintainer the last line of `release-check` and
the section's first paragraph. Stop there. The maintainer merges.

## What the merge then does, and recovery

`release.yml` runs on the push to `main`: `scripts/release.sh publish` tags the merge commit, runs GoReleaser
(13 archives, `SHA256SUMS`, its signature, the registry manifest) and publishes the GitHub release; the
`verify` job then waits for the Terraform Registry to list the version and runs `terraform init` against it.
No further commit or merge is needed.

- A failed run: the maintainer re-runs it (Actions, "Re-run", or `verify` alone). `publish` is idempotent; an
  existing tag at the same commit is reused, an existing release ends it. Never add a commit to re-run, never
  move or delete a tag by hand. A failure that needs a code fix is cured by merging the fix: with no published
  release the tag is unconsumed, so the fix's run moves it to the fix's commit. A run older than the tag refuses.
- A cancelled release run (a newer merge replaced it while it waited) goes unnoticed: after a merge meant to
  publish, check that the release exists, and re-run the cancelled run if not.
- A published version that is wrong: a pull request naming the next patch version.

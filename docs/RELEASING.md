# Releasing `betterado` to the Terraform Registry

The provider is published under `parsoFish/betterado`. **Merging a pull request
that changes `PROVIDER_VERSION.txt` publishes.** Nobody pushes a tag by hand.

## How a release happens

1. A push to `main` that touches `CHANGELOG.md` runs
   [`tag-on-changelog.yml`](../.github/workflows/tag-on-changelog.yml). It reads
   `PROVIDER_VERSION.txt` and, if the tag `v<version>` does not exist yet,
   creates it and starts `release.yml` for that tag. With an unchanged version
   it does nothing, so ordinary pull requests publish nothing.
2. [`release.yml`](../.github/workflows/release.yml) runs
   [GoReleaser](../.goreleaser.yml): 13 archives (linux, windows, darwin,
   freebsd), `SHA256SUMS`, its GPG signature and the registry manifest, attached
   to a GitHub release.
3. The Terraform Registry ingests the GitHub release within a few minutes.

A published version cannot be changed or replaced. A mistake is fixed by the
next patch version.

## The release pull request

Branch `release/<version>`, from `main`, changing only:

- `PROVIDER_VERSION.txt`: the new version.
- `CHANGELOG.md`: `## [Unreleased]` becomes `## [<version>] - <date>`, with an
  "Upgrading from <previous>" section for a major version; an empty
  `## [Unreleased]` stays on top.
- For a major version, the version constraint of the install snippet:
  `README.md`, `templates/index.md.tmpl`, `examples/provider/provider.tf`, and
  the regenerated `docs/index.md`.

Everything else the release contains is already on `main`.

## Checklist

| Step | Who | Check |
|---|---|---|
| `main` is green on its head: `test`, `go-lint`, `terrafmt`, `depscheck` | agent | `gh run list --branch main` |
| Docs match the schema, and it breaks nothing | agent | `make docs` leaves the tree unchanged; `TestFrameworkProvider_SchemaContract` passes (baseline regenerated, `schema_breaks_allowed.txt` empty except in a major) |
| The release build works | agent | `goreleaser check` and `goreleaser release --snapshot --clean --skip=sign` (builds everything into `dist/`, publishes nothing) |
| Release branch is up to date with `main` and its checks are green on that exact commit | agent | `gh pr checks <number>` |
| Read the changelog section, above all "Upgrading from" | maintainer | |
| **Merge the release pull request, with a merge commit** | **maintainer only** | |
| The tag exists and the `release` run succeeded | agent | `git ls-remote --tags origin v<version>`; `gh run list --workflow release.yml --limit 1` |
| The GitHub release has 13 archives, `SHA256SUMS`, `SHA256SUMS.sig` and `_manifest.json` | agent | `gh release view v<version>` |
| The registry lists the version with protocol `6.0` | agent | `https://registry.terraform.io/v1/providers/parsoFish/betterado/versions` |
| It installs: `terraform init` in an empty folder with `version = "<version>"` | agent | the signature is verified during `init` |
| It plans: `terraform plan` of `demo/standing/` with the registry build | maintainer, or an agent with the test credentials | no changes expected |

## When something goes wrong

- **The `release` run fails before a GitHub release exists** (signing key,
  runner): fix the cause and start `release.yml` again for the same tag
  (Actions, "Run workflow", `tag` = `v<version>`). Nothing was published.
- **The tagged code cannot be built, or the release is wrong:** do not move or
  reuse the tag. Fix on `main` by an ordinary pull request and release the next
  patch version.
- **A version is published and broken:** release a patch version that fixes it
  and say so at the top of its changelog section. A registry version cannot be
  withdrawn from the repository side.

## One-time setup (done; kept for a new key or a new namespace)

1. A GPG key for signing: `gpg --full-generate-key`, then export the public key
   (`gpg --armor --export <KEY_ID>`) and the private key
   (`gpg --armor --export-secret-keys <KEY_ID>`).
2. Repository secrets (Settings, Secrets and variables, Actions):
   `GPG_PRIVATE_KEY` (the exported private key) and `PASSPHRASE`. Delete the
   exported files afterwards.
3. On <https://registry.terraform.io>: sign in with the GitHub account that owns
   the repository, publish the provider, and add the public key under the
   namespace's GPG keys.

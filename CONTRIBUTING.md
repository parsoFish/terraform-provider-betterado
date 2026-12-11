# Contributing

`betterado` is a fork of [microsoft/terraform-provider-azuredevops](https://github.com/microsoft/terraform-provider-azuredevops),
published to the Terraform Registry as `parsoFish/betterado`. It is developed here, not upstream:
upstream's issue tracker, pipelines and release process do not apply. The licence is unchanged (`LICENSE`).

## Prerequisites

- Go (the version in `.go-version`) and Terraform (`.terraform-version`; tfenv reads it).
- `make`, `git`, `jq`, and `shellcheck` (`apt install jq shellcheck` or `brew install jq shellcheck`).
- `make tools` installs every other pinned tool (golangci-lint, gofumpt, terrafmt, tfplugindocs,
  goreleaser, lefthook, actionlint, govulncheck) into `./bin`; the makefile puts `./bin` first on
  `PATH`, so local runs and CI use the same binaries. `make help` lists every target.

## The three tiers

| Tier | Command | When |
|---|---|---|
| 1 | `make test` | While working. Offline unit tests, no network, no credentials. `PKG=./azuredevops/internal/service/git/...` narrows it. |
| 2 | `make check` | Before every push. It is exactly what pull request CI runs: `fmt-check`, `lint`, `test`, `deps-check`, `docs-check`, `examples-check`, `release-check`, `workflow-lint`, in that order, stopping at the first failure. |
| 3 | `make testacc` | Once, when the work closes. The whole live suite against a real Azure DevOps organisation. |

`make testacc` needs a dotenv file with the organisation URL (`AZDO_ORG_SERVICE_URL`), a token
(`AZDO_PERSONAL_ACCESS_TOKEN`) and whatever optional prerequisites individual tests read. It reads
`./secrets.env`, or the file named by `ACC_ENV_FILE`. That file is gitignored: never commit it, never print
it, never pass its values on a command line. The run never creates or deletes a project: tests lease
projects from a pool and the script returns them afterwards. Logs go to `acc-logs/<tag>/`. The run only
counts as evidence on a clean, committed tree. `make testacc ARGS=--plan` shows the batches without
credentials; `RUN='^TestAccProject_'` runs the matching tests only. The header of `scripts/testacc.sh`
documents every setting. A pull request that touches a resource or data source names the live tests it ran.

Test files carry a build tag so groups can be selected, for example
`//go:build (all || resource_project) && !exclude_resource_project`. Name acceptance tests `TestAcc...`,
build their configuration with the helpers in `azuredevops/internal/acceptancetests/testutils`, and give
test resources names from `testutils.GenerateResourceName()`. Mocks of the Azure DevOps client are generated
by `scripts/generate-mocks.sh`.

## Helpers

- `make fmt` fixes what `make fmt-check` reports (gofmt, gofumpt, terrafmt).
- `make docs` regenerates `docs/` from the schema, `examples/` and `templates/`. Never edit
  `docs/resources`, `docs/data-sources` or `docs/guides` by hand: edit the schema, the template, or
  `templates/guides/`. `docs-check` fails when the committed pages differ.
- `make hooks` installs the git hook (lefthook): it checks the formatting of the staged Go files on each
  commit. Skip it once with `LEFTHOOK=0 git commit ...`; CI checks everything regardless.
- `make build` builds the provider into `./bin`; `make install` runs `go install`, after which a
  `dev_overrides` entry in your Terraform CLI configuration for `parsoFish/betterado` pointing at the Go bin
  directory (`go env GOPATH`, then `bin`) uses it. `TF_LOG=DEBUG` shows the provider's requests.

## Releasing

A release is a merge. The version is the first `## [` heading of `CHANGELOG.md`: a merge to `main`
publishes it unless a GitHub release for it already exists. The release workflow tags the merge commit,
builds and signs the archives, publishes the GitHub release, and a second job confirms the Terraform
Registry serves it. `make release-check` (part of `make check`) says what a merge would publish; details
are in [docs/RELEASING.md](docs/RELEASING.md).

## Changelog

A user-visible change adds a line under `## [Unreleased]` in `CHANGELOG.md`, under the `###` heading that fits.
If the top heading is a published version (`## [3.0.0]` after its release), first add `## [Unreleased]` above it
and put the line there: a line under a published version is never released. With `## [Unreleased]` on top, a
merge publishes nothing and the line waits.
To publish, the pull request changes the top heading to `## [X.Y.Z]` (semantic version, no date: the date
is the release's). Changes with no user-visible effect (tests, CI, internal refactors) need no line.

## Commits

Conventional commits: `<type>: <description>`, with type one of `feat`, `fix`, `refactor`, `docs`, `test`,
`chore`, `perf`, `ci`. Keep a pull request to one change.

## Security and conduct

Report vulnerabilities privately, as [SECURITY.md](SECURITY.md) describes. Participation is under the
[Code of Conduct](CODE_OF_CONDUCT.md).

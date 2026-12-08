# terraform-provider-betterado

A GitHub fork of `microsoft/terraform-provider-azuredevops` that ships the
resources Microsoft never released: **classic release pipelines**
(`betterado_release_definition`, `betterado_release_folder`) via the Release
Management REST API at `vsrm.dev.azure.com`, and **task groups**
(`betterado_task_group`), on top of the full upstream ADO provider. Pure
terraform-plugin-framework provider (protocol 6, no mux). Module:
`github.com/parsoFish/terraform-provider-betterado`. Resource prefix: `betterado_`.

## Build, test, lint — exact commands

```bash
# Test ONLY the package you are changing while you work; `make test` below is the one whole-tree run.
go test -tags all -count=1 ./azuredevops/internal/service/release/...
# Compile the provider entry point to verify it builds (fast):
go build -mod=vendor .
# Auto-formatters — run before the CI gate:
make fmt          # gofmt -s -w
make terrafmt     # terrafmt fmt on HCL in tests + examples
# CI-equivalent gate (offline, no TF_ACC):
make test && golangci-lint run ./azuredevops/... && make terrafmt-check
# Live acceptance (requires creds — see below):
TF_ACC=1 go test -tags all -run TestAcc<Name> ./azuredevops/internal/acceptancetests/...
make clean-cache  # reclaim build cache when disk is tight
```

Live credentials come from `secrets.env` (gitignored):
`AZDO_ORG_SERVICE_URL`, `AZDO_PERSONAL_ACCESS_TOKEN`, `TF_ACC=1`.

## Quality gate

Every change must hold **two gates**:

1. **CI-equivalent (offline):** the command above; no `TF_ACC`, no creds. CI
   (`.github/workflows/`) runs `golint.yml` (`golangci-lint run -v ./azuredevops/...`,
   golangci-lint v2, `.golangci.yml`), `unit-test.yml` (`make test`: every unit test with `-tags all`,
   the acceptance package only vetted so it must compile), `terrafmt.yml` and `depscheck.yml`
   (`make depscheck`: `go mod tidy` + `go mod vendor` must leave `go.mod`, `go.sum`,
   `vendor/` unchanged). Lint covers the WHOLE `azuredevops` tree with NO build tags and
   NO `--new-from-rev`. Test files carry `//go:build all || <area>`, so a helper used only
   by tagged tests is reported as `unused` unless its file carries the union of its
   callers' tags (see `acceptancetests/group_helpers_test.go`).
2. **Live acceptance (TF_ACC=1):** scope to the specific `TestAcc*` name.
   Shape: apply → provider read-back → idempotency re-plan (`ExpectNonEmptyPlan: false`) → clean destroy.

**Never** run bare `go test ./...` with live creds unset — acceptance tests skip
cleanly and return ok, producing a false-pass with no live verification.

## Conventions

### Implementation pattern
- Everything is terraform-plugin-framework. No SDK v2 resource is registered:
  `azuredevops/provider.go` keeps an SDK v2 `Provider()` with empty resource maps (tests
  only); add nothing there. Four old SDK v2 files in `service/build/` are unregistered.
- Files in `azuredevops/internal/service/<area>/`: `resource_<name>_framework.go`
  (`NewXResource() resource.Resource`), `data_<name>_framework.go` or
  `datasource_<name>_framework.go`; large ones split into `_schema`, `_model`,
  `_flatten`, `_expand`, `_validators` files. Models use `tfsdk:` tags.
- `expand*` functions map model → API struct; `flatten*` map API struct → model.
  Each nested layer (stages, deploy_phases, approvals, conditions, …) gets its own pair.
  Small example: `service/release/resource_release_folder_framework.go`.
- Register the constructor in `resources()` / `dataSources()` in
  `azuredevops/internal/provider/framework_provider.go`, add a registration test next
  to `framework_provider_*_test.go`, and `examples/resources/betterado_<name>/resource.tf`.
- A REST route the vendored SDK has no client for gets a small client in
  `azuredevops/utils/sdk/<area>/` (e.g. `tagging`).
- The SDK is a fork in `third_party/azure-devops-go-api/azuredevops/v7` (`replace` in
  `go.mod`). `vendor/` holds a copy that must stay byte-identical: after editing the
  fork run `go mod vendor` and commit both.
- Acceptance tests live in `azuredevops/internal/acceptancetests/`: serve the provider with
  `ProtoV6ProviderFactories: testutils.GetProviderFactories()`, name with `testutils.GenerateResourceName()`.

### Schema shapes
| Use case | Framework type |
|---|---|
| Single nested object | `SingleNestedAttribute` |
| Ordered list of objects | `ListNestedAttribute` (e.g. release `stages`) |
| Unordered collection | `SetNestedAttribute` |
| Simple map | `MapAttribute` |

Older resources (e.g. `betterado_build_definition`) keep `ListNestedBlock`; keep a
resource's existing shape, since changing it breaks users' HCL.

### Fixture discipline
Write fixtures with **non-default** values for every field. Verify Create and
Update via read-back (idempotency re-plan). **No test run creates or deletes a
project.** `t.Cleanup` handles cleanup on the normal path; `make sweep` is the backstop.
- Project-level fixtures go in the shared project `betterado-standing-demo`
  (`SharedReleaseFixture`, `SharedFixtureProjectID`, `ResolveFixtureProjectID`); never create one.
- A test needing a project of its own declares `resource "betterado_project"` and runs
  with `AZDO_TEST_PROJECT_POOL=1`: `GetProviderFactories()` then LEASES a free project from
  the fixed range `betterado-acc-pool-01..NN` (rename under a machine-local file lock;
  see `testutils/project_pool.go`), and Delete renames it back, leaving it live. Without
  the variable the create is real; project-resource tests use `GetProviderFactoriesNoPool()`.
- A leased project is not pristine: release only renames it, so state a Terraform
  destroy does not reset survives between leases. Assert only on what the test created.
- Env: `AZDO_TEST_PROJECT_POOL` (`1`), `AZDO_TEST_PROJECT_POOL_SIZE` (default 24, max 99),
  `AZDO_TEST_PROJECT_POOL_RELEASE_TAG`, `AZDO_TEST_PROJECT_POOL_STATUS` (`1`),
  `AZDO_TEST_RUN_TAG` (1–8 lowercase alphanumerics inside generated names),
  `AZDO_TEST_SWEEP_KEEP_PROJECTS` (comma-separated real projects the sweeper never touches).
- Maintenance, run with `-run` in `acceptancetests/`: `TestAccProjectPoolRelease` (with the
  release tag set) returns a dead run's leased projects to the range;
  `TestAccProjectPoolStatus` logs the range in counts. `make sweep` returns leaked fixture
  projects to the range when `AZDO_TEST_PROJECT_POOL=1`, else deletes them; run it between runs.
- Tests that add a user, group or service principal entitlement, or need a paid access
  level, skip unless an opt-in variable is set: `AZDO_TEST_AAD_USER_EMAIL`,
  `AZDO_TEST_AAD_GROUP_ID`, `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID`,
  `AZDO_TEST_TESTPLAN_LICENCE` (Basic + Test Plans), `AZDO_TEST_ADVSEC_BILLING_OK`. Copy that `t.Skip`.

### Commit and history
- Conventional commits: `feat(scope): …`, `fix(scope): …`; commit your work; leave git history intact — **no resets**.
- Each cycle's demo is committed under `forge/history/<initiative-id>/demo/` (forge writes the
  in-PR demo there). The plan + verdict are forge-owned and central (ADR 035) — not in this repo.

### Release process
- In-cycle: draft entries under `## [Unreleased]` in `CHANGELOG.md`; run `make docs`.
- **Bumping `PROVIDER_VERSION.txt` publishes.** `tag-on-changelog.yml` runs on a push to `main`
  touching `CHANGELOG.md`, tags `v<PROVIDER_VERSION.txt>` if that tag is new and dispatches
  `release.yml` (GoReleaser). Bump it only in the release pull request; agents never tag.
- `make docs` (tfplugindocs) restores only `docs/guides/`. The five hand-kept pages
  (`git ls-files 'docs/**/betterado_*'`) are not generated, so it deletes them and does
  not restore them: `git checkout --` those paths. Never hand-edit generated pages.

## Key technical notes

- **Two API hosts:** core operations use `dev.azure.com`; release operations use
  `vsrm.dev.azure.com`. The Go SDK routes by client type (`ReleaseClient` vs
  `TaskAgentClient` on `AggregatedClient`).
- **404 in Read → treat as deleted:** `resp.State.RemoveResource(ctx)` and return.
  Never error on a 404 — it means the resource was deleted outside Terraform.
- **Stale-revision update:** a release definition update with an outdated revision returns
  HTTP 400 (`InvalidRequestException`, "old copy of the release pipeline") — not 409.
  Detect this, re-read for the current revision, and retry once.
- **Artifact `definition_reference`:** the API returns extra computed keys not in user
  config. `flattenArtifactsFramework` drops `apiComputedArtifactKeys` to prevent a perpetual diff.
- **Disk discipline:** `go build ./...` and `go vet ./...` on the whole tree
  generate multi-GB build caches. Always scope builds and tests to the package under change.

## Layout and where knowledge lives

- `azuredevops/internal/{provider,service/<area>,client,acceptancetests}`, `azuredevops/utils/sdk/<area>/`,
  `third_party/azure-devops-go-api/` (SDK fork); `testutils/` holds factories, project pool, fixtures.
- `docs/` — generated registry docs (`resources/`, `data-sources/`), hand-written `guides/`, API references,
  `gap-registry.md` (coverage per area), generated `<area>-parity.md` records. `examples/` — HCL the docs embed.
- `.forge/skills/` — reusable project-action recipes (scaffolder, API explorer, demo runner, …).
- `.forge/project.json` — forge contract: CI gate command, acceptance gate env requirements,
  release process steps. `roadmap.md` — the planning frontier.
- The project **brain** is forge-owned and central (ADR 035), at
  `brain/projects/terraform-provider-betterado/` in the forge repo. Planners encode its knowledge
  into work items — dev-loop/reviewer agents work from the WIs, not from the brain directly.

# terraform-provider-betterado

A GitHub fork of `microsoft/terraform-provider-azuredevops` whose north star is a
resource or data source for everything in Azure DevOps that can be managed
declaratively, including what Microsoft never released (classic release
pipelines, task groups). Pure terraform-plugin-framework provider (protocol 6, no
mux). Module: `github.com/parsoFish/terraform-provider-betterado`. Prefix: `betterado_`.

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
```

Live credentials come from `secrets.env` (gitignored):
`AZDO_ORG_SERVICE_URL`, `AZDO_PERSONAL_ACCESS_TOKEN`, `TF_ACC=1`. Never print or commit it.

## Quality gate

1. **CI (offline):** `unit-test.yml` (`make test`: every unit test with `-tags all`, the
   acceptance package vetted so it must compile), `golint.yml` (`golangci-lint run ./azuredevops/...`,
   whole tree, no build tags, no `--new-from-rev`), `terrafmt.yml`, `depscheck.yml` (`go mod tidy` +
   `go mod vendor` leave the tree unchanged). Test files carry `//go:build all || <area>`: a helper
   used only by tagged tests is reported `unused` unless its file carries its callers' tags.
2. **Live acceptance (`TF_ACC=1`):** scoped to the `TestAcc*` names you added or changed.
   Without credentials acceptance tests skip and report ok: that is not a pass.

## Provider rules

Eight rules. Each says what it prevents (all of it happened here) and how it is checked.
Grounded in HashiCorp's provider design principles, versioning, deprecation, sensitive
state and testing pages (`developer.hashicorp.com/terraform/plugin`).

1. **One type per object, served only once it has run.** A resource is one object a person
   declares; no second type manages or reads the same object. A type whose acceptance test has
   never run against a live organisation is not served: it is run live first, or removed.
   *Prevents:* two types for one installed extension; types built on routes nobody observed.
   *Check:* `framework_provider_removed_types_test.go`, `served_counts_test.go`; at review, name the existing type that covers the object.
2. **Schema shape is a contract.** Between major versions nothing is removed, renamed, retyped
   or newly required. Deprecate (`DeprecationMessage`) in a minor, remove in the next major. New
   schemas use nested attributes; an existing one keeps its shape. A change old state cannot
   decode ships with a state upgrader and a test from the old state.
   *Prevents:* 2.0.0 turned documented blocks into attributes and 3.0.0 had to break users again.
   *Check:* `TestFrameworkProvider_SchemaContract` (baseline in `provider/testdata/`; a failure prints the one regenerate command).
3. **The plan tells the truth.** Invalid input is rejected at plan time by a validator. Anything
   an apply changes beyond what the plan shows is a plan warning, or is not done. Bad input
   never panics: an identifier from configuration, state or an import id goes through
   `utils/validate` (`UUIDString` at plan time, `ParseUUIDAttribute` where a value is parsed);
   `uuid.MustParse` and `converter.UUID` take compile-time constants only.
   *Prevents:* permissions cleared silently by `replace`; a crash on a project name.
   *Check:* a unit test per validator and per warning.
4. **Read is the truth; no error is dropped.** Read on a 404 removes the resource from state and
   Delete on a 404 succeeds. Every error and diagnostic is returned. State is written from what
   the service answered. "Gone" is decided by one set of helpers, `utils.ResponseWasNotFound`
   (a 404, or a 400 VS800075 for a missing project, and nothing else), `ResponseWasNotFoundOrCode`
   (a type opts in a further code it has seen the service answer for a deleted object),
   `ResponseWasStatusCode`, `ResponseWasTypeKey` and `ResponseWasTransient`; they read the SDK's
   error by value and by pointer, wrapped or not. A 400 about a missing permission is an error.
   Waiting for a write to settle uses `utils/retry` (see rule 8), not a new loop.
   *Prevents:* a swallowed read error on import; a hundred private wait functions; a permission
   error treated as "gone" and the resource dropped from state.
   *Check:* `errcheck` (blank assignments included) and `nilerr` in `.golangci.yml`;
   `utils/HttpResponse_test.go` and `HttpResponse_forms_test.go` for the helpers.
5. **Secrets are marked and never read back.** An attribute that holds a credential is
   `Sensitive`; no data source returns a secret value.
   *Prevents:* a token and a kubeconfig printed in plans since 2.0.2.
   *Check:* `framework_provider_sensitive_test.go` and `framework_provider_secret_names_test.go` (every type; exceptions carry a reason).
6. **Settings that always exist are adopted and put back.** A resource over an object the service
   always has adopts it on create and, on destroy, restores the value recorded at adoption. Its
   description says both in its first sentences. The one implementation is `utils/adoption`:
   Create records the live value in private state and saves it before any step that can fail;
   Delete puts it back and reads it back. An imported resource has no record: Delete leaves the
   value and warns. A setting with no read route says so in its description.
   *Prevents:* four different destroy behaviours across the settings resources.
   *Check:* `utils/adoption` unit tests; the acceptance test's destroy check reads the prior value back.
7. **Verified means it ran.** An acceptance test applies, reads back through the API, re-plans
   empty, updates, imports with `ImportStateVerify`, and destroys. A test that cannot run skips
   naming what it needs, and the item is recorded "not live-verified", never "verified".
   *Prevents:* a pull request check that skipped 742 of 750 unit test files; resources with no import.
   *Check:* `make test`; the test's shape at review. For the records:
   `TestParityRecordsCiteOnlyTestsThatExist`, `TestParityRecordsNameOnlyServedTypes` and
   `TestParityRecordCountsAddUp` (`azuredevops/internal/provider/records_parity_test.go`).
8. **One way to do each thing.** The vendored SDK client first; a small client under
   `azuredevops/utils/sdk/<area>/` only for a route it lacks; no raw HTTP in a resource.
   - Waiting: `azuredevops/internal/utils/retry` is the only wait, poll or settle (`Until`,
     `UntilValue`, `UntilDiff`, `UntilGone`, `UntilState`, `UntilAgree`, `Retry`, `Once`; a typed
     `TimeoutError` names what was waited for). A bound longer than its 60 s default is a named
     constant, pinned by `TestConvertedWaitsKeepTheirOldBounds`; a wait never shortens one.
     No `time.Sleep` or `time.After` loop, no `StateChangeConf`.
   - Request context: every API call uses the context of the Create, Read, Update, Delete or data
     source call it serves. The client holds no context; cleanup after a failed create uses
     `utils.CleanupContext` (not cancelled, 30 s bound).
   - Organisation URL: `utils/orgurl` is the only parser (`https://dev.azure.com/<org>` and
     `https://<org>.visualstudio.com`, and the sub-hosts derived from either).
   - Families of types are one specification-driven base each, and a new member is a spec, not a
     copy: service hooks (`service/servicehook`, `consumerActionSpec`), branch and repository
     policies (`service/policy/policybase`, `Spec`), ACL permissions
     (`service/permissions`, `aclPermissionsSpec`) and the scoped permissions beside them
     (`scoped_permissions_*`), typed service endpoints (`service/serviceendpoint`,
     `endpointSpec` behind one envelope; `generic_v2` stays on its own implementation and its
     file says why).
   Docs pages are generated (`make docs`), never hand-edited. Every example validates alone.
   Hand-written Go files stay under 800 lines; files carrying the generated-code header
   (`// Code generated ... DO NOT EDIT.`, such as the MockGen mocks in `azdosdkmocks/`) are exempt.
   *Prevents:* copies of one poll loop in every package; five copies of one policy type;
   examples that did not match the schema.
   *Check:* `make docs` leaves the tree unchanged; `make examples-check` validates every served type's example folder alone; `TestRepoRule8HandWrittenGoFilesUnder800Lines` (`repo_rules_test.go`, run by `make test`) lists every non-generated `.go` file over 800 lines;
   `TestConvertedWaitsKeepTheirOldBounds` (`utils/retry`); each base's own conformance and
   cancellation tests (`policybase_test.go`, `acl_permissions_spec_test.go`,
   `typed_conformance_framework_test.go`, `permissions_cancellation_test.go`).

## Conventions

### Implementation pattern
- A type in a family (service hook, policy, permissions, typed service endpoint) is a spec for
  its base (rule 8): add the spec, its registration and its tests, not a new CRUD implementation.
- Any other type: files in `azuredevops/internal/service/<area>/`: `resource_<name>_framework.go`
  (`NewXResource() resource.Resource`), `data_<name>_framework.go`; large ones split into
  `_schema`, `_model`, `_flatten`, `_expand`, `_validators`. `expand*` maps model to API struct,
  `flatten*` the reverse. Small example: `service/release/resource_release_folder_framework.go`.
- Register the constructor in `resources()` (`framework_provider_resources.go`) or `dataSources()`
  (`framework_provider_datasources.go`) of `azuredevops/internal/provider/`, add a registration
  test in a new `framework_provider_<area>_<nn>_test.go`, and
  `examples/resources/betterado_<name>/resource.tf` (a data source: `examples/data-sources/`).
- A schema change regenerates `provider/testdata/schema_baseline.txt` (the test prints the command)
  and, between majors, may only add. A type that replaces another carries its state with a
  `moved` block and a state mover (`utils/statemove`; see `betterado_extension`).
- The SDK is a fork in `third_party/azure-devops-go-api/azuredevops/v7` (`replace` in `go.mod`).
  `vendor/` holds a byte-identical copy: after editing the fork run `go mod vendor`, commit both.
- Nothing imports `terraform-plugin-sdk/v2` (it stays in `go.mod` only as an indirect
  requirement of `terraform-plugin-testing`); waits use `azuredevops/internal/utils/retry`.
- An upgrade-sensitive change is tested from 2.0.2-shaped state with `utils/upgradetest`.

### Fixtures and the live organisation
- Fixtures use **non-default** values for every field and generated names
  (`testutils.GenerateResourceName()`); serve the provider with `testutils.GetProviderFactories()`.
- **No test creates or deletes a project.** Project-level fixtures go in the shared project
  `betterado-standing-demo` (`SharedFixtureProjectID`, `ResolveFixtureProjectID`). A test that
  needs its own project declares `betterado_project` and runs with `AZDO_TEST_PROJECT_POOL=1`:
  it leases one of `betterado-acc-pool-01..NN` and releases it by renaming it back
  (`testutils/project_pool.go`). A leased project is not pristine: assert only on what the test made.
- Other projects of the organisation are never read, written, or named in anything committed.
- **Restorable only:** a test may change an organisation-wide setting only if it records the
  prior value and puts it back. No test adds a user, a group or a licence, or touches billing;
  such tests skip unless their opt-in variable is set (`AZDO_TEST_AAD_USER_EMAIL`,
  `AZDO_TEST_AAD_GROUP_ID`, `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID`,
  `AZDO_TEST_TESTPLAN_LICENCE`, `AZDO_TEST_ADVSEC_BILLING_OK`). Copy that `t.Skip`.
- Pool variables and maintenance tests (`TestAccProjectPoolRelease`, `TestAccProjectPoolStatus`,
  `make sweep`) are described at the top of `testutils/project_pool.go`.

### Commits and releases
- Conventional commits (`feat(scope): …`, `fix(scope): …`); history stays intact, no resets.
- Each user-visible change adds a line under `## [Unreleased]` in `CHANGELOG.md`, in terms of
  what a person upgrading sees or must do; run `make docs` when a schema changes.
- **A change to `PROVIDER_VERSION.txt` publishes** when it reaches `main`. Only the release pull
  request changes it, and only the maintainer merges that. See `docs/RELEASING.md`.

## Key technical note

Two API hosts: core operations use `dev.azure.com`, release operations
`vsrm.dev.azure.com`; the SDK routes by client type. Quirks of one API (the release
definition's stale-revision 400, computed artifact keys) are documented where the code handles them.

## Layout

- `azuredevops/internal/{provider,service/<area>,client,acceptancetests}`,
  `azuredevops/utils/sdk/<area>/`, `third_party/azure-devops-go-api/` (SDK fork).
- `docs/`: generated registry pages (`resources/`, `data-sources/`), hand-written `guides/`,
  `gap-registry.md` (coverage per area, blocked and removed items), `<area>-parity.md` records.
  `examples/`: the HCL the pages embed. `demo/standing/`: a whole-surface demo against the
  standing project. `roadmap.md`: what is next.
- `.forge/skills/`: recipes for recurring jobs (scaffold a resource, explore an API, write an
  acceptance test, regenerate docs).

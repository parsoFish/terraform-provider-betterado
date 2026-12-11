# betterado (terraform-provider-betterado)

A fork of `microsoft/terraform-provider-azuredevops`, published as `parsoFish/betterado` (prefix `betterado_`): a
resource or data source for everything in Azure DevOps that can be managed declaratively. Go, pure
terraform-plugin-framework (protocol 6), vendored, the SDK forked in `third_party/azure-devops-go-api/`.
`CONTRIBUTING.md` has the contributor workflow (changelog, commits).

## Commands (`make help` lists them all; targets install the pinned tools they need into `./bin`)

- `make test`: while working. Offline unit tests, no network or credentials; `PKG=./azuredevops/internal/service/git/...` narrows it.
- `make check`: before every push. Exactly what pull request CI runs (`fmt-check lint test deps-check docs-check
  examples-check release-check workflow-lint`), stopping at the first failure.
- `make testacc`: once, when the work closes. The whole live suite; `make testacc ARGS=--plan` lists the batches without
  credentials, `RUN='^TestAccX_'` scopes it. Needs a clean committed tree; the `acceptance-test` skill has the rest.
- Fixers: `make fmt` (fmt-check), `make docs` (docs-check), `go mod tidy && go mod vendor` (deps-check). `make hooks`
  installs the pre-commit formatting hook: the person runs it. A `go test` by hand needs `-tags all`, or most
  build-tagged test files are skipped silently.

## Where things live

- `azuredevops/internal/provider/`: registration (`framework_provider_resources.go`, `framework_provider_datasources.go`),
  the schema contract with its baseline `testdata/schema_baseline.txt`, which also pins which types are served.
- `azuredevops/internal/service/<area>/`: one package per API area (types and unit tests);
  `azuredevops/internal/utils/` (`retry`, `adoption`, `validate`, `orgurl`, `statemove`, `upgradetest`);
  `azuredevops/utils/sdk/<area>/`: small clients for routes the SDK lacks.
- `azuredevops/internal/acceptancetests/` (+ `testutils/`): live tests, run only through `make testacc`.
- `docs/`: generated pages (`resources/`, `data-sources/`, `guides/`, `index.md`) beside `RELEASING.md` and the
  `<area>-parity.md` records; `templates/` and `examples/` feed the generator. `scripts/`: what the make targets run.
  `.claude/skills/`: `add-resource`, `acceptance-test`, `explore-ado-api`, `release`.

## Rules

Each says what it prevents and what checks it. Code comments cite rules 1 to 8 by number: append, never renumber.

1. **One type per object, served only once its route has been seen to work.** No second type manages an object a
   type covers; a type is served only if its acceptance test ran live or its parity record says "not live-verified".
   Prevents: two types for one installed extension; types built on routes nobody observed. Check:
   `framework_provider_removed_types_test.go`; the schema contract (a type added or removed shows in the baseline).
2. **Schema shape is a contract.** Between major versions nothing is removed, renamed, retyped or newly required:
   deprecate (`DeprecationMessage`) in a minor, remove in the next major. A change old state cannot decode ships a
   state upgrader and a test from the old state (`utils/upgradetest`).
   Prevents: an upgrade that breaks existing configurations (2.0.0 turned blocks into attributes). Check:
   `TestFrameworkProvider_SchemaContract` vs `azuredevops/internal/provider/testdata/schema_baseline.txt` (prints the fix).
3. **The plan tells the truth.** Invalid input is rejected at plan time by a validator; an apply never changes more
   than the plan shows (else a plan warning, or it is not done). An identifier from configuration, state or an
   import ID goes through `utils/validate` (`UUIDString`; `ParseUUIDAttribute` where parsed); `uuid.MustParse` and
   `converter.UUID` take constants only.
   Prevents: permissions cleared silently by `replace`; a panic on a malformed ID. Check: a unit test per validator and warning; the constants-only clause
   for `uuid.MustParse` and `converter.UUID` is enforced by review, no linter checks it.
4. **Read is the truth; no error is dropped.** Read on a gone object removes it from state, Delete on a gone object
   succeeds, every other error is returned, state is written from what the service answered. "Gone" is decided only
   by `utils.ResponseWasNotFound` (a 404, or a 400 VS800075; `ResponseWasNotFoundOrCode` adds a code a type has seen
   for a deleted object); a 400 about a missing permission is an error.
   Prevents: a swallowed read error on import; a live resource dropped from state on a permission error.
   Check: `errcheck` (blanks too) and `nilerr` in `.golangci.yml`; `utils/HttpResponse_test.go`.
5. **Secrets are marked and never read back.** An attribute holding a credential is `Sensitive`; no data source
   returns a secret value.
   Prevents: a token and a kubeconfig printed in plans (2.0.2). Check: `framework_provider_sensitive_test.go`,
   `framework_provider_secret_names_test.go` (every type).
6. **Settings that always exist are adopted and put back.** Such a resource records the live value in private state
   at create (saved before any step that can fail) and, at destroy, restores it and reads it back, only through
   `utils/adoption`; an imported resource has no record, so destroy leaves the value and warns. Its description
   says so in the first sentences.
   Prevents: a destroy that silently leaves an organisation setting changed (there were four behaviours).
   Check: `utils/adoption` unit tests; the acceptance test reads the prior value back after destroy.
7. **Verified means it ran.** An acceptance test applies, reads back through the API, re-plans empty, updates, imports
   with `ImportStateVerify` and destroys; one that cannot run skips naming what it needs, and the item is recorded
   "not live-verified", never "verified".
   Prevents: a claim of live behaviour nobody observed; resources with no import. Check: `TestParityRecordsCiteOnlyTestsThatExist`,
   `TestParityRecordsNameOnlyServedTypes`, `TestParityRecordCountsAddUp` (`provider/records_parity_test.go`).
8. **One way to do each thing.** The vendored SDK client first, a small client in `azuredevops/utils/sdk/<area>/` only
   for a route it lacks, no raw HTTP in a resource. Waiting only through `azuredevops/internal/utils/retry` (`Until*`,
   `Retry`; a bound above its 60 s default is a named constant and never shortened; no hand-rolled sleep or poll loop;
   nothing imports `terraform-plugin-sdk/v2`). Every API call uses the context of the call it serves; cleanup after a
   failed create uses `utils.CleanupContext`. Organisation URLs are parsed only by `utils/orgurl`. Service hooks,
   policies (`policybase`), ACL permissions and typed service endpoints are each one specification-driven base: a new
   member is a spec, not a copy (`add-resource`). Hand-written Go files stay under 800 lines.
   Prevents: a copy of one poll loop in every package; five copies of one policy type; a wait that gives up sooner.
   Check: `TestConvertedWaitsKeepTheirOldBounds` (`utils/retry`); `TestRepoRule8HandWrittenGoFilesUnder800Lines`
   (`repo_rules_test.go`); each base's conformance test (`policybase_test.go`, `acl_permissions_spec_test.go`).
    The clauses on sleep and poll loops, raw HTTP, other `terraform-plugin-sdk` imports, contexts and organisation URLs
    are enforced by review: no linter rule or test checks them.
9. **No project is created or deleted in the live organisation, and a project the pool did not lease is never renamed or deleted.**
   Project-level fixtures go in `betterado-standing-demo`; a test that needs its own project declares
   `betterado_project` (Git, Agile, a name from `testutils.GenerateResourceName()`) and runs under the pool
   (`AZDO_TEST_PROJECT_POOL=1`, set by `make testacc`), which leases `betterado-acc-pool-NN` by rename and returns
   it by rename. A test that needs a project the pool cannot lease (Tfvc, another template, real creation) skips
   under the pool. Never run the sweeper (`go test -sweep`) or call a delete route. The pool lists the
   organisation's project names to find its own and filters them in memory; no other project is fetched, changed
   or named, in code, docs, commits or output.
   Prevents: destroying real work; a deleted project counts against the project limit for 28 days and cannot be
   purged, and the organisation is at that limit, so every later project create would fail.
   Check: `testutils/project_pool_never_creates_test.go` (the pool's API has no method that creates, restores or
   deletes; a plan it cannot serve and the delete of a project it did not lease fail without a call; no acceptance
   file references `QueueCreateProject` or `QueueDeleteProject`); `scripts/testacc.sh` calls no create or delete
   route; `ResolveFixtureProjectID` fails loudly.
10. **Live writes stay restorable.** A test changes an organisation-wide setting only if it records the prior value
    and puts it back; anything that adds a user, group or licence or touches billing skips unless its opt-in
    variable is set (the `acceptance-test` skill lists them). A probe by hand is a GET.
    Prevents: spent seats, added members and changed settings in the real organisation with no way back.
    Check: `userEntitlementOptIn` (`resource_user_entitlement_test.go`); `utils/adoption`.
11. **`secrets.env` is never read, printed, grepped, sourced or committed, nor is any `.env`; no credential goes on a
    command line.** `scripts/testacc.sh` (and the test harness it starts) alone read it, from `./secrets.env` or
    `ACC_ENV_FILE`; a probe uses the token the maintainer exported, and if it is absent, say so and stop. Nothing
    specific to a person or machine is committed either: home paths, e-mail addresses, the organisation's name or URL.
    Prevents: a credential in a transcript or in git history, which cannot be unpublished. Check: `.gitignore`
    (`secrets.env`, `.env`, `acc-logs/`); `testacc.sh` echoes no value; `workflow-lint` runs shellcheck.
12. **Only the maintainer merges a pull request whose `make release-check` says it publishes.** No agent merges, tags,
    creates a release or pushes to `main`. A change that is not the release puts its line under `## [Unreleased]`
    (adding that heading above a published top heading first); only the release pull request names a version at the top
    of `CHANGELOG.md` (`release` skill). Prevents: an irreversible registry release (a version cannot be changed or withdrawn).
    Check: last line of `make release-check` (in `make check`); `RELEASE_DRY_RUN=1 scripts/release.sh publish` rehearses.
13. **Generated files are never hand-edited:** `docs/resources`, `docs/data-sources`, `docs/guides`, `docs/index.md`,
    `azdosdkmocks/`, `vendor/`. Change the schema, `templates/` (guides: `templates/guides/`) or `examples/` and run
    `make docs`; mocks come from `scripts/generate-mocks.sh`, vendor from `go mod vendor`.
    Prevents: `docs-check` failing and pages drifting from the schema. Check: `make docs-check`, `make deps-check`.
14. **Stage explicit paths; never `git add -A` or `git add .`.**
    Prevents: committing a credentials file, `acc-logs/` or another session's unfinished work. Check: review of the
    diff; `.gitignore` is a backstop only for `secrets.env`, `.env` and `acc-logs/`.

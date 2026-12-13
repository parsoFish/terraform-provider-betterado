---
name: acceptance-test
description: Write a live acceptance test (TestAcc*) for a betterado resource or data source and run it safely against the real organisation through make testacc. Use whenever a change adds or alters what a type does against Azure DevOps, or when asked to run, scope or interpret the live suite.
---

# acceptance-test

A unit test with a mock cannot see what only the service does (a field it renames, a key it adds, a
list it joins). The acceptance test is the proof; rules 7, 9, 10 and 11 of `AGENTS.md` govern it.

## Shape of a test

Files live in `azuredevops/internal/acceptancetests/`: `resource_<name>_test.go` or `data_<name>_test.go`,
package `acceptancetests`, first line `//go:build (all || resource_<name>) && !exclude_resource_<name>`
(a helper shared by several tagged files goes in a file carrying the union of their tags, as in
`group_helpers_test.go`, or `make lint` reports it `unused`). The model to copy is
`resource_build_folder_test.go`; for a fixture project and a prior value to restore, `resource_board_card_settings_test.go`.

```go
func TestAccThing_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkThingDestroyed,
		Steps: []resource.TestStep{ /* apply + read back, import, update */ },
	})
}
```

1. Non-default values for every field, so a read-back proves the value travelled and is not a default.
   Names come from `testutils.GenerateResourceName()`; nothing is hardcoded.
2. Apply, then read back through the API (a direct client: `testutils.GetDirectClient()`), not only the
   state: `resource.TestCheckResourceAttr` for the attributes, an API GET for what the service holds.
   The framework re-plans after every apply and fails on a non-empty plan: that is the perpetual-diff check;
   `ExpectNonEmptyPlan` stays false.
3. An update step that changes values, then import with `ImportState: true`, `ImportStateVerify: true`
   (`ImportStateVerifyIgnore` only for what the service rewrites, with a comment saying which and why;
   `testutils.ComputeProjectQualifiedResourceImportID` for `<project_id>/<id>` import IDs).
4. `CheckDestroy` asserts the object is gone, looked up through the API inside `testutils.EventuallyGone`.
5. `resource.ParallelTest` is for a test that touches only what it made. A test that changes, or compares at two
   moments, something that exists once (a setting of the organisation, of the fixture project or of its default
   team, a project-wide policy or tag) uses `resource.Test` and calls `testutils.LockSharedObjects(t)` as its first
   statement: the suite runs in several processes, and `resource.Test` alone orders tests only inside one.
   `TestSerialTestsLockSharedObjects` checks the pair. An installed extension has `testutils.UseExtension`.
6. The service's reads lag its writes. A resource waits in the provider (`utils/retry`, several reads in a row)
   until reads show its write; a data source reports what it is answered, so its test first waits, in the step that
   made the object, until the listing it reads has caught up (`checkGroupMembershipUpSettled`).
7. A test that cannot run skips with `t.Skipf` naming what it needs; the item is then "not live-verified".
   A skip is never a pass.

## The project rules (rule 9)

- Project-level fixtures go in `betterado-standing-demo`: `SharedFixtureProjectID(t)` or
  `ResolveFixtureProjectID(t)` give its ID, and both fail loudly rather than substitute another project.
  `SharedReleaseFixture(t)` builds a release definition with its prerequisites in it and tears down what it made.
- A test that needs its own project declares `resource "betterado_project"` with Git and Agile (both may be left
  unset) and a name from `testutils.GenerateResourceName()`. `make testacc` sets `AZDO_TEST_PROJECT_POOL=1`, so the
  provider leases `betterado-acc-pool-NN` instead of creating one and gives it back by rename
  (`testutils/project_pool.go` describes it). With the pool on, nothing creates, restores or deletes a project:
  with no standing project free a lease waits, then fails, and the maintainer enlarges the range by hand. A leased
  project is not pristine: assert only on what the test made. A project the pool did not lease (an imported
  `betterado-standing-demo`) is never renamed or deleted by the provider the tests serve: its Update and Delete are
  refused with an error and no call.
- A test whose project the pool cannot lease (version_control Tfvc, a work item template other than Agile, a name
  that is not a generated one) calls `testutils.SkipIfProjectPoolCannotServe(t, "<what it needs>")` first, and its
  parity row says "not live-verified" with the reason.
- The `TestAccProject_*` tests and `TestAccWorkitemtrackingprocessProcess_Projects` prove real project creation.
  They skip under the pool (`testutils.SkipIfProjectPoolEnabled`), and `make testacc` always runs with the pool
  on, whatever the env file says. They run only by hand, with the credentials of an organisation that is not the
  live one exported and no `AZDO_TEST_PROJECT_POOL` (`TF_ACC=1 go test -tags all -run '^TestAccProject_'
  ./azuredevops/internal/acceptancetests/`), because the real provider then creates and deletes projects. Never
  run them against the live organisation.
- Never write to, fetch or name any other project of the organisation; the pool lists project names only to find
  its own and filters them in memory.

## Opt-in and restorable (rule 10)

- A test that adds a user, group, service principal or licence, or touches billing, skips unless its variable is
  set: `AZDO_TEST_AAD_USER_EMAIL`, `AZDO_TEST_AAD_GROUP_ID`, `AZDO_TEST_AAD_SERVICE_PRINCIPAL_OBJECT_ID`,
  `AZDO_TEST_TESTPLAN_LICENCE`, `AZDO_TEST_ADVSEC_BILLING_OK`. Copy `userEntitlementOptIn` in
  `resource_user_entitlement_test.go`.
- An organisation-wide setting is changed only if the test records the prior value and puts it back; the
  destroy check reads the prior value back through the API (see `board_chart_helpers_test.go`).
- Further variables gate or steer a live test, each named in the test that reads it; a gated test skips, naming
  the variable, while it is unset. `variables.md` beside this file lists every one with what it enables and what
  it needs or changes: read it when a test skips or before adding a variable.

## Run it: only through `make testacc`

```bash
make testacc ARGS=--plan RUN='^TestAccBuildFolder_'    # batches only; needs no credentials: confirms the test is picked up
git add <explicit paths> && git commit -m "test: ..."   # the run is evidence only on a clean committed tree
make testacc RUN='^TestAccBuildFolder_'                 # live; TAG=x, JOBS=n, PARALLEL=n, ACC_ENV_FILE=file are the other settings
```

`go test` with `TF_ACC=1` by hand is not a way to run it: it skips the pool and the run tag, so a project test
would create a real project (the real-creation tests above are the one exception, and never in the live
organisation). The script reads the credentials file itself (`./secrets.env` or `ACC_ENV_FILE`);
if it is missing, say so and stop. Never read it. There is no retry: a test that fails once is a failure. Results
are counted from the `--- PASS|FAIL|SKIP` lines; logs are in `acc-logs/<tag>/`; the summary lists failed tests
with their log file and groups skips by the prerequisite they name. Report skips as skips. `RUN` runs the
scoped tests in one batch; the whole suite is for when the work closes.

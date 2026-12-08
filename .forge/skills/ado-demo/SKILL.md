---
name: ado-demo
description: Prove a betterado resource change against the live organisation with an exhaustive acceptance test, and record the evidence. Use when a change adds or alters a resource's behaviour and unit tests alone cannot show the live round trip.
---

# ADO Demo Skill: a demo is an exhaustive live test

A change to a resource is shown by **one exhaustive live exercise of that resource**,
written as a `TestAcc*` acceptance test, not by a table of unit-test names. Unit
(gomock) tests check expand and flatten in isolation and pass while the live round trip
drifts (a field the API renames, a list it comma-joins, a block it omits when empty).

## What the test must do

1. **Set every option to a non-default value**: every schema field, nested attribute
   and enum branch. A queue or pool id is a real one, never `0`. Diff the HCL against
   the resource schema; an unset option is a hole in the test.
2. **Apply** against the live organisation.
3. **Read back** the object from the REST API and assert each value persisted.
4. **Re-plan** the same config (`PlanOnly: true`, `ExpectNonEmptyPlan: false`). A
   perpetual diff means a flatten path does not round-trip: the change is not done.
5. **Import** and verify, then **destroy**; the `CheckDestroy` query (wrapped in
   `testutils.EventuallyGone`) shows the object is gone.

Call `_ = testutils.CaptureLiveEvidence("acceptance-resource-<type>", <GET url>, <response>)`
once per resource type during the read-back, before destroy (template:
`captureTaskGroupEvidence` in `resource_task_group_test.go`). It writes
`.forge/live-evidence/<label>.json` (gitignored); keep it best-effort. For a release
resource build the `vsrm.dev.azure.com` URL with the release client.

`tf-acceptance-test-author` holds the test shape; this page is why it is exhaustive.

## Running it

- Credentials come from the gitignored `secrets.env` at the repository root; never
  print or commit them. `scripts/acctest.sh` runs the acceptance suite.
- Use the shared standing project `betterado-standing-demo` (see `AGENTS.md`,
  "Fixtures and the live organisation"), or a project leased from the test pool. Never
  create or delete a project.
- Get real ids from the organisation instead of guessing: agent queues
  (`GET /_apis/distributedtask/queues`), task ids and versions
  (`GET /_apis/distributedtask/tasks`; `runsOn` = `Server` for agentless).
- To try the provider by hand, build it (`go build -mod=vendor -o <dir>/terraform-provider-betterado .`)
  and point Terraform at it with a `dev_overrides` CLI config
  (`TF_CLI_CONFIG_FILE=<dir>/dev.tfrc`).
- `demo/standing/` is a whole-surface configuration of the release pipeline kept for
  manual runs against the standing project; its README says how.

A test that skips because the credentials are absent is reported as skipped, never as
passed. Never claim a live pass that did not run.

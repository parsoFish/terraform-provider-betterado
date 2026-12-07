# Schema Refactor Skill

## Purpose

Rename a user-facing schema attribute cleanly (no back-compat alias) in a
terraform-plugin-framework resource, keeping each nested collection in the shape it
already has. The canonical use was renaming release_definition `environment` → `stages`.

## When to use

- Renaming a user-facing schema field to a friendlier name.
- Reshaping a nested structure for readability.

## Block or attribute

The provider has no SDK v2 resources, so `ConfigMode: SchemaConfigModeAttr` does not
apply. A nested collection is either a block (`ListNestedBlock`, `x { … }`, e.g.
`betterado_build_definition`) or a nested attribute (`ListNestedAttribute`,
`x = [{ … }]`, e.g. release `stages`). Keep what the resource uses: flipping one to the
other changes users' HCL and is a breaking change (see `breaking-change-detector`).

## Workflow — a clean rename

### 1. Rename the field
- Change the attribute key in the schema (`"environment"` → `"stages"`) and the
  `tfsdk:"…"` tag of the model struct field, in `resource_<name>_framework.go` (or its
  `_schema` / `_model` files). Grep the whole package for the old key.
- Rename the expand/flatten helpers for clarity (`expandEnvironments` →
  `expandStages`) and their call sites.
- Update examples (`examples/resources/betterado_<name>/resource.tf`), the acceptance-test
  HCL fixtures, and regenerate the docs (`make docs`; see `tfplugindocs-gen`).
- If stored state must move to the new key, raise the schema `Version` and add an
  `UpgradeState` entry (example: `service/release/state_upgrade_v0.go`).
- This is a **breaking** change — no alias, no deprecation shim.

### 2. Prove it (two-gate + demo)
- Update unit tests for the renamed schema; non-default values + read-back.
- Update / add a `TF_ACC` acceptance test that applies the renamed HCL against real
  ADO, asserts via provider read, runs an idempotency re-plan
  (`ExpectNonEmptyPlan: false`), and destroys cleanly. Gate the WI on this live test.
- Capture live evidence (see the `ado-demo` skill): the renamed `.tf` plans +
  applies, then an API GET shows the created resource (`captureReleaseEvidence`).
- Run the CI-equivalent gate (`make test && golangci-lint run ./azuredevops/... &&
  make terrafmt-check`) green.

## Definition of done

The renamed schema applies + round-trips against live ADO, is idempotent, the CI gate
is green, examples + docs use the renamed field, and the plan + demo are recorded under
`forge/history/<initiative-id>/`.

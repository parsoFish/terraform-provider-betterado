---
name: add-resource
description: Add a betterado_* resource or data source end to end (Go files, registration, registration test, served counts, example, schema baseline, generated docs, changelog line). Use when asked to add, port or scaffold a type, or to add a member to a family (policy, permissions, service hook, typed service endpoint).
---

# add-resource

Prerequisite: the route and its payload are known (`explore-ado-api`). Rules 1 to 8 of `AGENTS.md` apply.

## 1. Decide where it goes

- Name the existing type that already covers the object; if one does, extend it instead (rule 1).
- A member of a family is a spec for its base, not new CRUD code (rule 8):
  service hooks `service/servicehook` (`consumerActionSpec`), branch and repository policies
  `service/policy/policybase` (`Spec`), ACL permissions `service/permissions` (`aclPermissionsSpec`),
  typed service endpoints `service/serviceendpoint` (`endpointSpec`, `typed_spec.go`).
  Copy the neighbouring member; the base's conformance test then covers it.
- Anything else: a file pair in `azuredevops/internal/service/<area>/`. The smallest model to copy is
  `service/release/resource_release_folder_framework.go`.

## 2. Write the type

- Files: `resource_<name>_framework.go` with `NewXResource() resource.Resource`; data sources
  `data_<name>_framework.go` or `datasource_<name>_framework.go` with a `NewX...DataSource()` constructor.
  A large type splits into `_schema`, `_model`, `_flatten`, `_expand`, `_validators`. `expand*` maps the
  model to the API struct, `flatten*` back. The client is `*client.AggregatedClient` (from `Configure`).
- Schema: nested attributes for new schemas (`SingleNestedAttribute`, `ListNestedAttribute`,
  `SetNestedAttribute`); `Sensitive` for every credential (rule 5); UUID inputs get
  `validate.UUIDString()` (rule 3); `RequiresReplace` for what the service cannot change in place.
- CRUD: a gone object on Read leaves state, on Delete succeeds (`utils.ResponseWasNotFound`, rule 4);
  state comes from the write's own response, not from a read issued straight after it; waits only
  through `utils/retry`; every call uses the request's `ctx` (rule 8). Implement
  `ResourceWithImportState` and say the import ID format in the example's `import.sh`.
- An object the service always has: use `utils/adoption` (rule 6). A type that replaces another carries
  state with a `moved` block and `utils/statemove` (see `betterado_extension`).
- A field the service returns that the user did not configure (computed keys in a map) is dropped in
  `flatten*`, or the plan shows a diff forever (see `apiComputedArtifactKeys`).

## 3. Register and test

- Add the constructor to `resources()` in `azuredevops/internal/provider/framework_provider_resources.go`
  (data sources: `dataSources()` in `framework_provider_datasources.go`).
- Registration test: a new `azuredevops/internal/provider/framework_provider_<area>_<nn>_test.go`
  (model: `framework_provider_checks_09_test.go`), and raise `servedResourceCount` or
  `servedDataSourceCount` in `served_counts_test.go`.
- Unit tests beside the type (`*_framework_test.go`, gomock clients from `azdosdkmocks/`; a new SDK
  client interface needs `scripts/generate-mocks.sh`). Every test file starts with a build tag
  `//go:build all || <tag>`; `make test` passes `-tags all`, and so must a `go test` by hand, or the
  file is not compiled.
  A helper shared by tagged files lives in a file carrying the union of their tags, or `make lint`
  reports it `unused`.
- Live test: `acceptance-test` skill.

## 4. Example, schema baseline, docs

- `examples/resources/betterado_<name>/resource.tf` plus `import.sh`; a data source:
  `examples/data-sources/betterado_<name>/data-source.tf`. Exactly one `.tf` file, valid on its own,
  no credentials (`make examples-check` validates it offline and demands the page has an Example Usage).
- A schema change moves the baseline: run
  `UPDATE_SCHEMA_BASELINE=1 go test -tags all -count=1 -run TestFrameworkProvider_SchemaContract ./azuredevops/internal/provider/`
  and read the diff: between majors it may only add lines.
- `make docs` writes `docs/resources/<name>.md` (or `docs/data-sources/`). Commit the result; never
  edit it. A page that needs prose beyond the schema descriptions gets `templates/resources/<name>.md.tmpl`.
- A line under `## [Unreleased]` of `CHANGELOG.md` (add that heading above the top one when the top heading is a
  published version), in terms of what a person upgrading sees.

## 5. Check

`make test PKG=./azuredevops/internal/service/<area>/...` while working, `make check` before pushing,
and the live test through `make testacc RUN=...` when the work closes.

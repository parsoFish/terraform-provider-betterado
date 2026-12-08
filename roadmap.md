# Roadmap — terraform-provider-betterado

North star: every Azure DevOps API surface that can be managed declaratively is a
`betterado_*` resource or data source, and staying in step with a new API version
is a mechanical comparison, not a rediscovery.

## Where it stands (3.0.0)

Release 3.0.0 is the API parity release. Every area of the API was compared with
the provider from source (the vendored SDK and the service's own route listing),
and each of the roughly 5,450 items found was either implemented, shown not to be
a gap, ruled out of scope, or recorded as blocked with what would unblock it.

- The counts per area, the blocked items and the out-of-scope classes:
  [`docs/gap-registry.md`](./docs/gap-registry.md).
- The item-level record of one area, with the test that covers each item:
  `docs/<area>-parity.md`.
- What changed for a person upgrading: the 3.0.0 section of
  [`CHANGELOG.md`](./CHANGELOG.md).

The earlier frontier of this file (the `stages` rename, the release definition,
task group, release folder and permissions coverage reviews, and the migration
from SDK v2 to `terraform-plugin-framework`) is finished: the provider is
framework-only and serves protocol 6.

## Next

### 1. Live verification of what is built but not live-verified

About one item in seven is implemented with offline unit tests only, because the
organisation the acceptance tests run against lacks what the test needs, or
because running it would change something that cannot be put back. Each
acceptance test for these skips with the name of what it needs. Grouped by
prerequisite, most first:

| Prerequisite | Typical areas |
|---|---|
| The service does not return the field in this organisation (the mapping is unit-tested, the live value is null) | build, core, identity, feed, release, service endpoints |
| An organisation-level write the test may only make with an explicit opt-in variable | organisation settings and audit, accounts and profile, member entitlements |
| An external system or its credentials (GitHub, a cloud subscription, a directory tenant, a package registry) | service endpoints, service hooks, notifications, graph, agents and library |
| Adding a user, a group or a licence to the organisation | member entitlements, graph, test |
| A self-hosted agent, a completed run or a deployment to read from | agents and library, build, test, release |
| An installed Marketplace extension | service endpoints, extensions, work item process |
| A paid licence or billing change (Test Plans, Advanced Security, extension seats) | test, smaller areas |
| A TFVC project | build, git |
| Creating a project (the test organisation is at the service's project limit until about 2027-01-01) | core, service endpoints |

The work is to run each group once in an organisation that has the prerequisite,
and to move the item to "implemented" in its parity record.

Five types go one step further: nothing of theirs has ever run live, so they are
not served until they have. They are listed under "Held back from 3.0.0" in the
gap registry. 3.0.0 leaves none of them for a later version: each is run live
and served, or removed before the release (seven more types that could not run
in any organisation the provider is tested in are already removed; see
"Removed before 3.0.0" there).

### 2. Blocked items

The gap registry lists each one with its reason. They wait on the service (a
route that answers with a server error, a route that refuses every token) or on
a payload or token format that is documented nowhere and cannot be observed
without write access outside Terraform.

### 3. Keeping in step with the API

When a new API version is published: regenerate the comparison for each area,
diff it against the parity records, and open one piece of work per difference.

### 4. After 3.0.0: fewer moving parts (from the release review of 2026-12-08)

None of this changes what a user sees. In rough order of value:

- **Checks the provider rules name but do not have yet** (`AGENTS.md`, "Provider rules"):
  a unit test that compares the served schema with a snapshot of the last release and
  fails on a breaking difference unless the major version changed (rule 2); the
  sensitive-attribute assertion widened from the provider schema to every type (rule 5);
  `terraform validate` of every example in CI (rule 8; about 100 examples lean on
  objects they do not declare and need those added first).
- **Client layer.** Remove `terraform-plugin-sdk/v2` (40 non-test files still import
  it, 22 of them in `service/permissions`; four unregistered files in `service/build/`,
  one of 1,637 lines). Pass the request context to API calls and give the HTTP client a
  timeout. Replace `uuid.MustParse` on configuration values with validators (36 service
  endpoint files), then forbid it by lint.
- **One helper per pattern.** One poll-until-settled helper in place of about a hundred
  private wait functions; one specification-driven base for repository and branch
  policies, permissions and typed service endpoints, as the typed service hooks have.
- **One destroy behaviour for settings that always exist** (rule 6): today some
  resources restore the recorded value, some reset to defaults, some empty the object
  and some leave it. Aligning them is a behaviour change to call out in a minor.
- **Two resources over one object:** `betterado_location_service_definition` and
  `betterado_service_definition`; `betterado_extension_install` is deprecated in
  favour of `betterado_extension` and goes in the next major.
- **Files over 800 lines:** `service/release/resource_release_definition_framework.go`
  (about 5,100), `provider/framework_provider.go`, `client/client.go`.
- **Repository clutter:** the `*-gap-matrix.md` files superseded by the parity
  records, `docs/feature-plan.md`, `docs/api-coverage-roadmap.md`, `docs/roadmap.md`,
  `docs/contributing.md` (the upstream text), `forge/history/`, `demo/INIT-*`, and
  `.forge/project.json` with `.forge/quality_gate_cmd` (both describe an older scope).
  `GNUmakefile`'s `tools` target installs an older `golangci-lint` than CI runs.
- A read of a permissions resource straight after a write can lag on the service
  under parallel load; the resources poll, but a bounded wait is not a guarantee.

## Standing definition of done

A change that ships or alters live behaviour has an acceptance test that runs
against a live organisation and reads the result back from the API, and the
CI-equivalent gate is green: `make test`, `golangci-lint run ./azuredevops/...`
and `make terrafmt-check`. The provider rules in `AGENTS.md` hold. A test that cannot run live skips with the name of
what it needs, and the item is recorded as not live-verified, never as verified.

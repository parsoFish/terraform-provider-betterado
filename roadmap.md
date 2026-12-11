# Roadmap — terraform-provider-betterado

North star: every Azure DevOps API surface that can be managed declaratively is a
`betterado_*` resource or data source, and staying in step with a new API version
is a mechanical comparison, not a rediscovery.

## Where it stands (3.0.0, complete)

Release 3.0.0 is the API parity release, and it is the completed package: nothing
the release review found was left for a later version. Every area of the API was compared with
the provider from source (the vendored SDK and the service's own route listing),
and each of the roughly 5,450 items found was either implemented, shown not to be
a gap, ruled out of scope, or recorded as blocked with what would unblock it.

- The counts per area, the blocked items and the out-of-scope classes:
  [`docs/gap-registry.md`](./docs/gap-registry.md).
- The item-level record of one area, with the test that covers each item:
  `docs/<area>-parity.md`.
- What changed for a person upgrading: the 3.0.0 section of
  [`CHANGELOG.md`](./CHANGELOG.md).

The release review of 2026-12-08 asked for fewer moving parts, and 3.0.0 has them: one
wait helper, one way to read a not-found error, one specification-driven base for
policies, permissions and typed service endpoints (service hooks already had one), one
destroy behaviour for settings that always exist, one organisation URL parser, the request
context on every API call, no hand-written file over 800 lines, a schema contract test,
secret-name checks on every type, and an example that validates alone for every type. The
rules and their checks are in [`AGENTS.md`](./AGENTS.md).

The earlier frontier of this file (the `stages` rename, the release definition,
task group, release folder and permissions coverage reviews, and the move to
`terraform-plugin-framework`) is finished: the provider is framework-only and serves
protocol 6.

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

### 2. Blocked items

The gap registry lists each one with its reason. They wait on the service (a
route that answers with a server error, a route that refuses every token) or on
a payload or token format that is documented nowhere and cannot be observed
without write access outside Terraform.

### 3. Keeping in step with the API

When a new API version is published: regenerate the comparison for each area,
diff it against the parity records, and open one piece of work per difference.

## Standing definition of done

A change that ships or alters live behaviour has an acceptance test that runs
against a live organisation and reads the result back from the API, and the
CI-equivalent gate is green: `make test`, `golangci-lint run ./azuredevops/...`
and `make terrafmt-check`. The provider rules in `AGENTS.md` hold. A test that cannot run live skips with the name of
what it needs, and the item is recorded as not live-verified, never as verified.

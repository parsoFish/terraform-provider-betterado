# Gap registry

Maintained by hand, checked by `TestParityRecord*` in `azuredevops/internal/provider/records_parity_test.go`. The coverage of the `betterado` provider against the Azure DevOps API, one row per area. Every number is a count of API items (a resource, a data source, an attribute or a route) from a source-derived comparison of the API (vendored SDK, live route listing) with this provider. The item-level detail, with the test that covers each item, is in the area's parity record.

## Vocabulary

- **Implemented**: in the provider, with an acceptance test that ran against a live organisation.
- **Not live-verified**: the code and its offline unit tests exist; the acceptance test skips until the organisation it runs against has the prerequisite, or because running it would add a user, spend a paid licence or change a setting that cannot be put back. The parity record names the prerequisite.
- **Not a gap**: on re-verification the item was already covered or does not exist on the service.
- **Out of scope**: outside declarative management; the classes are listed below.
- **Blocked**: cannot be built from what is known today; each is listed below with what would unblock it.
- **Removed before 3.0.0**: built, then taken out of the provider before the release (the types are listed below, each with why and what to use instead). The row says what covers the item now, if anything. Only three of the removed types were ever released (in 2.0.2); the others were never shipped, so only the three need a state migration.

## Areas

| Area | Parity record | Implemented | Not live-verified | Not a gap | Out of scope | Blocked | Removed before 3.0.0 |
|---|---|---:|---:|---:|---:|---:|---:|
| Accounts and profile | [`accounts-profile-parity.md`](./accounts-profile-parity.md) | 163 | 45 | 11 | 44 | 0 | 3 |
| Build | [`build-parity.md`](./build-parity.md) | 126 | 109 | 9 | 52 | 0 | 0 |
| Smaller areas (long tail) | [`census-longtail-parity.md`](./census-longtail-parity.md) | 15 | 6 | 0 | 96 | 0 | 0 |
| Approvals and checks | [`checks-parity.md`](./checks-parity.md) | 145 | 3 | 2 | 21 | 0 | 1 |
| Core (projects, teams) | [`core-parity.md`](./core-parity.md) | 71 | 50 | 3 | 8 | 1 | 0 |
| Dashboards | [`dashboard-parity.md`](./dashboard-parity.md) | 73 | 1 | 9 | 13 | 0 | 0 |
| Extensions | [`extension-parity.md`](./extension-parity.md) | 58 | 3 | 0 | 74 | 0 | 1 |
| Feature management | [`featuremanagement-parity.md`](./featuremanagement-parity.md) | 61 | 12 | 0 | 4 | 0 | 0 |
| Artifacts feeds | [`feed-parity.md`](./feed-parity.md) | 99 | 19 | 6 | 84 | 0 | 0 |
| Git | [`git-parity.md`](./git-parity.md) | 140 | 6 | 7 | 83 | 0 | 0 |
| Graph | [`graph-parity.md`](./graph-parity.md) | 77 | 40 | 4 | 52 | 0 | 0 |
| Identity | [`identity-parity.md`](./identity-parity.md) | 124 | 18 | 1 | 25 | 1 | 0 |
| Member entitlements and licensing | [`memberentitlement-parity.md`](./memberentitlement-parity.md) | 50 | 81 | 0 | 50 | 1 | 1 |
| Notifications | [`notification-parity.md`](./notification-parity.md) | 136 | 19 | 4 | 38 | 0 | 0 |
| Organisation settings and audit | [`org-settings-audit-parity.md`](./org-settings-audit-parity.md) | 50 | 37 | 9 | 21 | 0 | 61 |
| Pipelines | [`pipelines-parity.md`](./pipelines-parity.md) | 40 | 3 | 1 | 34 | 0 | 0 |
| Pipeline approvals | [`pipelinesapproval-parity.md`](./pipelinesapproval-parity.md) | 66 | 0 | 0 | 3 | 0 | 0 |
| Policy | [`policy-parity.md`](./policy-parity.md) | 95 | 7 | 2 | 8 | 0 | 2 |
| Release | [`release-parity.md`](./release-parity.md) | 191 | 17 | 14 | 48 | 0 | 0 |
| Security and permissions | [`security-permissions-parity.md`](./security-permissions-parity.md) | 232 | 0 | 6 | 34 | 2 | 0 |
| Security roles | [`securityroles-parity.md`](./securityroles-parity.md) | 34 | 2 | 1 | 1 | 0 | 0 |
| Service endpoints | [`serviceendpoint-parity.md`](./serviceendpoint-parity.md) | 166 | 115 | 15 | 22 | 0 | 0 |
| Service hooks | [`servicehook-parity.md`](./servicehook-parity.md) | 144 | 19 | 5 | 8 | 0 | 0 |
| Agents and library | [`taskagent-parity.md`](./taskagent-parity.md) | 282 | 64 | 0 | 100 | 0 | 0 |
| Test | [`test-parity.md`](./test-parity.md) | 88 | 97 | 1 | 195 | 0 | 0 |
| Wiki | [`wiki-parity.md`](./wiki-parity.md) | 34 | 0 | 0 | 26 | 0 | 0 |
| Work item tracking | [`wit-parity.md`](./wit-parity.md) | 112 | 3 | 7 | 38 | 0 | 0 |
| Work item process | [`witprocess-parity.md`](./witprocess-parity.md) | 97 | 7 | 20 | 22 | 0 | 0 |
| Work and boards | [`work-boards-parity.md`](./work-boards-parity.md) | 199 | 7 | 32 | 49 | 1 | 0 |
| **Total** | | **3168** | **790** | **169** | **1253** | **6** | **69** |

## Blocked items

| ID | Area | Target | Attribute | Why it is blocked |
|---|---|---|---|---|
| identity-120 | Identity | `betterado_identity_users` |  | GET _apis/identities/Users (IMS Users, a3d4a14e) has no SDK method, no documented parameters or response shape, and answers 403 AccessCheckException for every probed form (no query, ?domainId=<guid>, /Users/<id> is 404) with an organisation-owner token, so neither the shape of a data source nor its semantics can be established without an identity-management permission, which the route appears to require; candidate for O4 (internal platform route) if the 403-only evidence is accepted, otherwise needs an admin-level probe. |
| memberentitlement-077 | Member entitlements and licensing | `betterado_group_entitlement` | extension_rule | extension_rule is not built. The licensing rule client in the SDK fork has only the two reads; the models give the payload (GroupLicensingRuleUpdate.ExtensionsToAdd/ExtensionsToRemove) and the census the route, but nothing establishes that the service accepts PATCH on it, the response type, or how a rule with no extensions reads back, and assigning an extension spends paid seats so it cannot be exercised without spending paid seats. Unblock: the verb and response confirmed against a live organisation that has an extension with assignable seats. |
| release-210 | Core (projects, teams) | `betterado_project_pipeline_settings` | has_manage_settings_permission / public_project / org_enforce_job_auth_scope | Not implemented: GET {project}/_apis/release/pipelineReleaseSettings on vsrm.dev.azure.com is a registered route (id e816b9f4-f9fe-46ba-bdcc-a9af6abf3144, 6.0 to 7.2) but answers HTTP 400 ArgumentNullException (parameter securityNamespace), a server-side null reference, for the fixture project by name and id on api-versions 6.0-preview.1, 7.1 and 7.1-preview.1 (re-checked 2026-12-04), so has_manage_settings_permission, public_project and org_enforce_job_auth_scope cannot be read and a Read calling it would fail every read. Prerequisite: the service answering this route (or a decision that an unreadable computed field may be left null with the 400 treated as known); not an O6 item, the route is served. |
| security-permissions-164 | Security and permissions | `data.betterado_security_namespace_token` |  | Boards (251e12d9) has no documented token format and no ACL of this namespace has been observed to read the shape from; a template would be a guess. Unblock: a Microsoft-documented token or any ACL observed in this namespace. |
| security-permissions-175 | Security and permissions | `data.betterado_security_namespace_token` |  | EventSubscription (58b176e7) has no documented token format and no ACL of this namespace has been observed to read the shape from; a template would be a guess. Unblock: a documented token or an observed ACL. |
| work-boards-210 | Work and boards | `(no resource: team automation rules)` |  | PATCH {project}/{team}/_apis/work/automationrules exists (live GET: 405, Allow: PATCH; 404 at 7.2-preview.1) but its payload is documented nowhere in the repo, SDK or census and cannot be discovered with GET-only access outside Terraform; needs the request body captured from portal traffic (Boards settings > Automation) before a resource or test can be written. |

## Removed before 3.0.0

These types and attributes were removed after the comparison was made. Rows in the parity records that name them describe work that was done and then taken out; the replacement covers the same API items. The registry's count of removed items is a count of API items (attributes included), the changelog's three are the types that existed in 2.0.2.

### Removed from 2.0.2 (state moves)

| Removed | Why | Use instead |
|---|---|---|
| `betterado_resource_authorization` | deprecated since before 2.0.2 | `betterado_pipeline_authorization` |
| `betterado_serviceendpoint_azuredevops` (resource and data source) | deprecated since before 2.0.2 | `betterado_serviceendpoint_runpipeline` |
| `betterado_extension_install` | managed the same installed extension as `betterado_extension` (one type per object); not deprecated in a 2.x release | `betterado_extension` (state moves with a `moved` block) |

### Built and removed before the release (never shipped)

No 2.x state contains these, so nothing needs to move.

| Removed | Why | Use instead |
|---|---|---|
| `data.betterado_task_hub_license` | read the same route as `data.betterado_hub_license`, with fewer arguments | `data.betterado_hub_license` |
| `data.betterado_service_definitions` | read the same registry as `data.betterado_location_service_definitions`, with fewer arguments | `data.betterado_location_service_definitions` |
| `betterado_tenant_policy` (resource) | needs an organisation backed by Microsoft Entra ID and a write needs a tenant administrator, so it cannot be exercised without both | `data.betterado_tenant_policy` (read only; it answers null without a tenant) |
| `betterado_licensing_extension_assignment` | assigning an extension spends paid seats, which is never exercised | none |
| `betterado_collection` | could rename the organisation and transfer its owner, which cannot be undone safely | `betterado_collection_avatar`, `betterado_collection_properties` |
| `betterado_oauth_whitelist_entry` | the entry's fields have never been seen (the list is empty) and cannot be learned with read-only requests, so no test can be written; a write changes who can get into the organisation | `data.betterado_oauth_whitelist_entries` (read only) |
| `betterado_organization_policy` | every policy it can write governs how people or tokens get in, so the only one safe to write briefly (`Policy.AllowRequestAccessToken`, the request-access setting) was tried: the service does not list it as a policy of every organisation (the policy list answers "not in the organisation's policy list"), so a write cannot be tested | `data.betterado_organization_policy`, `data.betterado_organization_policies` (read only) |
| `betterado_oauth_app_registration` | the one live create the provider tried (a confidential client with a made-up name, scope `vso.work` and example-domain redirect URIs, secret discarded) was refused by the service with "Registration details is required."; Microsoft has announced the retirement of Azure DevOps OAuth app registration | `data.betterado_oauth_app_registration`, `data.betterado_oauth_app_registrations` (read only) |
| `betterado_oauth_host_authorization` | needs an OAuth app registration to authorise, and none can be created (see `betterado_oauth_app_registration`) | `data.betterado_oauth_host_authorization` (read only) |
| `betterado_audit_stream` | the service starts a new stream enabled, and the provider could only disable it with a second request, so a stream would be enabled for a moment before the provider could stop it; a test would have to create it disabled, which the service does not allow, so no live test could run | `data.betterado_audit_stream`, `data.betterado_audit_streams` (read only) |
| `betterado_check_task` (resource) | the generic task check has no definition the check service resolves that a typed check does not own (Invoke Azure Function, Invoke REST API, Query Azure Monitor, Evaluate artifact, Branch control and Business hours), and a typed definition must go through its typed resource so that the inputs the service echoes in clear text stay out of state; no live test could run | `betterado_check_azure_function`, `betterado_check_rest_api`, `betterado_check_azure_monitor`, `betterado_check_evaluate_artifact`, `betterado_check_branch_control`, `betterado_check_business_hours` |
| `data.betterado_check_task` | same as the resource: reading a typed check through the generic data source would return the inputs the service echoes in clear text | the typed data sources of the checks above |
| `betterado_token_revocation_rule` | a rule can revoke the provider's own token and cannot be undone | `data.betterado_token_revocation_rules` (read only) |
| `data.betterado_entra_app_info` | needs an Entra-backed organisation; the service answers 404 otherwise | none |
| `data.betterado_tenant_policy_information` | needs an Entra-backed organisation; the service answers 400 otherwise | `data.betterado_organization_policy_information` for organisation policies |
| `data.betterado_commerce_offer_subscription` | the service answers 400, the route is deprecated | `data.betterado_commerce_package` (carries the offer subscriptions) |
| `betterado_service_definition` (resource and data source) | managed and read the same registry entry, over the same three routes, as `betterado_location_service_definition`; the schemas differed by one attribute (`preview_fault_in`), which the kept types carry. New since 2.0.2, so there is no state to migrate | `betterado_location_service_definition` (resource and data source) |
| `betterado_git_pull_request_iteration_status` | a status written to an iteration is the same object, in the same id space, as a status of the pull request (the service shows it through both routes) | `betterado_git_pull_request_status` with `iteration_id` |
| `betterado_repository_policy_secrets_scanning_alt` (resource and data source) | the service lists two policy types with the same name and description; no difference between them can be observed and none is documented, so only the first is modelled | `betterado_repository_policy_secrets_scanning` |
| `data.betterado_check_azure_function` attribute `function_key`; `settings_json` of `data.betterado_check_configuration`, `data.betterado_check_configurations` and `data.betterado_check_configurations_query` | the service echoes the function key (and may echo secret request headers) in clear text; no data source returns a secret value | the resource `betterado_check_azure_function` still holds the key; the typed check data sources return the other settings |

## Out-of-scope classes

The parity records name a class in words in the Class column of their ruled-out rows. Where the Detail of a row gives a class as a code, the codes are:

| Code | Class |
|---|---|
| O1 | imperative or runtime operation with no desired state |
| O2 | REST navigation metadata |
| O3 | deprecated or superseded |
| O4 | internal platform or per-user preference surface |
| O6 | not served on Azure DevOps Services |
| O7 | credential minting |

O5 is not used. The items in each class:

| Class | Items |
|---|---:|
| imperative or runtime operation with no desired state | 574 |
| internal platform or per-user preference surface | 202 |
| deprecated or superseded | 158 |
| REST navigation metadata | 146 |
| not served on Azure DevOps Services | 137 |
| credential minting | 36 |

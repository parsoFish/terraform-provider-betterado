# Changelog

All notable changes to the `betterado` provider are documented here.

The release process reads this file. The first `## [` heading is the version a merge to
`main` publishes: `## [X.Y.Z]` publishes `vX.Y.Z` (unless that release already exists),
`## [Unreleased]` publishes nothing. A version heading carries no date: the date of a release
is the date of its tag, shown on the
[releases page](https://github.com/parsoFish/terraform-provider-betterado/releases). Headings
of versions published before this rule keep the date they were written with.

## [3.0.1]

Fixes for importing and updating `betterado_release_definition`, which could lose secrets, stage identity, artifact versions and portal edits, and a Go and dependency update that clears known vulnerabilities. Upgrade before importing an existing release pipeline. Each fix was unit tested against a fake of the Azure DevOps API. The acceptance tests of release definitions and their stage templates also passed against a live organisation, including an import followed by an update, but they do not exercise every case described below.

### Fixed

* `betterado_release_definition`: an edit made in the portal to the value of a variable that is not a secret now shows in the plan, for pipeline and stage variables. Before, the value in state was kept for every variable, so the edit was hidden and the next save undid it. The first plan after upgrading can therefore show differences that were already there. The value of a secret is still kept from state, but no longer when the variable was plain before it became secret in the portal, because its value is then not known.
* `betterado_release_definition`: a secret variable whose value Terraform does not know, on the pipeline or on a stage, is no longer saved with an empty string. After an import, the next change to anything else in the pipeline sent `""` for every secret, with nothing in the plan. Such a secret is now sent without a value, as the service itself returns it. The service kept the stored secrets when this was checked live after an import. The plan names each secret that is saved without a value and says what becomes of it, also when the pipeline is new or is replaced (it then has no stored secret) and when a plain variable becomes secret. Terraform does not show these warnings for a replacement forced with `-replace` or by a taint. Setting a secret to `""` no longer empties it: delete the variable or set another value. A secret with a value is sent as before.
* `betterado_release_definition`: an update sends the ID of each stage, matched by the stage's name. It sent none, so the service could take every stage for a new one, without the secrets and permissions of the old one. A stage is taken as renamed, and keeps its ID, secrets and permissions, when it is the only one with a new name and only one name is gone. Removing one stage and adding another in the same update looks the same, so the new stage then inherits them: to avoid that, use two updates. When more names change at once, the stages with new names are saved as new ones. The planned `id` of a stage that was moved is now its own, not that of the stage that was in its place. The triggers of a stage (`environment_trigger`) are sent with the IDs of the stage and the definition: the service drops a trigger without them from a stage it already has.
* `betterado_release_definition`: the plan warns, naming the variables, when an update would empty a value because the configuration leaves `value` out. `terraform plan -generate-config-out` leaves it out of every variable, because the attribute is sensitive. Leaving `value` out still means an empty string.
* `betterado_release_definition`: an import by project name (`MyProject/12`) stores the project's ID, and a project ID is stored in its usual form however it is written. The name was stored, so a configuration with the ID planned to destroy the pipeline and create a new one. An import ID whose definition part is not a number is refused.
* `betterado_release_definition`: a `project_id` that names the same project as the state, one by name and the other by ID, no longer replaces the pipeline. It shows as an in-place change, which saves nothing if it is the only one. The provider looks the project up only when the two values differ and one is a name; if that fails, so does the plan. A `project_id` that is not known until apply no longer replaces the pipeline when something else changes: the plan is an update in place. If it turns out to be another project, Terraform stops the apply with "Provider produced inconsistent final plan" before the pipeline is touched, and the next plan shows the replacement.
* `betterado_release_definition`: an update keeps the default version of an artifact (`defaultVersionType`, `defaultVersionBranch`, `defaultVersionSpecific`, `defaultVersionTags`) when `definition_reference` does not set it. Every update dropped it, with nothing in the plan. It is not carried over when the artifact is pointed at another project or definition; the apply then says so. A default version that the configuration does set no longer shows as a change on every plan, and an edit made to it in the portal does.
* `betterado_release_definition`: an update no longer overwrites a change made to the pipeline between the plan and the apply. It fails, saves nothing, names what differs and asks for a new plan. It still goes ahead when only the revision number moved or the other change is the one being applied, unless the update sends the value of a secret, because the service does not say whether a secret changed.

### Security

* Built with Go 1.26.12 and updated module dependencies. `govulncheck` reported 31 known vulnerabilities reachable from the 3.0.0 code, in the Go standard library and in modules, and now reports none.

## [3.0.0]

The API parity release, and the completed package: nothing in it is promised for a later version. Every area of the Azure DevOps API was compared with the provider from source, and each item found was implemented, shown not to be a gap, ruled out of scope or recorded as blocked. The provider goes from 141 resources and 60 data sources in 2.0.2 to 296 resources and 520 data sources. Every served type has a generated documentation page and an example that validates on its own. Coverage per area is in [`docs/gap-registry.md`](./docs/gap-registry.md); the item-level record of an area, with the test that covers each item, is `docs/<area>-parity.md`. Releases now carry the registry manifest, so the Terraform Registry lists the provider with protocol 6.0 (earlier versions were listed as 5.0).

This is a major version because existing resources changed: stricter validation, plans that differ, errors that are no longer swallowed, some values in state that changed shape, and three types removed whose state carries over with a `moved` block. Read "Upgrading from 2.0.2" below before applying. What is new for each type (new resources and data sources, new attributes and import formats, bug fixes) is in [the 3.0.0 reference guide](./docs/guides/upgrading-to-3.0.0.md); most of it is additive, but the guide also lists the plan-time checks of the types it covers, so read the entries for the resources you use.

### Not verified against a live organisation

Every item marked "implemented" in the registry has an acceptance test that ran against a live Azure DevOps organisation, except about one item in five of the items built (790 of 3,958), which has offline unit tests only; its acceptance test skips with the name of what it needs. The parity records mark each one "implemented, not live-verified" and name the prerequisite. The groups, largest first: anything that needs an installed Marketplace extension (the service endpoint kinds an extension contributes); anything that adds a user, a group or a licence, or needs a Microsoft Entra tenant; anything that needs an external system or its credentials (an Azure subscription, an AKS cluster, GitHub, Bitbucket, Docker Hub, a package registry); anything that needs a paid licence (Test Plans, Advanced Security, extension seats); organisation-level writes (organisation settings, profile and logo, location service definitions); anything that needs a particular organisation setting, a self-hosted agent, a completed run, a secure file, a universal package, a TFVC project or a classic pipeline; and fields the service does not always return, whose mapping is unit-tested.

### Known limits

* A read of a permissions resource straight after a write can lag on the service under parallel load. The permissions resources wait, up to their `timeouts` (10 minutes by default), until two reads agree and the effective result has caught up; a slow organisation can still exceed it, and the apply then fails with a timeout error instead of storing a stale value.
* The service deletes a team asynchronously, sometimes more than 20 minutes after the request. `betterado_team` waits up to 30 minutes for the team to be gone and then warns instead of failing.
* Six API items are blocked (a route that answers with a server error, routes that refuse every token, payloads or token formats documented nowhere). They are listed in the gap registry.
* The types that derive a service host from `org_service_url` (accounts, profile, organisation settings and others) need Azure DevOps Services. Azure DevOps Server (on-premises) is not supported by them and says so.
* State written by 2.x is read as it is. `betterado_release_definition` and `betterado_task_group` have state upgraders for state written by 0.2.0 or older (the `environment` block becomes `stages`). Flatmap state written before Terraform 0.12 is not readable by either and is refused.

### Upgrading from 2.0.2

**Read this first:** with `replace = true`, which is the default, the next apply that creates or updates one of the fourteen permissions resources that 2.0.2 already had clears every permission the principal holds on that token that `permissions` does not name, including permissions set in the portal. 2.0.2 kept them. It is the one change in this release that can remove access without an error. A plan that will do this shows a warning listing the permissions that will be cleared. To keep them, name them in `permissions` or set `replace = false`, which keeps every permission that is not named. The fourteen are `betterado_area_permissions`, `betterado_build_definition_permissions`, `betterado_build_folder_permissions`, `betterado_git_permissions`, `betterado_iteration_permissions`, `betterado_library_permissions`, `betterado_project_permissions`, `betterado_release_definition_permissions`, `betterado_serviceendpoint_permissions`, `betterado_servicehook_permissions`, `betterado_tagging_permissions`, `betterado_variable_group_permissions`, `betterado_workitemquery_permissions` and `betterado_workitemtrackingprocess_process_permissions`; `betterado_security_permissions` already behaved this way. "The permissions resources" below means these fourteen and `betterado_security_permissions`.

Before applying, run `terraform plan` against your existing state and read the lists below for the resources you use. The release adds no new state upgraders, so existing state is read as it is; where a schema shape changed, the entry says so. Three types are removed (`betterado_extension_install`, `betterado_resource_authorization` and `betterado_serviceendpoint_azuredevops`); a configuration that still declares one fails until it is moved, and the first entries below give the `moved` block for each.

#### Configuration that is now rejected or must change

Most of these checks moved from apply to plan: a value 2.0.2 passed to the service, which then failed or silently ignored it, now fails `terraform plan` with a message that names the argument and the value.

**Removed types and changed syntax**

* `betterado_extension_install`: removed (it managed the same installed extension as `betterado_extension`). Replace the block with `betterado_extension` and add `moved { from = betterado_extension_install.<name>  to = betterado_extension.<name> }` (Terraform 1.8 or later); the extension is not uninstalled. Older Terraform: `terraform state rm betterado_extension_install.<name>`, then `terraform import betterado_extension.<name> <publisher_id>/<extension_id>`.
* `betterado_resource_authorization`: removed (deprecated since 2.0.0). Replace the block with `betterado_pipeline_authorization` (`definition_id` becomes `pipeline_id`; `type` is required) and add `moved { from = betterado_resource_authorization.<name>  to = betterado_pipeline_authorization.<name> }` (Terraform 1.8 or later). A resource with `authorized = false`, an empty `type` or no organisation in its address cannot be carried and is refused with the steps to take. Older Terraform: `terraform state rm betterado_resource_authorization.<name>`, then `terraform import betterado_pipeline_authorization.<name> '<project_id>/queue/<queue_id>'` (for one pipeline, `'<project_id>/queue/<queue_id>;pipeline_id=<definition_id>'`; keep the quotes).
* `betterado_serviceendpoint_azuredevops`: removed (deprecated since 2.0.0). Replace the block with `betterado_serviceendpoint_runpipeline` (`org_url` becomes `organization_name`; the token moves into `auth_personal`) and add `moved { from = betterado_serviceendpoint_azuredevops.<name>  to = betterado_serviceendpoint_runpipeline.<name> }` (Terraform 1.8 or later); the token is carried over. Older Terraform: `terraform state rm betterado_serviceendpoint_azuredevops.<name>`, then `terraform import betterado_serviceendpoint_runpipeline.<name> <project_id>/<service_endpoint_id>`. The run pipeline type needs the extension that contributes the endpoint type, so this move has not been run against a live organisation.
* Block syntax: in 2.0.2 these were nested attributes (`x = [{ ... }]`), so the block syntax the documentation showed was rejected with "Unsupported block type". In 3.0.0 they are blocks (`x { ... }`) and the attribute syntax is no longer accepted: `betterado_build_definition` (`repository`, `variable`, `ci_trigger`, `pull_request_trigger` and their nested `branch_filter`, `path_filter`, `override`, `forks`), `betterado_variable_group` (`variable`, at least one; `key_vault` stays a list attribute) and `betterado_serviceendpoint_externaltfs` (`auth_personal`; exactly one of it and the new `auth_basic` block is required). The stored state has the same shape and there is no state upgrader, so no migration or re-import is needed.

**Identifiers and addresses**

* Every identifier the provider parses as a UUID (`project_id`, `team_id`, `service_endpoint_id` and the other ids that name an object, and the lookup ids of the data sources) is checked at plan time. A project name or a malformed id fails the plan with an error that names the attribute and the value (for `project_id`, use the id from `data.betterado_project`); 2.0.2 crashed the provider or failed at apply. A malformed id in state or on import is an error, not a crash. On a service endpoint, `project_id` accepts any UUID form and is sent in canonical form. A `betterado_notification_subscription` `project_id` that is not a UUID is rejected where 2.0.2 replaced it with the nil UUID. `betterado_group`: `scope` must be a UUID (2.0.2 only required it to be non-empty).
* `org_service_url` (the provider's organisation address): the types that derive a service host from it refuse an address with credentials, a port, a query string or a fragment, an organisation name Azure DevOps cannot have, or a host that is not Azure DevOps Services, each with its own message. `http://` is read as `https://`. Use `https://dev.azure.com/<organization>` or `https://<organization>.visualstudio.com`.
* `data.betterado_project`: a project name passed as `project_id`, which 2.0.2 accepted, is rejected; use `name`. `data.betterado_accounts`: `member_id` is an identity id, not a graph subject descriptor.

**Permissions resources**

* The permissions resources: an empty `permissions` map is rejected at plan time. Name at least one permission (`notset` clears it), or remove the resource. Values are validated as `allow`, `deny` or `notset` in any letter case. `betterado_git_permissions`: `branch_name` now requires `repository_id`.

**Exactly one of**

* Exactly one of these arguments is required, checked at plan time, where 2.0.2 accepted none or both (and returned an arbitrary object, used one of them, or failed at apply): `data.betterado_project` (`name`, `project_id`), `data.betterado_environment` (`environment_id`, `name`), `data.betterado_variable_group` (`name`, `variable_group_id`), `data.betterado_security_namespace` (`id`, `name`), `data.betterado_security_namespace_token` (`namespace_id`, `namespace_name`), `data.betterado_serviceendpoint_generic_v2` (`id`, `name`), `betterado_agent_queue` (`name`, `agent_pool_id`), `data.betterado_git_repository_file` (`branch`, `tag`, `commit_id`; 2.0.2 let `branch` win over `tag`) and, on `betterado_variable_group_variable`, `value` and `secret_value`. The service endpoint data sources `azurecr`, `azurerm`, `bitbucket`, `dockerregistry`, `github`, `npm` and `sonarcloud` require exactly one of `service_endpoint_id` and `service_endpoint_name`, and the lookup fails when the endpoint found is of another type (and `azurecr` also finds connections the service flagged as failed). `data.betterado_users`: `principal_name` combined with `origin` or `origin_id` is rejected, where 2.0.2 combined the filters.
* A service endpoint must now choose how it authenticates: `betterado_serviceendpoint_github` (`personal_access_token`, `oauth_configuration_id`, `installation_name`, or an `auth_personal` or `auth_oauth` block; 2.0.2 created an endpoint with an empty GitHub App scheme), `betterado_serviceendpoint_github_enterprise` (2.0.2 created an unsupported InstallationToken scheme), `betterado_serviceendpoint_kubernetes` (`authorization_type` and the matching `azure_subscription`, `kubeconfig` or `service_account` block), `betterado_serviceendpoint_maven` (one `authentication_token` or `authentication_basic` block), `betterado_serviceendpoint_nuget` (`api_key`, `personal_access_token`, or `username` with `password`) and `betterado_serviceendpoint_servicefabric` (one authentication block; `server_certificate_lookup` of `Thumbprint` or `CommonName` with the matching value set and the other not).

**Values and blocks checked at plan time**

* Allowed values, ranges and lengths, which 2.0.2 first reported at apply or never: `match_type` of the seven `betterado_branch_policy_*` types (`Exact`, `Prefix` or `DefaultBranch`); the check types (`timeout`, `target_resource_type`, `display_name`, approvers as UUIDs; `betterado_check_required_template` needs at least one `required_template` block; `betterado_check_rest_api` has its validation back); `betterado_agent_pool` (`name` not blank, `pool_type` of `automation` or `deployment`) and `betterado_elastic_pool`; `betterado_dashboard` (`name` 1 to 32 characters); `betterado_feed` (`name` at most 64 characters, no whitespace, no leading underscore or period, no trailing period); the entitlement resources (`account_license_type`, `licensing_source`, and where present `msdn_license_type` and `rule_option`, in any letter case); `betterado_serviceendpoint_azurecr` (`service_endpoint_authentication_scheme`); the test resources (`betterado_test_plan` dates in RFC 3339, with `end_date` not before `start_date`, where 2.0.2 dropped an unparsable date; `betterado_test_suite` and `betterado_test_variable` names at most 255 and 256 characters; a non-numeric `parent_suite_id` was silently ignored and is an error); `betterado_team` (`description` at most 256 characters); `betterado_workitem` (`additional_fields_json` a JSON object, tags unique without a semicolon); `betterado_workitemquery` (`wiql` is validated against the service); `betterado_environment` (name rules); `betterado_wiki` (a `codeWiki` must set `repository_id`, `mapped_path` and `version`, a `projectWiki` none of them); `data.betterado_identity_user` (`search_filter`); `data.betterado_profile` (`id` of `me` or a profile GUID); and blank names or empty required strings on `betterado_deployment_group`, `betterado_extension`, `betterado_task_group`, `betterado_test_configuration`, `data.betterado_group_membership` and `data.betterado_identity_group`.
* `betterado_git_repository`: a configuration with no `initialization` block is rejected; 2.0.2 accepted it, created the repository and waited up to ten minutes for a default branch. `default_branch` must be a full `refs/heads/...` ref. `betterado_git_repository_branch`: `ref_branch`, `ref_tag` and `ref_commit_id` may not be combined, `ref_commit_id` is a 40-character SHA-1 and `name` has no `refs/heads/` prefix. `betterado_git_repository_file`: `branch` is a full `refs/heads/...` ref.
* `betterado_pipeline`: a YAML pipeline without `yaml_path` or a repository is rejected. `betterado_servicehook_storage_queue_pipelines` and `betterado_servicehook_webhook_tfs`: exactly one event block is required (2.0.2 accepted none and sent an empty event type); the nested `project_id` of `repository_created`, `service_connection_created` and `service_connection_updated` must equal the top-level one; names, limits and headers are checked against the service's rules.
* `betterado_release_definition`: `artifact.type` must be Build, Git, GitHub, TFVC, PackageManagement, GitHubRelease, AzureContainerRepository, DockerHub or Jenkins; the type, condition, trigger and execution-order values, `queue_depth_count` (0 or 1), approval `timeout_in_minutes` (0 to 525600), schedule hours, minutes and days, and `rank` are range checked. The `parallel_execution` type is now `none`, `multiConfiguration` or `multiMachine`: the `noPar` value 2.0.2 documented is rejected (the service turns it into `none`). `environment_options.publish_deployment_status_to_devops_project_settings` is deprecated and `true` is rejected (it never took effect).
* `betterado_feature_flag`: `scope_name` accepts only `project` (2.0.2 also documented `host`, which the service rejects), `scope_value` must be a project ID, and the two are set together or both left out (both left out manages the organisation-wide state). `reason` is computed only; setting it is rejected (in 2.0.2 it failed at apply).
* `betterado_notification_subscription`: `channel_type` accepts only `EmailHtml`, `EmailPlaintext`, `User` and `Group` (2.0.2 listed eleven values, seven of which the service refuses). `data.betterado_profile`: `avatar_url` is computed only; setting it is rejected (it is deprecated in favour of `avatar_base64`).
* `betterado_environment_resource_kubernetes`: `project_id` and `service_endpoint_id` must be UUIDs and empty tags are rejected.
* `betterado_pipeline_approval`: `approval_id`, `reassign_to` and `assigned_approver` must be UUIDs.
* `data.betterado_descriptor`: `storage_key` must be a UUID.
* `betterado_test_suite`: `suite_type` is checked against `query_string` and `requirement_id` (a dynamic suite needs a query, a requirement suite needs its requirement, and neither applies to another type).
* `betterado_workitemtracking_field`: `is_picklist_suggested = true` without `picklist_id` is rejected.
* `betterado_servicehook_storage_queue_pipelines`: `queue_name` (3 to 63 characters, lower-case letters, digits and hyphens), `account_name` (1 to 100 characters), `visi_timeout` (0 to 604800) and `ttl` (1 to 604800) are checked against the service limits.
* `betterado_test_variable`: `allowed_values` must be unique ignoring case, each value at most 256 characters.
* `betterado_git_repository`: `name` must not be empty or start or end with whitespace and `initialization.service_connection_id` must be a UUID.
* `betterado_notification_subscription`: `subscriber_id` must be an identity UUID.
* `betterado_task_group`: at least one `task` and exactly one `version`; `category`, `friendly_name` and input names may not be blank. `data.betterado_task_group`: `id` must be a UUID.
* `betterado_variable_group`: at most one `key_vault`.
* `betterado_servicehook_webhook_tfs`: `tfvc_checkin.path` must start with `$/`.

**Sensitive values**

* `betterado_serviceendpoint_openshift` (`auth_token.token` and `auth_none.kube_config`) and the provider argument `oidc_request_token` are now sensitive; Terraform printed them in plan output in 2.0.2. An `output` or other expression that exposes one of them must now be marked `sensitive = true`. Nothing changes in state.

#### Plans that differ with an unchanged configuration

* Replacement is no longer planned, and the resource updates in place, for: `betterado_feed` (`name`; in 2.0.2 the replacement destroyed the feed and soft-deleted its packages), `betterado_git_permissions` (`main` and `refs/heads/main` in `branch_name`), `betterado_git_repository` (a repository that is not a fork keeps the `parent_repository_id` you configured and the plan warns that it is ignored; a replacement is planned only when the fork relationship changes), `betterado_group` (name or description), `betterado_pipeline` (`yaml_path`), `betterado_test_suite` (`parent_suite_id` moves the suite; the replacement lost its test cases), `betterado_workitem` (`type`), `betterado_workitemquery` (`parent_id`, `area`) and `betterado_workitemquery_folder` (`name`, `parent_id`, `area`; ids and queries are kept). `betterado_security_permissions`: a `permissions` map of only `notset` values no longer plans a recreation on every run.
* Replacement is now planned where 2.0.2 planned an update that failed or lost data: `betterado_elastic_pool` (`project_id`, which 2.0.2 recorded without applying), `betterado_notification_subscription` (`subscriber_id`, `subscription_type`), `betterado_securityrole_assignment` (`scope`, `identity_id`; 2.0.2 left the previous assignment behind, and an explicit assignment removed outside Terraform while the role is inherited is now detected), `betterado_serviceendpoint_azurecr` (`azurecr_spn_tenantid`, `azurecr_subscription_id`, `azurecr_subscription_name` and the credentials; only name and description update in place), `betterado_wiki` (`mapped_path`, `repository_id`), `betterado_wiki_page` (`version`), `betterado_workitemtrackingprocess_group` (the `control` list) and `betterado_serviceendpoint_kubernetes` (a change in `azure_subscription` the service cannot update, which is now read back; the block is an ordered list instead of a set, with the same syntax and state).
* A new default or a value now read back from the service shows a change if the service holds something else: `betterado_build_definition` (`badge_enabled` defaults to `false`, so a definition whose badge is on plans a change unless you set `true`), `betterado_check_approval` (`execution_order` defaults to `anyOrder`, `blocked_approvers` to an empty list), `betterado_check_exclusive_lock` (`lock_behavior` defaults to `sequential`), `betterado_git_repository_branch` (`is_locked` defaults to `false`), `betterado_servicehook_webhook_tfs` (`status` defaults to `enabled`), `betterado_project` (`description` defaults to an empty string and `visibility` to `private`; both were computed in 2.0.2, so set them explicitly to keep a value set outside Terraform) and the seven `betterado_branch_policy_*` types (`settings.scope.match_type` defaults to `Exact`; set it explicitly where the service holds another). Read back on refresh, so a change made outside Terraform shows as a diff: `betterado_pipeline` (`yaml_path`, `repo_id`), `betterado_workitem` (description, parent), `betterado_workitemquery` (`wiql`, `parent_id`, `area`), `betterado_serviceendpoint_openshift` (`accept_untrusted_certs`, `certificate_authority_file`), `betterado_serviceendpoint_runpipeline` (`organization_name`; neither of these two has been checked against a live organisation with endpoints created by 2.0.2, so review the first plan), `betterado_serviceendpoint_servicefabric` (lookup, thumbprint, common name, user name, `unsecured`, `cluster_spn`) and `betterado_serviceendpoint_azurerm` (`service_endpoint_authentication_scheme` on every refresh: a connection converted outside Terraform, for example to workload identity federation, plans a replacement; compare `authorization["scheme"]` with it in `terraform state show` first, and if they are equal nothing changes).
* `betterado_release_definition`: in `cd_artifact_trigger`, `use_build_definition_branch` and `create_release_on_build_tagging` are optional and computed, so a value left out follows the service instead of being forced to `false`; they and `tag_filter` are written to every branch filter, not only the first. Definition `tags` are now written through the tag route (the service ignored tags sent with the definition, so 2.0.2 never stored them) and the first plan can show tag changes.
* `betterado_notification_subscription`: a subscription with a `channel_address` on a Group channel plans one update after upgrading, with no replacement (2.0.2 sent the address without `useCustomAddress`, so the service never kept it). One apply settles it.
* `betterado_team_administrators` and `betterado_team_members` (add mode): 2.0.2 kept a managed member in state even when the service no longer listed it. 3.0.0 reports the real list, so a member that is missing (removed, deactivated, or listed under a different spelling) plans to be added again.
* `betterado_task_group`: leaving `version` out no longer shows an update on every plan. `betterado_workitemtrackingprocess_field`: `allow_groups` is write-only (the API never returns it), not stored in state, and a change to it alone no longer triggers an update.

#### Behaviour on apply that changed

* **Waits.** Every wait, poll and settle uses one helper. No wait got shorter: every bound above its 60 second default keeps its 2.0.2 value (group membership sync 60 minutes, variable group create 10 minutes, agent pool delete 5 minutes, and the rest). A wait that had no bound is now bounded at 60 seconds and fails with a timeout error that names what it waited for; a fatal error ends a wait at once. Reads that must agree before state is written (the identity and feed-id data sources, feed upstreaming behaviour, group membership) wait for two or three matching reads. `betterado_variable_group` delete retries a 429 or 5xx answer and treats only a 404 or 400 as gone.
* **Request context and timeout.** Every API call uses the context of its operation: Ctrl-C stops the request in flight and a resource's `timeouts` bound every call. A failed create's cleanup (a half-made secure file or git repository) still runs after Ctrl-C, bounded to 30 seconds. Every HTTP request the provider sends is bounded at 10 minutes in total; in 2.0.2 a call with no deadline on its context (a read of a resource with no `timeouts` block) waited for ever on a connection that stopped answering. The bound is a constant, not an attribute, and a shorter `timeouts` deadline still wins.
* **Not found.** Only a 404, or a 400 that says the project does not exist (VS800075), counts as gone. A 400 that says "or you do not have permission" (VS402806, VS1640142) is an error everywhere: it no longer drops a resource from state and no longer makes a delete succeed. The work item process types keep reading their own answers for a deleted object. A `betterado_workitemtrackingprocess_group` whose work item type was deleted outside Terraform is removed from state.
* **Permissions resources.** With `replace = true` (the default) the fourteen resources now clear every unnamed permission of the principal (see "Read this first"). If the service has not reported the written permissions within the wait, create, update and delete fail with an error naming the permissions that did not appear, where 2.0.2 polled for up to 60 minutes and reported success. An optional `timeouts` block (create, update) bounds the wait (10 minutes by default); create, update and refresh also wait until the effective and inherited permissions agree with the written entry (two agreeing reads), with deny winning over allow. Delete succeeds without a request when the principal is unknown or the token has no ACL, and only a real not-found counts as gone.
* **Service endpoints (every `betterado_serviceendpoint_*`).** Create and update wait until the endpoint is ready and report a failed operation status as an error; 2.0.2 reported success, so a `PublishProfile` `betterado_serviceendpoint_azurerm`, or a `betterado_serviceendpoint_kubernetes` with `AzureSubscription` authorisation, using credentials the service rejects now fails with the service's message and the endpoint is tainted (configurations with placeholder credentials will fail). Deleting an endpoint that is already gone succeeds on every kind, and an endpoint whose project no longer exists is removed from state on read. A create that returns no id is an error instead of a crash. `features { validate = true }` on `betterado_serviceendpoint_azurerm` tests the connection after create and update; 2.0.2 ignored it.
* **Read errors and lookups.** A read that fails with an authentication, server or network error is reported instead of removing the resource from state (`betterado_extension`, `betterado_dashboard`). Data sources that returned an empty result for a missing object now fail: `data.betterado_feed` ("Feed not found"), `data.betterado_pipeline`, `data.betterado_notification_subscription`. Name lookups now match exactly and fail on none or several: `data.betterado_variable_group` (2.0.2 returned the first wildcard hit), `data.betterado_security_namespace` (the error lists the candidate ids), `data.betterado_release_definition` and `data.betterado_release_definitions` (exact match, every page read). `data.betterado_identity_user` selects the identity whose name equals the given one under every `search_filter`; `data.betterado_service_principal` picks the exact `display_name` before one that only contains it, so a configuration bound to a longer-named principal because the service listed it first now binds to the exact one and `descriptor` and `origin_id` change. `data.betterado_security_namespace_token`: a missing required identifier is an error instead of a malformed token. `data.betterado_accounts`: with a token that cannot read the accounts list, a `member_id` that is not the signed-in member used to return the connection's own organisation and now fails with an error that lists what was tried.
* **Settings are restored on destroy.** `betterado_feature_flag` writes back the state recorded when Terraform first managed the flag (2.0.2 deleted the override); `betterado_project_features` restores each feature's first state (2.0.2 set them to enabled); `betterado_project_pipeline_settings` restores the settings the project had when Terraform took the resource over. Resources created or imported before this release have no record, so destroy leaves the setting as written and warns. `betterado_project_pipeline_settings` also polls up to 45 seconds after a write and fails naming any setting an organisation policy pins to another value, where 2.0.2 stored the planned values unchecked.
* `betterado_release_folder`: new `force_destroy` (default `false`); destroying a folder that still holds release definitions is refused, listing them, because Azure DevOps deletes them with the folder.
* `betterado_wiki`: creating a project wiki in a project that already has one fails; 2.0.2 renamed the existing wiki and later deleted it. Import it to manage it.
* `betterado_project`: create polls the long-running operation with a delay and a timeout and reports a failed or cancelled operation (2.0.2 could loop without end); a new `timeouts` block (`create`, `read`, `update`, `delete`) bounds every call. Creating a project from a process created in the same apply no longer fails with "No process template found".
* `betterado_notification_subscription`: `channel_address` and `filter_criteria` are now sent and read back (2.0.2 dropped them and echoed the plan into state), so a subscription with either set can show a diff after upgrading; the next apply writes the value. `betterado_group`: removing `description` clears it on the server, and a failed storage key lookup is reported instead of storing a null `group_id`. `betterado_group_entitlement`: destroy fails when the service reports the delete as failed, and importing an id that does not exist is refused. `betterado_extension`: asking for a `version` other than the latest fails, because the service always installs the latest. `betterado_dashboard`: updating one attribute no longer blanks the description or overwrites widgets. `betterado_team`: the apply waits up to 60 seconds for the service to show the written name, description, members and administrators. `betterado_test_configuration` and `betterado_test_variable`: a value that cannot be converted is an error instead of an empty value being sent. `betterado_workitemquery`: a configured `is_public` the service does not honour is an error. `betterado_workitemtracking_field`: delete retries and then reports VS402806 or VS402805 (a work item type still references the field); 2.0.2 reported a successful destroy that left the field behind. `betterado_agent_cloud`: an update waits up to 2 minutes until reads show the written values, so the refresh after it no longer plans the same update again.

#### Values in state and outputs that changed shape

* The permissions resources: the permission values in state keep the spelling written in the configuration (`Allow`, `DENY`). 2.0.2 stored the service's lower-case value, so any value not in lower case showed a permanent diff. Configurations already in lower case are unaffected.
* `data.betterado_build_definition`: `ci_trigger`, `pull_request_trigger`, `agent_specification` and `schedules` were always empty in 2.0.2 and now reflect the definition; `repository.yml_path` holds the pipeline YAML file name; `schedules.days_to_build` changes from a string to a set of day names and `branch_filter` is a list. Expressions that relied on the empty values need review.
* `betterado_build_folder`: `id` is `<project_id>/<path>` instead of the project id shared by every folder. There is no state upgrader; the id is rewritten on the next refresh. `betterado_feed_permission`: `id` is derived (`<feed_id>/<identity_descriptor>`, with the project id prefixed for project feeds) instead of random; legacy ids are migrated on the next refresh. `data.betterado_identity_groups` and `data.betterado_securityrole_definitions`: `id` is derived instead of being new on every read.
* Null instead of empty strings: `data.betterado_accounts` fields the service omits, `data.betterado_client_config` (`owner_id`, `tenant_id`, `status`), `data.betterado_pipeline_approvals` (`approved_by_id`, `comment`, `instructions`); `data.betterado_serviceendpoint_github` `description` is an empty string instead of null; `betterado_servicehook_storage_queue_pipelines` `account_key` stays null after an import.
* `data.betterado_serviceendpoint_generic_v2`: `authorization_parameters` is sensitive, so an output or expression that uses it must be marked `sensitive = true`.
* `data.betterado_git_repositories`: a `name` filter with no project, matching nothing, returns an empty list; 2.0.2 returned every repository. `data.betterado_teams`: `top` is an input only; with it unset every team is returned instead of stopping at 100. `data.betterado_pipeline_approvals`: `pipeline_run_id` now filters the result (2.0.2 returned every approval of the project) and is validated as a positive integer.
* `data.betterado_test_run`: `failed_tests` counts the results whose outcome is Failed; 2.0.2 reported the run's unanalysed-failure count, which under-reported. That count is now `unanalyzed_tests`. `data.betterado_variable_group`: `allow_access` reflects the group's pipeline authorisation; 2.0.2 always returned `false`.

## [2.0.2] - 2026-09-25

Documentation and release metadata only: the provider behaves as 2.0.1.

## [2.0.1] - 2026-07-11

### ENHANCEMENTS

* provider: all 19 credential methods (PAT, Azure CLI, MSI, client-secret, client-certificate, OIDC token / token-file / token-request) now wired in the framework `Configure()` path; non-PAT auth no longer silently no-ops.
* provider: `terraform-registry-manifest.json` updated to declare protocol version 6.0 for Terraform 1.x handshake compatibility.
* provider: `ARM_AUXILIARY_TENANT_IDS` env-var fallback for `auxiliary_tenant_ids` is now active and trims whitespace from each comma-separated element (e.g. `"tenant-a, tenant-b"` → `["tenant-a", "tenant-b"]`). The legacy SDKv2 provider silently discarded this env var (EnvDefaultFunc on TypeList is a no-op); this is intentional new behavior in the framework port.
* provider: explicit `use_cli = false` in HCL is now correctly honoured when `ARM_USE_CLI` is unset — CLI auth is not re-enabled by the env-var default path. Previously the null/false distinction was collapsed, making `use_cli = false` ineffective without also setting `ARM_USE_CLI=false` in the environment (security fix).
* provider: malformed boolean env vars (e.g. `ARM_USE_CLI=flase`) now produce a provider warning diagnostic naming the variable and the bad value, instead of silently treating it as unset.

## [2.0.0] - 2026-07-10

The provider is served entirely by terraform-plugin-framework. Every `betterado_*` resource and data source that was still on the SDKv2 implementation was moved, with its schema unchanged unless stated below.

### BREAKING CHANGES

* The mux scaffold (`tf6muxserver` and `tf5to6server`) is removed and the provider speaks plugin protocol 6 only. It requires Terraform 1.x; Terraform 0.12 to 0.14 can no longer use it.
* `betterado_project.features` is removed. Manage the features with a separate `betterado_project_features` resource:

  ```hcl
  # before
  resource "betterado_project" "example" {
    name     = "my-project"
    features = { boards = "enabled", artifacts = "disabled" }
  }

  # after
  resource "betterado_project" "example" {
    name = "my-project"
  }

  resource "betterado_project_features" "example" {
    project_id = betterado_project.example.id
    features   = { boards = "enabled", artifacts = "disabled" }
  }
  ```

### Deprecated

* `betterado_serviceendpoint_azuredevops` (use `betterado_serviceendpoint_runpipeline`) and `betterado_resource_authorization` (use `betterado_pipeline_authorization`).

### CHANGES

* `betterado_deployment_group` no longer exposes the SDKv2 `timeouts` block.

### FEATURES

* New resources: `betterado_extension_install`, `betterado_pipeline`, `betterado_pipeline_approval`, `betterado_test_plan`, `betterado_test_suite`, `betterado_test_configuration`, `betterado_test_variable`.
* New data sources: `betterado_pipeline`, `betterado_pipeline_run`, `betterado_pipeline_approvals`, `betterado_test_run`, `betterado_test_result`, `betterado_accounts`, `betterado_profile`.

### BUG FIXES

* `betterado_project_features` reports an error when the service answers 200 but did not apply the requested feature state, instead of storing it.
* `betterado_team_administrators` and `betterado_team_members` no longer fail with "provider produced inconsistent result after apply".

Versions 1.3.1 to 1.22.0 (tagged 2026-07-03 to 2026-07-05) have no sections of their own; their entries were folded into this one. They added `betterado_feature_flag` (resource and data source, in 1.4.0) and moved `betterado_dashboard` and `betterado_extension` to the framework.

## [1.3.0] - 2026-07-03

### FEATURES

- **`betterado_user_entitlement` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served through
  the mux provider. CRUD operations target the Member Entitlement Management API at
  `{org}/_apis/memberentitlementmanagement/userentitlements`; the schema is unchanged
  (`principal_name`, `origin_id`, `origin`, `account_license_type`, `licensing_source`,
  `descriptor`). Verified by live acceptance test `TestAccUserEntitlement_Create`.

- **`betterado_group_entitlement` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served through
  the mux provider. CRUD operations target the Member Entitlement Management API at
  `{org}/_apis/memberentitlementmanagement/groupentitlements`; the schema is unchanged
  (`display_name`, `origin_id`, `origin`, `account_license_type`, `licensing_source`,
  `principal_name`, `descriptor`). Verified by live acceptance test
  `TestAccGroupEntitlement_Create`.

- **`betterado_service_principal_entitlement` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served through
  the mux provider. CRUD operations target the Member Entitlement Management API at
  `{org}/_apis/memberentitlementmanagement/serviceprincipals`; the schema is unchanged
  (`origin_id`, `origin`, `account_license_type`, `licensing_source`, `display_name`,
  `descriptor`). Verified by live acceptance test `TestAccServicePrincipalEntitlement_create`.
- **`betterado_build_definition` resource migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux provider.
  CRUD operations continue to target the Build API. Implemented attributes: `project_id`,
  `name`, `path`, `repository` (with `repo_type` validator), `variable` (fully wired in
  expand and read), `ci_trigger` (with `override` sub-block: batch, branch_filter,
  path_filter, max_concurrent_builds_per_branch, polling_interval), `pull_request_trigger`
  (with `override` sub-block and `forks` Required sub-block for SDKv2 parity),
  `agent_pool_name`, `agent_specification` (schema-present, not wired to API), `job_authorization_scope`, `queue_status`, `skip_first_run`.
  Framework validators added for `name` (StringIsNotWhiteSpace), `path` (path format),
  `job_authorization_scope` (enum), `queue_status` (enum), `comment_required` (enum),
  `repo_type` (enum). Cross-attribute conflict validator added: setting both
  `repository.github_enterprise_url` and `repository.url` raises a plan-time error.
  **CI/PR trigger read-back wired:** `readIntoModel` now parses `def.Triggers` back into
  `model.CITrigger`/`model.PullRequestTrigger` via `flattenTriggersIntoModel`, so
  ADO-side trigger changes are surfaced as drift on `terraform plan`.
  **`skip_first_run` defaults to `true`** (skip — SDKv2 parity: absent `features` block means no auto-run).
  Set `skip_first_run = false` to opt-in to an immediate `PipelinesClient.RunPipeline` call on `Create`;
  a warning is emitted if the run fails (e.g. no YAML file yet) but does not prevent resource creation.
  **Deliberately NOT migrated this iteration:**
  `variable_groups`, `build_completion_trigger`, `schedules`, `jobs` (OtherGit only).
  Verified by unit tests `TestBuildDefinitionFramework_Schema`,
  `TestBuildDefinitionFramework_FlattenCITrigger_UseYAML`,
  `TestBuildDefinitionFramework_FlattenCITrigger_Override`,
  `TestBuildDefinitionFramework_FlattenPRTrigger`,
  `TestBuildDefinitionFramework_FlattenFilters`,
  `TestBuildDefinitionFramework_ValidateConfig_Conflict`,
  `TestBuildDefinitionFramework_SkipFirstRunDefault`.

- **`betterado_build_folder` resource migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux provider.
  Schema: `project_id`, `path`, `description`. Framework validator added for `path`
  (path format: must start with `\`, no invalid characters — SDKv2 parity).
  Verified by unit test `TestBuildFolderFramework_PathValidator` and live acceptance
  test `TestAccBuildFolder_Framework_basic`.

- **`betterado_pipeline_authorization` resource migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation. Schema: `project_id`,
  `pipeline_project_id`, `resource_id`, `type`, `pipeline_id`. Validators: `resource_id`
  (StringIsNotWhiteSpace), `type` (enum), `pipeline_id` (IntAtLeast(1)).
  Verified by live acceptance test `TestAccPipelineAuthorization_Framework_allPipeline_queue`.

- **`betterado_resource_authorization` resource migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation. Schema: `project_id`,
  `resource_id`, `definition_id`, `type`, `authorized`. Verified by unit test.

- **`betterado_build_definition` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation. Reads a build definition by
  `project_id`, `name`, and optional `path`; returns `id`, `revision`, `repository`,
  `ci_trigger`, `pull_request_trigger`, `variable`, `agent_pool_name`,
  `agent_specification`, `job_authorization_scope`, `queue_status`, `skip_first_run`.
  **Deliberately NOT migrated this iteration:**
  `variable_groups`, `schedules`, `jobs`, `build_completion_trigger`.
  Verified by live acceptance test `TestAccBuildDefinition_Framework_DataSource`.

## [1.2.0] - 2026-07-02

### FEATURES

- **`betterado_release_folder` migrated to terraform-plugin-framework.** The
  resource now uses the terraform-plugin-framework implementation served through
  the mux provider, alongside the existing SDKv2 path. CRUD operations continue
  to target the Release Management API at `vsrm.dev.azure.com`; the schema is
  unchanged (`project_id`, `path`, `description`). Verified by live acceptance
  test `TestAccReleaseFolderFramework`.

- **`betterado_release_definition_permissions` migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation (ReleaseManagement2 security
  namespace, `c788c23e-1b46-4162-8f5e-d7585343b5de`) served through the mux provider.
  Schema is unchanged (`project_id`, `principal`, `release_definition_id`, `permissions`,
  `replace`). Supports all writable ACL bits with idempotent apply. Verified by
  live acceptance test `TestAccReleaseDefinitionPermissionsFramework`.

- **`betterado_release_definition` data source migrated to terraform-plugin-framework.**
  Reads a single release definition by `project_id` + `name` (or `release_definition_id`);
  returns `id`, `description`, `path`, and `release_name_format`.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataReleaseDefinition_Basic`.

- **`betterado_release_definition_history` data source migrated to terraform-plugin-framework.**
  Reads the revision history for a release definition; exposes a `revisions` list with
  `revision`, `changed_by`, `changed_date`, `change_type`, and `comment` per entry.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataReleaseDefinitionHistory_Basic`.

- **`betterado_release_definition_revision` data source migrated to terraform-plugin-framework.**
  Fetches the serialised JSON snapshot of a specific release definition revision via
  `project_id`, `definition_id`, and `revision`; exposes `json_content`.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataReleaseDefinitionRevision_Basic`.

- **`betterado_release_definitions` data source migrated to terraform-plugin-framework.**
  Lists all release definitions in a project (filtered by optional `path`); exposes a
  `definitions` list with `id`, `name`, and `path` per entry.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataReleaseDefinitions_Basic`.

- **`betterado_release_folder` data source migrated to terraform-plugin-framework.**
  Reads release folder metadata by `project_id` + `path`; exposes `id`,
  `path`, and `description`. Served through the mux provider. Verified by live
  acceptance test `TestAccDataReleaseFolder_Basic`.

## [1.0.5] - 2026-06-21

### ENHANCEMENTS

- **Quieter plans for ADO-assigned computed fields.** `revision` and each stage's
  `id` now use a `UseStateForUnknown` plan modifier, so they no longer render as
  `(known after apply)` churn on plans that change unrelated attributes. They are
  pinned to their prior-state value when the plan leaves them unknown; if ADO
  actually changed them (e.g. a revision bump or a stage-id reassignment on a
  structural change) the value reconciles on the next refresh. Safe alongside the
  v1.0.4 plan-faithful create/update path (`mergePlanComputed` keeps plan-known
  values consistent at apply). Verified live across idempotency, update, and
  structural add/remove-stage scenarios.

## [1.0.4] - 2026-06-21

### BUG FIXES

- **Plan-faithful create/update — the definitive fix for `inconsistent values for
  sensitive attribute`.** Create and Update previously rebuilt the entire resource
  state from ADO's create/update response (`flattenReleaseDefinitionFramework`).
  Because ADO normalises some sent fields and the variable `value` attribute is
  `Sensitive`, any field ADO returned differently from the plan produced a hard
  `Provider produced inconsistent result after apply` error — a whack-a-mole that
  earlier point fixes (value preservation in 1.0.2, stage ordering in 1.0.3) could
  not fully close while the result was re-derived from the API. Create/Update now
  build the result from the **plan**: every configured (plan-known) attribute —
  stage order, conditions, variables and their sensitive values, variable_groups,
  tasks, gates, options — is kept exactly as planned, and only server-assigned
  **computed** values that the plan left unknown (resource id, revision, stage
  ids, schedule job_ids, owner, …) are overlaid from the API response, matched by
  stage name. This makes the apply result consistent with the plan for every
  configured attribute *by construction*. Read still reconciles from the API (with
  secret-value preservation), so genuine out-of-band drift continues to surface on
  the next plan — but create/update can no longer fail with an inconsistent-result
  error for a configured value. Verified by a from-scratch 6-stage acceptance test
  (chained environmentState conditions, per-stage variable_groups, gates,
  environment_options, execution_policy, an agentless WAIT stage, per-stage secret
  variables) plus the full release acceptance suite.

## [1.0.3] - 2026-06-21

### BUG FIXES

- **Stage order plan fidelity (framework apply consistency).**
  `betterado_release_definition` failed on apply with `Provider produced
  inconsistent result after apply: .stages: inconsistent values for sensitive
  attribute` for releases with multiple stages — most reliably when the
  configured `stages` list order differed from rank order, but also on real
  multi-stage (e.g. 6-stage) releases, because ADO's create/update response can
  return environments in a different order than the configured list. The variable
  `value` attribute is `Sensitive`, and the framework compares list elements
  positionally, so any stage-order mismatch makes the per-index sensitive
  comparison fail. v1.0.2 preserved variable *values* by name but not stage
  *order*. Create/Update/Read now reorder the resulting `stages` list to match the
  plan/prior order (by stage name), keeping every per-stage configured attribute —
  including sensitive values — index-aligned with the plan. Stages not present in
  the plan order are preserved (never dropped). Combined with the existing
  value-preservation, the apply result is plan-faithful for every configured
  attribute.

## [1.0.2] - 2026-06-21

### BUG FIXES

- **Variable values on create/update (sensitive write-only consistency).**
  `betterado_release_definition` failed on apply with `Provider produced
  inconsistent result after apply: .stages: inconsistent values for sensitive
  attribute` for any release that declared definition-level or stage-level
  `variables`. The variable `value` attribute is unconditionally `Sensitive`
  (write-only), and the framework requires a sensitive attribute's post-apply
  value to match the plan exactly — but Create/Update overwrote the planned value
  with the ADO API response, which does not faithfully echo variable values
  (empty for secrets, normalised for others). Create/Update/Read now preserve the
  configured/planned value for every variable (definition-level and per-stage),
  keyed by name and stage, falling back to the API value only when there is no
  prior value (e.g. import).

### TESTS

- `betterado_release_definition_permissions` acceptance tests
  (`Set`/`Update`/`AllWritable`) were red since the v1.0.0 Plugin Framework
  migration (SDK v2-only provider factory + block-syntax HCL + self-created
  project). Moved them onto the mux provider factories, attribute-syntax HCL, and
  the shared fixture project.

## [1.0.1] - 2026-06-21

### BUG FIXES

- **Framework provider client wiring.** `betterado_release_definition`
  and `betterado_task_group` (migrated to the Plugin Framework in v1.0.0) failed
  on apply with `Client not configured` when the provider was configured via an
  HCL `provider "betterado" { ... }` block (for example a `personal_access_token`
  sourced from a data source) instead of environment variables. The framework
  provider's `Configure` now reads `org_service_url` and `personal_access_token`
  from the provider configuration, falling back to the `AZDO_ORG_SERVICE_URL` /
  `AZDO_PERSONAL_ACCESS_TOKEN` environment variables — matching the SDK v2
  provider's behaviour. Proven by a live acceptance test that clears the PAT env
  var and supplies the credential only via the HCL block.

### CI

- `tag-on-changelog` now dispatches `release.yml` (via `workflow_dispatch`) after
  pushing the version tag. A tag pushed by the Actions `GITHUB_TOKEN` does not
  trigger the `push` event (GitHub's anti-recursion rule), so auto-publish never
  fired for v0.3.0–v1.1.0; `workflow_dispatch` is the documented exception that
  `GITHUB_TOKEN` may trigger, so releases now publish automatically on merge.

## [1.0.0] - 2026-06-20

First major release. Migrates the two betterado resources to the
terraform-plugin-framework and restores the full classic-release surface on the
framework resource, with live-proven idempotency. (Consolidates the internal
0.3.0–0.5.0 development tags, which were never published to the Terraform
Registry — 0.2.0 was the last public release.)

### BREAKING CHANGES

- **HCL syntax (framework migration).** `betterado_release_definition` and
  `betterado_task_group` are now terraform-plugin-framework resources and use
  attribute (array-of-objects) HCL syntax instead of SDK v2 blocks. Update
  configurations: `stages = [{ … }]`, `deploy_phase = [{ … }]`,
  `cd_artifact_trigger = [{ … }]`, `variables = { NAME = { … } }`,
  `task = [{ … }]`, `input = [{ … }]`, `version = [{ … }]`, etc.
- `betterado_release_definition`: the `environment` block was renamed to `stages`
  (no alias). Existing v0.x Terraform state is automatically upgraded from schema
  version 0 to 1 on `terraform init` (state upgraders for both resources).

### FEATURES

- **Plugin Framework migration.** `main.go` serves the provider via
  `tf6muxserver`, multiplexing the SDK v2 provider (upgraded to protocol 6 via
  `tf5to6server`) with a new terraform-plugin-framework provider.
  `betterado_task_group` and `betterado_release_definition` are now framework
  resources; all other resources/data sources are unaffected.
- **New: `pull_request_trigger`** on `betterado_release_definition` triggers —
  declare pull-request CD triggers (`artifact_alias`, `target_branches`, `tags`,
  `use_artifact_reference`). This was the last writable gap versus the deployed
  ADO trigger surface.

### ENHANCEMENTS — full SDK-v2 parity restored on the framework resource

The framework migration had dropped a large part of the `release_definition`
surface; this release restores all of it (mirroring the ADO Release API):

- **Triggers:** restored `source_repo_trigger`, `container_image_trigger`, and
  the `cd_artifact_trigger` filters `tag_filter`, `use_build_definition_branch`,
  and `create_release_on_build_tagging`.
- **Stages:** restored `execution_policy` (`concurrency_count` — `0` means
  unlimited — and `queue_depth_count`), `environment_trigger`, stage-level
  `schedule`, `process_parameters`, `properties`, `owner`, and the computed
  stage `id`.
- **Deploy phases:** restored `deployment_input.override_inputs` and
  `deployment_input.job_cancel_timeout_in_minutes`.
- **Environment options:** restored `pull_request_deployment_enabled` plus the
  (API-deprecated) `email_recipients`, `skip_artifacts_download`,
  `timeout_in_minutes`, and `enable_access_token`.
- **Workflow tasks / gates:** restored `workflow_task.definition_type`; gave
  `pre_deployment_gates` / `post_deployment_gates` full gate-task fidelity
  (display name, task id, version, condition, inputs, …) in place of the prior
  name/task-id stub.
- **Definition-level `tags`** restored.
- Terraform Registry docs (`docs/resources/`, `docs/data-sources/`, `examples/`)
  regenerated from the framework schema (attribute syntax).

### BUG FIXES

- **`revision` idempotency.** `betterado_release_definition` no longer shows a
  perpetual `~ revision = N -> (known after apply)` diff. A resource-level
  `ModifyPlan` detects a true no-op (the plan differs from prior state only in
  framework-injected unknowns) and snaps the plan back to prior state, while
  server-(re)assigned computed values (revision, stage ids, ADO-assigned
  environment ids) correctly go "known after apply" on real changes — avoiding
  "inconsistent result after apply" when ADO bumps them.
- **Secret variables.** `is_secret` variable values round-trip without drift —
  ADO never returns secret values on read, so the planned/prior value is
  preserved and the `value` attribute is marked sensitive.

### NOTES

- Removed the orphaned SDK v2 `release_definition` / `task_group` resource
  implementations left dangling by the migration, and added a
  migration-guard check that fails when any resource constructor is registered in neither
  provider — guarding future migration steps against dead code.
- The restored deprecated `environment_options` fields are superseded by their
  `deployment_input` equivalents; prefer the latter.
- Every `betterado_release_definition` change in this release is proven by a live
  `TF_ACC` acceptance test against a real Azure DevOps org (apply → API
  read-back → idempotency re-plan → destroy).

## [0.2.0] - 2026-06-18

`betterado_release_definition` schema coverage push — full release-pipeline
surface against the ADO Release API, proven by live TF_ACC acceptance tests.

FEATURES:

- **New Resource:** `betterado_release_folder` — organise release definitions
  into ADO release folders, with a live-acceptance test.

BREAKING CHANGES:

- `betterado_release_definition`: pipeline stages are now declared as repeated
  `stages { ... }` blocks (renamed from `environment { ... }`). This is a rename
  with **no alias** — update existing configurations from `environment` to
  `stages`. (The intermediate array/`ConfigMode: SchemaConfigModeAttr` syntax was
  reverted to plain blocks so optional stage fields need no null-filling.)

ENHANCEMENTS:

- `betterado_release_definition`: full `betterado_release_definition_permissions`
  coverage — all 12 writable `ReleaseManagement2` permission bits, with
  project-scoped and edge-case token handling, documented in a gap matrix.
- `betterado_release_definition`: new `container_image_trigger` — declare
  container-image CD triggers natively (the final writable gap from the trigger
  coverage matrix).
- `betterado_release_definition`: `deployment_gate` support on stages —
  pre/post-deploy gates with `sampling_interval` and stabilization windows.
- Registry docs (`docs/resources/`, `docs/data-sources/`, `examples/`)
  regenerated from the schema for every new/changed attribute.

NOTES:

- Every schema change in this release is exercised by a `TF_ACC` acceptance test
  against a live Azure DevOps org (apply → API GET read-back → idempotency
  re-plan → destroy).

## [0.1.0] - 2026-06-15

First public release of the `betterado` provider — a fork of
`microsoft/azuredevops` that adds classic release pipeline support.

FEATURES:

- **New Resource:** `betterado_release_definition` — classic release pipelines
  with environments, agent/agentless deploy phases, pre/post-deploy approvals,
  approval options, definition- and environment-level variables (including
  secrets) and variable groups, artifacts, workflow tasks (task and task-group
  references), environment options, execution and retention policies, conditions,
  and triggers (artifact, schedule, CD artifact, source repo, environment).
- **New Resource:** `betterado_task_group` — reusable task groups referenced from
  release definitions as `metaTask` workflow tasks.

ENHANCEMENTS:

- `betterado_release_definition`: environment-scoped secret variables now
  round-trip without a perpetual diff.
- `betterado_release_definition`: the ADO `TF400898` failure on a
  `rollbackRedeploy` environment trigger is wrapped with an actionable hint.
- `betterado_release_definition`: added acceptance-test coverage for
  environment-scoped secret variables.
- `betterado_release_definition`: new `workflow_task` fields `timeout_in_minutes`
  and `retry_count_on_task_failure`.
- `betterado_release_definition`: new `deployment_input.override_inputs` map for
  phase-level task input overrides.

NOTES:

- Includes the full set of Azure DevOps resources and data sources under the
  `betterado_*` prefix.

# Changelog

All notable changes to the `betterado` provider are documented here.

The release process reads this file. The first `## [` heading is the version a merge to
`main` publishes: `## [X.Y.Z]` publishes `vX.Y.Z` (unless that release already exists),
`## [Unreleased]` publishes nothing. A version heading carries no date: the date of a release
is the date of its tag, shown on the
[releases page](https://github.com/parsoFish/terraform-provider-betterado/releases). Headings
of versions published before this rule keep the date they were written with.

## [3.0.0]

The API parity release, and the completed package: nothing in it is promised for a later version. Every area of the Azure DevOps API was compared with the provider from source, and each item found was implemented, shown not to be a gap, ruled out of scope or recorded as blocked. The provider goes from 141 resources and 60 data sources in 2.0.2 to 296 resources and 520 data sources. Every served type has a generated documentation page and an example that validates on its own. Coverage per area is in [`docs/gap-registry.md`](./docs/gap-registry.md); the item-level record of an area, with the test that covers each item, is `docs/<area>-parity.md`.

This is a major version because existing resources changed: stricter validation, plans that differ, errors that are no longer swallowed, some values in state that changed shape, and three types removed whose state carries over with a `moved` block. Read "Upgrading from 2.0.2" below before applying. The internals were consolidated (one wait helper, one not-found rule, one base for each family of types); nothing a user sees depends on that beyond what is listed here.

### Not verified against a live organisation

Every item marked "implemented" has an acceptance test that ran against a live organisation. About one item in seven is built with offline unit tests only; its acceptance test skips with the name of what it needs. The parity records mark each one "implemented, not live-verified" and name the prerequisite. The groups, largest first:

* Anything that needs an installed Marketplace extension: the service endpoint kinds that an extension contributes (Artifactory, JFrog, Argo CD, Black Duck, Checkmarx, GitLab, Octopus, OpenShift, run pipeline, SonarQube and others).
* Anything that adds a user, a group or a licence, or needs a Microsoft Entra tenant: the entitlement resources' create paths, Entra service principals and what depends on them.
* Anything that needs an external system or its credentials: an Azure subscription, an AKS cluster, GitHub, Bitbucket, Docker Hub, a package registry.
* Anything that needs a paid licence or billing change: Test Plans, Advanced Security enablement, extension seats.
* Fields the service does not return in the test organisation (the mapping is unit-tested).
* Organisation-level writes that a test may only make with an explicit opt-in: organisation settings, profile and logo, and writing location service definitions (the token needs a permission it lacks).
* Anything that needs an organisation setting the test organisation leaves off or pins: classic pipelines, variable group sharing, Packaging feature flags, project pipeline settings an organisation policy fixes.
* Anything that needs a self-hosted agent, a completed run, a secure file, a universal package or a deployment to read from.
* Anything that needs a TFVC project.
* The create paths of `betterado_project` and of resources that need a project of their own: the test organisation is at the service's project limit until about 2027-01-01.

### Known limits

* A read of a permissions resource straight after a write can lag on the service under parallel load. The permissions resources wait, up to their `timeouts` (10 minutes by default), until two reads agree and the effective result has caught up; a slow organisation can still exceed it, and the apply then fails with a timeout error instead of storing a stale value.
* The service deletes a team asynchronously, sometimes more than 20 minutes after the request. `betterado_team` waits up to 30 minutes for the team to be gone and then warns instead of failing.
* Six API items are blocked (a route that answers with a server error, routes that refuse every token, payloads or token formats documented nowhere). They are listed in the gap registry.
* The types that derive a service host from `org_service_url` (accounts, profile, organisation settings and others) need Azure DevOps Services. Azure DevOps Server (on-premises) is not supported by them and says so.
* State written by provider 0.2.0 or older is not readable for `betterado_release_definition` and `betterado_task_group`; state written by 2.x is read as it is.

### Upgrading from 2.0.2

**Read this first:** with `replace = true`, which is the default, the next apply that creates or updates one of the fourteen permissions resources that 2.0.2 already had (listed under "Behaviour on apply that changed") clears every permission the principal holds on that token that `permissions` does not name, including permissions set in the portal. 2.0.2 kept them. It is the one change in this release that can remove access without an error. A plan that will do this now shows a warning listing the permissions that will be cleared. To keep them, name them in `permissions` or set `replace = false`, which keeps every permission that is not named.

3.0.0 is a large release: most of it is new resources, new data sources and new attributes, which need no action. Existing resources also gained stricter validation, some plans change from replacement to in-place update or the reverse, and several apply errors that 2.0.2 swallowed are now reported. Before applying, run `terraform plan` against your existing state and read the list below for the resources you use. The release adds no state upgraders, so existing state is read as it is; where a schema shape changed, the section says so. Three types are removed (`betterado_extension_install`, `betterado_resource_authorization` and `betterado_serviceendpoint_azuredevops`); a configuration that still declares one fails until it is moved, and the first entries of "Configuration that is now rejected or must change" give the `moved` block for each.

#### Configuration that is now rejected or must change
* Every identifier that the provider parses as a UUID (`project_id` on the service endpoints and in the other areas, and the lookup ids of the data sources) is checked at plan time. A project name or a malformed id fails the plan with an error that names the attribute and the value (for `project_id`, use the id from `data.betterado_project`); 2.0.2 crashed the provider or failed at apply. A malformed id in state or on import is an error, not a crash. On a service endpoint, `project_id` accepts any UUID form and is sent in canonical form.
* The permissions resources (`betterado_area_permissions`, `betterado_build_definition_permissions`, `betterado_build_folder_permissions`, `betterado_git_permissions`, `betterado_iteration_permissions`, `betterado_library_permissions`, `betterado_project_permissions`, `betterado_release_definition_permissions`, `betterado_security_permissions`, `betterado_serviceendpoint_permissions`, `betterado_servicehook_permissions`, `betterado_tagging_permissions`, `betterado_variable_group_permissions`, `betterado_workitemquery_permissions` and `betterado_workitemtrackingprocess_process_permissions`): an empty `permissions` map is rejected at plan time. Name at least one permission (`notset` clears it), or remove the resource.
* `org_service_url` (the provider's organisation address): the types that derive a service host from it (accounts, profile, organisation settings and others) refuse an address with credentials, a port, a query string or a fragment, an organisation name Azure DevOps cannot have, or a host that is not Azure DevOps Services, each with its own message. `http://` is read as `https://`. Use `https://dev.azure.com/<organization>` or `https://<organization>.visualstudio.com`.
* `data.betterado_serviceendpoint_azurecr`, `data.betterado_serviceendpoint_azurerm`, `data.betterado_serviceendpoint_bitbucket`, `data.betterado_serviceendpoint_dockerregistry`, `data.betterado_serviceendpoint_github` and `data.betterado_serviceendpoint_sonarcloud`: exactly one of `service_endpoint_id` and `service_endpoint_name` is required, checked at plan time, and the lookup fails when the endpoint found is of another type. 2.0.2 answered a lookup of the wrong type.
* `data.betterado_accounts`: `member_id` must be a UUID (checked at plan time); it is an identity ID, not a graph subject descriptor.
* `betterado_agent_pool`: `name` must not be blank and `pool_type` must be `automation` or `deployment` (any letter case); both are checked at plan time. 2.0.2 accepted any string for both.
* `betterado_agent_queue`: exactly one of `name` and `agent_pool_id` is now required. 2.0.2 accepted both (and then failed with an inconsistent result) or neither (and sent an empty name). Set exactly one.
* `betterado_branch_policy_auto_reviewers`, `betterado_branch_policy_build_validation`, `betterado_branch_policy_comment_resolution`, `betterado_branch_policy_merge_types`, `betterado_branch_policy_min_reviewers`, `betterado_branch_policy_status_check` and `betterado_branch_policy_work_item_linking`: `settings.scope.match_type` must be `Exact`, `Prefix` or `DefaultBranch`, checked at plan time. 2.0.2 accepted any string.
* `betterado_build_definition`: in 2.0.2 `repository`, `variable`, `ci_trigger` and `pull_request_trigger`, and their nested `branch_filter`, `path_filter`, `override` and `forks`, were nested attributes written `repository = [{ ... }]`, and the block syntax the documentation showed was rejected with 'Unsupported block type'. In 3.0.0 they are blocks (`repository { ... }`) and the attribute syntax is no longer accepted. Rewrite those arguments as blocks. The stored state has the same shape and the resource has no state upgrader, so no state migration or re-import is needed.
* `betterado_check_approval`, `betterado_check_branch_control`, `betterado_check_business_hours` and `betterado_check_exclusive_lock`: `project_id` (UUID), `target_resource_id` (not blank), `target_resource_type` (one of the six resource types) and `timeout` are validated at plan time (1 to 43200 for approval and exclusive lock, 1 to 2147483647 for branch control and business hours). Branch control and business hours also require a non-empty `display_name`, and approval requires approvers to be UUIDs. Values that failed at apply in 2.0.2 now fail at plan.
* `betterado_check_required_template`: `project_id` must be a UUID, `target_resource_id` not blank, `target_resource_type` and `repository_type` valid values, at least one `required_template` block is required, and `repository_name`, `repository_ref` and `template_path` must not be empty.
* `betterado_check_rest_api`: schema validation is restored for `project_id`, `target_resource_id`, `target_resource_type`, `display_name`, `connected_service_name_selector`, `connected_service_name`, `method`, `completion_event`, `retry_interval` and `timeout`; values 2.0.2 passed through unchecked are now rejected at plan.
* `betterado_dashboard`: `name` must be 1 to 32 characters and not blank, and `project_id` and `team_id` must be UUIDs, checked at plan time.
* `betterado_deployment_group`: `project_id` must be a UUID and `name` not blank, checked at plan time.
* `data.betterado_descriptor`: `storage_key` must be a UUID (checked at plan time).
* `betterado_elastic_pool`: `name`, `service_endpoint_id`, `service_endpoint_scope`, `desired_idle`, `max_capacity` and `time_to_live_minutes` are validated at plan time; 2.0.2 first reported bad values at apply.
* `betterado_environment`: `project_id` must be a UUID and `name` must follow the Azure DevOps environment-name rules, checked at plan time.
* `data.betterado_environment`: exactly one of `environment_id` and `name` must be set, `project_id` must be a UUID and `name` not blank. 2.0.2 accepted a missing or doubled lookup key and returned an arbitrary environment.
* `betterado_environment_resource_kubernetes`: `project_id` and `service_endpoint_id` must be UUIDs and empty tags are rejected, checked at plan time.
* `betterado_extension`: an empty or whitespace-only `publisher_id` or `extension_id` is rejected at plan time.
* `betterado_extension_install`: removed. It managed the same installed extension as `betterado_extension` (one type per object). Replace the block with `betterado_extension` and add `moved { from = betterado_extension_install.<name>  to = betterado_extension.<name> }` (Terraform 1.8 or later); the extension is not uninstalled and nothing else changes. Older Terraform: `terraform state rm betterado_extension_install.<name>`, then `terraform import betterado_extension.<name> <publisher_id>/<extension_id>`.
* `betterado_feature_flag`: `scope_name` accepts only `project` (2.0.2 also documented `host`, which the service rejects), `scope_value` must be a project ID, and the two must be set together or both left out (both left out manages the organisation-wide state). `reason` is now computed only, so setting it is rejected; in 2.0.2 a configured value failed at apply with an inconsistent result.
* `betterado_feed`: `name` is validated at plan time: at most 64 characters, no whitespace, no leading underscore or period, no trailing period, none of the characters the service rejects. 2.0.2 only rejected a blank name.
* `betterado_git_permissions`: `branch_name` now requires `repository_id`, and `permissions` values are validated at plan time (allow, deny or notset).
* `betterado_git_repository`: a configuration with no `initialization` block is rejected at plan time; 2.0.2 accepted it, created the repository and waited up to ten minutes for a default branch. `name` must not be empty or start or end with whitespace, `default_branch` must be a full `refs/heads/...` ref and `initialization.service_connection_id` must be a UUID.
* `betterado_git_repository_branch`: `ref_branch`, `ref_tag` and `ref_commit_id` may not be combined, `ref_commit_id` must be a 40-character SHA-1 and `name` must not carry the `refs/heads/` prefix; all are rejected at plan time.
* `betterado_git_repository_file`: `file` and `branch` are validated at plan time, and `branch` must be a full `refs/heads/...` ref. `data.betterado_git_repository_file` requires exactly one of `branch`, `tag` and `commit_id`; in 2.0.2 setting both `branch` and `tag` was accepted and `branch` won.
* `betterado_group`: `scope` must be a UUID (2.0.2 only required it to be non-empty), `group_id` must be a UUID and `descriptor` a well-formed group descriptor, checked at plan time.
* `betterado_group_entitlement`, `betterado_service_principal_entitlement` and `betterado_user_entitlement`: `account_license_type` and `licensing_source` (and `msdn_license_type` and `rule_option` where the resource has them) are checked against the allowed values at plan time, in any letter case. 2.0.2 reported an invalid value only at apply.
* `data.betterado_group_membership`: `group_descriptor` may not be empty.
* `data.betterado_identity_group`: `name` must not be blank and `project_id` must be a UUID. `data.betterado_identity_groups`: `project_id` must be a UUID. `data.betterado_identity_user`: `search_filter` must be General, AccountName, DisplayName, MailAddress or LocalGroupName, and a blank name is rejected. All are checked at plan time.
* `betterado_notification_subscription`: `channel_type` accepts only `EmailHtml`, `EmailPlaintext`, `User` and `Group` (2.0.2 listed eleven values, the other seven of which the service refuses). `subscriber_id` must be an identity UUID. A `project_id` that is not a UUID is rejected, where 2.0.2 silently replaced it with the nil UUID.
* `betterado_pipeline`: a YAML pipeline without `yaml_path` or a repository is rejected at plan time.
* `betterado_pipeline_approval`: `approval_id`, `reassign_to` and `assigned_approver` must be UUIDs, checked at plan time.
* `data.betterado_profile`: `id` must be `me` or a profile GUID, and `avatar_url` is now computed only, so setting it is rejected (2.0.2 accepted it and overwrote it; the attribute holds base64 image data and is deprecated in favour of `avatar_base64`).
* `data.betterado_project`: exactly one of `name` and `project_id` is required, and `project_id` must be a UUID. A project name passed as `project_id`, which 2.0.2 accepted, is now rejected; use `name`.
* `betterado_release_definition`: new plan-time validation. `artifact.type` must be Build, Git, GitHub, TFVC, PackageManagement, GitHubRelease, AzureContainerRepository, DockerHub or Jenkins. `condition_type`, `phase_type`, `parallel_execution` type, `email_notification_type`, environment `trigger_type` and approval `execution_order` must be values the service accepts; `queue_depth_count` must be 0 or 1; approval `timeout_in_minutes` 0 to 525600; a workflow task `task_id` a UUID; a stage name not empty, `rank` at least 1, `days_to_release` 0 to 127 (1 to 127 for a stage schedule), `start_hours` 0 to 23 and `start_minutes` 0 to 59. The `parallel_execution` type is now `none`, `multiConfiguration` or `multiMachine`: the `noPar` value 2.0.2 documented is rejected, because the service turns it into `none`. `environment_options.publish_deployment_status_to_devops_project_settings` is deprecated and `true` is rejected (it never took effect).
* `betterado_resource_authorization`: removed. It was deprecated in 2.0.2. Replace the block with `betterado_pipeline_authorization` (`definition_id` becomes `pipeline_id`; `type` is required) and add `moved { from = betterado_resource_authorization.<name>  to = betterado_pipeline_authorization.<name> }` (Terraform 1.8 or later). A resource with `authorized = false`, an empty `type` or no organisation in its address cannot be carried and is refused with the steps to take. Older Terraform: `terraform state rm betterado_resource_authorization.<name>`, then `terraform import betterado_pipeline_authorization.<name> '<project_id>/queue/<queue_id>'` (for one pipeline, `'<project_id>/queue/<queue_id>;pipeline_id=<definition_id>'`; keep the quotes).
* `data.betterado_security_namespace`: exactly one of `id` and `name` must be set. `data.betterado_security_namespace_token`: exactly one of `namespace_id` and `namespace_name` must be set, checked at plan time.
* `betterado_serviceendpoint_azurecr`: `service_endpoint_authentication_scheme` is validated at plan time and an unsupported value is rejected.
* `data.betterado_serviceendpoint_azurecr`: the connection found, by id or by name, must now be of type `dockerregistry`, and connections the service has flagged as failed are now found. A lookup that pointed at a connection of another type, which 2.0.2 answered, now fails.
* `betterado_serviceendpoint_azuredevops`: removed. It was deprecated in 2.0.2. Replace the block with `betterado_serviceendpoint_runpipeline` (`org_url` becomes `organization_name`; the token moves into `auth_personal`) and add `moved { from = betterado_serviceendpoint_azuredevops.<name>  to = betterado_serviceendpoint_runpipeline.<name> }` (Terraform 1.8 or later); the token is carried over. Older Terraform: `terraform state rm betterado_serviceendpoint_azuredevops.<name>`, then `terraform import betterado_serviceendpoint_runpipeline.<name> <project_id>/<service_endpoint_id>`. The run pipeline type needs the extension that contributes the endpoint type, so this move has not been run against a live organisation.
* `betterado_serviceendpoint_externaltfs`: `auth_personal` is a block again (`auth_personal { ... }`) where 2.0.2 made it a nested attribute (`auth_personal = [{ ... }]`), so the documented block syntax was rejected; the attribute syntax is no longer accepted. Exactly one of `auth_personal` and the new `auth_basic` block is required. State has the same shape; no state migration is needed.
* `data.betterado_serviceendpoint_generic_v2`: exactly one of `id` and `name` is required, checked at plan time. `data.betterado_serviceendpoint_npm`: exactly one of `service_endpoint_id` and `service_endpoint_name` is required, and only npm endpoints are looked up.
* `betterado_serviceendpoint_github`: exactly one way of authenticating is now required (`personal_access_token`, `oauth_configuration_id`, `installation_name`, or an `auth_personal` or `auth_oauth` block). 2.0.2 accepted a configuration with none and created an endpoint with an empty GitHub App scheme.
* `betterado_serviceendpoint_github_enterprise`: a configuration with no authentication method is rejected at plan time; 2.0.2 created an endpoint with an unsupported InstallationToken scheme.
* `betterado_serviceendpoint_kubernetes`: `authorization_type` is validated and the matching `azure_subscription`, `kubeconfig` or `service_account` block is required, checked at plan time.
* `betterado_serviceendpoint_maven`: exactly one `authentication_token` or `authentication_basic` block is required, checked at validate time instead of at apply.
* `betterado_serviceendpoint_nuget`: exactly one of `api_key`, `personal_access_token` or `username` with `password` is required, checked at plan time.
* `betterado_serviceendpoint_openshift` (`auth_token.token` and `auth_none.kube_config`) and the provider argument `oidc_request_token` are now sensitive. They were not in 2.0.2. An `output` or other expression that exposes one of these values must now be marked `sensitive = true`. Nothing changes in state.
* `betterado_serviceendpoint_servicefabric`: exactly one authentication block must be set, `server_certificate_lookup` must be `Thumbprint` or `CommonName`, and the thumbprint or common name matching the lookup must be set (and the other not), checked at plan time.
* `betterado_servicehook_storage_queue_pipelines`: exactly one event block is now required (2.0.2 accepted none and sent an empty event type), and `queue_name`, `account_name`, `visi_timeout` and `ttl` are checked against the service limits at plan time.
* `betterado_servicehook_webhook_tfs`: a configuration with no event block is rejected at plan time (exactly one is required). The nested `project_id` of `repository_created`, `service_connection_created` and `service_connection_updated` must equal the top-level `project_id`. `repository_id` must be a UUID; `build_status`, `merge_result` and `notification_type` are checked against the allowed values; `basic_auth_username`, `basic_auth_password` and `http_headers` names and values are length and character checked; `tfvc_checkin.path` must start with `$/` and `work_item_commented.comment_pattern` is checked.
* `betterado_task_group`: `category`, `friendly_name` and input names may not be empty or whitespace, and `name`, `project_id`, `task` (at least one) and `version` (exactly one) are validated at plan time. `data.betterado_task_group`: `id` must be a UUID and `project_id` is validated.
* `betterado_team`: `description` over 256 characters and whitespace-only `administrators` or `members` elements are rejected at plan time instead of at apply.
* `betterado_test_configuration`: `name` must not be empty, blank or over 256 characters.
* `betterado_test_plan`: `start_date` and `end_date` must be RFC 3339 (2.0.2 silently dropped an unparsable date), `end_date` may not be before `start_date` and `name` may not be blank.
* `betterado_test_suite`: `name` must not be blank or over 255 characters, `plan_id` and `parent_suite_id` are validated (a non-numeric `parent_suite_id` was silently ignored in 2.0.2 and is now an error), and the combination of `suite_type` with `query_string` and `requirement_id` is checked.
* `betterado_test_variable`: `name` must not be blank or over 256 characters; `allowed_values` must be unique ignoring case with each value at most 256 characters.
* `data.betterado_users`: `principal_name` combined with `origin` or `origin_id` is rejected at plan time; 2.0.2 silently combined the filters.
* `betterado_variable_group`: in 2.0.2 `variable` was a required list attribute (`variable = [{ name = ... }]`); in 3.0.0 it is a block (`variable { ... }`, at least one) and the attribute syntax is no longer accepted. `key_vault` stays a list attribute. State has the same shape and there is no state upgrader for it. Plan-time validation is added: `project_id` and `key_vault.service_endpoint_id` must be UUIDs, `name` and `key_vault.name` not blank, at most one `key_vault`, and `value`, `secret_value` and `is_secret` cannot be combined with `key_vault` or with each other.
* `data.betterado_variable_group`: `project_id` must be a UUID, `name` not blank, and exactly one of `name` and `variable_group_id` is required.
* `betterado_variable_group_variable`: `project_id` must be a UUID, `variable_group_id` a numeric id and `name` not empty, and exactly one of `value` and `secret_value` is required, checked at plan time.
* `betterado_wiki`: `project_id`, `repository_id` and `name` are validated at plan time. A `codeWiki` must set `repository_id`, `mapped_path` and `version` (or `versions`), and a `projectWiki` may set none of them.
* `betterado_workitem`: `additional_fields_json` must be a JSON object and each tag must contain no semicolon, be trimmed and be unique ignoring case.
* `betterado_workitemquery`: `wiql` is validated against the service at plan time, so a configuration with invalid WIQL now fails at plan.
* `betterado_workitemtracking_field`: `is_picklist_suggested` without `picklist_id` is rejected at plan time.

#### Plans that differ with an unchanged configuration
* `betterado_branch_policy_auto_reviewers`, `betterado_branch_policy_build_validation`, `betterado_branch_policy_comment_resolution`, `betterado_branch_policy_merge_types`, `betterado_branch_policy_min_reviewers`, `betterado_branch_policy_status_check` and `betterado_branch_policy_work_item_linking`: `settings.scope.match_type` now defaults to `Exact`; in 2.0.2 it was computed from the service. A policy that has another match type in the service while the configuration leaves `match_type` out now plans a change to `Exact`. Set the value explicitly.
* `betterado_build_definition`: `badge_enabled` is new and defaults to `false`, so a definition whose status badge is on in the service plans a change unless you set `badge_enabled = true`.
* `betterado_check_approval` now defaults `execution_order` to `anyOrder` and `blocked_approvers` to an empty list, and `betterado_check_exclusive_lock` defaults `lock_behavior` to `sequential`. A check changed to another value in the service, with the argument left out of the configuration, plans a change back to the default.
* `betterado_elastic_pool`: `project_id` is create-only; changing it now plans a replacement. In 2.0.2 the new value was recorded in state without being applied.
* `betterado_feed`: renaming a feed now updates it in place. In 2.0.2 a changed `name` planned a replacement, which destroyed the feed and soft-deleted its packages.
* `betterado_git_permissions`: `main` and `refs/heads/main` in `branch_name` no longer force a replacement.
* `betterado_git_repository`: a repository that is not a fork keeps the `parent_repository_id` you configured (2.0.2 made you write a placeholder) and the plan warns that it is ignored; it plans no replacement. A replacement is planned only when the fork relationship changes: a fork's `parent_repository_id` changes, or a repository becomes a fork. The value is refreshed from the service (an imported fork reports its parent).
* `betterado_git_repository_branch`: the new `is_locked` defaults to `false`, so a branch locked outside Terraform plans an unlock unless you set `is_locked = true`.
* `betterado_group`: renaming or re-describing a group now updates it in place. In 2.0.2 the computed `origin_id` and `mail` forced a replacement.
* `betterado_notification_subscription`: changing `subscriber_id` or `subscription_type` now plans a replacement (2.0.2 planned an update that failed with an inconsistent result). A subscription with a `channel_address` on a Group channel plans one update after upgrading, with no replacement: 2.0.2 sent the address without `useCustomAddress`, so the service never kept it. One apply settles it.
* `betterado_pipeline`: `yaml_path` can be changed in place; in 2.0.2 a change forced a replacement. `yaml_path` and `repo_id` are read back from the service, so a change made outside Terraform now shows as a diff.
* `betterado_project`: `description` now defaults to an empty string and `visibility` to `private`; in 2.0.2 both were computed and kept the service's value when left out. Removing either from the configuration now resets it, and a project made public or given a description outside Terraform plans a change if the configuration omits them. Set both explicitly if you want to keep them.
* `betterado_release_definition`: in `cd_artifact_trigger`, `use_build_definition_branch` and `create_release_on_build_tagging` no longer have a static default of `false` (they are optional and computed), so a value left out of the configuration follows the service instead of being forced to `false`; and `tag_filter` and these two flags are now written to every branch filter, not only the first. Definition `tags` are now written through the tag route; the service ignored tags sent with the definition, so in 2.0.2 they were never stored and drift was never reported, and the first plan after upgrading can show tag changes.
* `betterado_security_permissions`: a `permissions` map holding only `notset` values no longer plans a recreation on every run.
* `betterado_securityrole_assignment`: changing `scope` or `identity_id` now plans a replacement; in 2.0.2 the change updated state and left the previous assignment behind. An explicit assignment removed outside Terraform while the role is still inherited is detected and planned for recreation.
* `betterado_serviceendpoint_azurecr`: changing `azurecr_spn_tenantid`, `azurecr_subscription_id` or `azurecr_subscription_name` (or the credentials) now plans a replacement; in 2.0.2 the update failed at apply because the service cannot change them. Only the name and description update in place.
* `betterado_serviceendpoint_azurerm`: `service_endpoint_authentication_scheme` is now read from the service on every refresh. A connection whose authentication scheme was changed outside Terraform (for example converted to workload identity federation) now plans a replacement. Before applying, compare `authorization["scheme"]` with `service_endpoint_authentication_scheme` in `terraform state show`; if they are equal, nothing changes.
* `betterado_serviceendpoint_kubernetes`: `azure_subscription` is now an ordered list block instead of a set block. The configuration syntax and the state are unchanged and no migration is needed. The block is now read back from the service on refresh, and changing a value in it that the service cannot update (`azure_environment`, `cluster_name`, `subscription_id`, `subscription_name`, `tenant_id`, `resourcegroup_id`, `namespace`, `cluster_admin`, `spn_id`) now plans a replacement instead of failing at apply, so a value changed outside Terraform plans a replacement too.
* `betterado_serviceendpoint_openshift` and `betterado_serviceendpoint_runpipeline`: `accept_untrusted_certs` and `certificate_authority_file` (OpenShift) and `organization_name` (run pipeline) are now read back from the service, so a change made outside Terraform shows as a diff. This has not been checked against a live organisation with endpoints created by 2.0.2, so review the first plan for a change you did not make.
* `betterado_serviceendpoint_servicefabric`: the server certificate lookup, thumbprint, common name, user name, `unsecured` and `cluster_spn` are now read back from the service, so a change made outside Terraform shows as a diff. A connection that was not changed outside Terraform is not expected to show one.
* `betterado_servicehook_webhook_tfs`: `status` is new and defaults to `enabled`. A subscription the service disabled or put on probation shows as a change back to `enabled`.
* `betterado_task_group`: leaving `version` out of the configuration no longer shows an update on every plan.
* `betterado_team_administrators` and `betterado_team_members` (add mode): 2.0.2 kept a managed administrator or member in state even when the service no longer listed it. 3.0.0 reports the real list, so a managed administrator or member that is missing (removed, deactivated, or listed by the service under a different spelling of the descriptor) is planned to be added again on the first plan.
* `betterado_test_suite`: changing `parent_suite_id` now moves the suite in place; in 2.0.2 it planned a replacement, which lost the suite's test cases.
* `betterado_wiki`: changing `mapped_path` or `repository_id` now plans a replacement; in 2.0.2 it planned an in-place update that failed with an inconsistent result. `betterado_wiki_page`: changing `version` now plans a replacement.
* `betterado_workitem`: changing `type` now updates the work item in place; in 2.0.2 it planned a replacement. A description or parent removed outside Terraform now shows as a diff.
* `betterado_workitemquery`: changing `parent_id` or `area` now moves the query in place; in 2.0.2 it planned a replacement. `wiql`, `parent_id` and `area` are read back, so a query edited or moved in the portal now shows as a diff. `betterado_workitemquery_folder`: changing `name`, `parent_id` or `area` now renames or moves the folder in place, keeping its id and queries; in 2.0.2 it planned a replacement.
* `betterado_workitemtrackingprocess_field`: `allow_groups` is now write-only (the API never returns it). It is no longer stored in state, and a change to `allow_groups` alone no longer triggers an update.
* `betterado_workitemtrackingprocess_group`: changing the `control` list now plans a replacement of the group (the group update API cannot change controls). In 2.0.2 the change was ignored or failed the consistency check after apply.

#### Behaviour on apply that changed
* **Waits.** Every wait, poll and settle in the provider uses one helper. No wait got shorter: every bound above the helper's 60 second default keeps its 2.0.2 value (group membership sync 60 minutes, variable group create 10 minutes, agent pool delete 5 minutes, and the rest). A wait that had no bound is now bounded at 60 seconds and fails with a timeout error that names what it waited for. A fatal error ends a wait at once. Reads that must agree before state is written (the identity and feed-id data sources, feed upstreaming behaviour and group membership) wait for two or three matching reads. `betterado_variable_group` delete retries a 429 or 5xx answer and treats only a 404 or 400 as gone.
* **Request context.** Every API call uses the context of the operation it serves: Ctrl-C stops the request in flight, and a resource's `timeouts` bound every call. A failed create's cleanup (a half-made secure file or git repository) still runs after Ctrl-C, bounded to 30 seconds.
* **Request timeout.** Every HTTP request the provider sends is bounded at 10 minutes, from the first byte sent to the last byte of the response read: the SDK clients, the clients of the other service hosts (location, feature management, vssps, audit, advanced security and the rest) and the hand-written ones. In 2.0.2 a call with no deadline on its context (a read of a resource with no `timeouts` block) waited for ever on a connection that stopped answering; it now fails with a timeout error. The bound is a fixed constant, not an attribute, and a shorter `timeouts` deadline still wins.
* `betterado_agent_cloud`: an update returns only once reads of the cloud show the written name, endpoints, acquisition timeout and maximum parallelism (up to 2 minutes, with a timeout error that names the attributes still different), so the refresh after an apply no longer plans the same update again when the service answers from a replica that has not caught up.
* **Not found.** Only a 404, or a 400 that says the project does not exist (VS800075), counts as gone. A 400 that says "or you do not have permission" (VS402806, VS1640142) is now an error everywhere: it no longer drops a resource from state and no longer makes a delete succeed. The work item process types keep reading their own answers for a deleted object.
* **Service endpoints (every `betterado_serviceendpoint_*` resource).** Deleting an endpoint that is already gone succeeds on every kind, and reading or deleting one whose project no longer exists removes it from state. A create that returns no id, or an update that returns no endpoint where state needs one, is an error diagnostic instead of a crash. `betterado_serviceendpoint_bitbucket` no longer assumes `UsernamePassword` when the service omits the scheme. Error messages read the same on every kind.
* `betterado_workitemtrackingprocess_group`: a group whose work item type was deleted outside Terraform is removed from state instead of failing the refresh.
* `data.betterado_accounts`: with a token that cannot read the accounts list (an organisation-scoped token), a `member_id` that is not the signed-in member used to return the connection's own organisation. It now fails with an error that lists what was tried. Without `member_id`, or with the signed-in member's own, the single organisation is still returned, with a warning.
* `betterado_area_permissions`, `betterado_build_definition_permissions`, `betterado_build_folder_permissions`, `betterado_git_permissions`, `betterado_iteration_permissions`, `betterado_library_permissions`, `betterado_project_permissions`, `betterado_release_definition_permissions`, `betterado_serviceendpoint_permissions`, `betterado_servicehook_permissions`, `betterado_tagging_permissions`, `betterado_variable_group_permissions`, `betterado_workitemquery_permissions` and `betterado_workitemtrackingprocess_process_permissions`: with `replace = true` (the default) the resource now clears every permission of the principal that `permissions` does not name; in 2.0.2 the unnamed ones were left as they were. See "Read this first" above. `replace = false` keeps them. `betterado_security_permissions` already behaved this way.
* `betterado_area_permissions`, `betterado_build_definition_permissions`, `betterado_build_folder_permissions`, `betterado_git_permissions`, `betterado_iteration_permissions`, `betterado_library_permissions`, `betterado_project_permissions`, `betterado_release_definition_permissions`, `betterado_serviceendpoint_permissions`, `betterado_servicehook_permissions`, `betterado_tagging_permissions`, `betterado_variable_group_permissions`, `betterado_workitemquery_permissions` and `betterado_workitemtrackingprocess_process_permissions`, together with `betterado_security_permissions`: if the service has not reported the written permissions within the wait, create, update and delete now fail with an error naming the permissions that did not appear. In 2.0.2 the provider polled for up to 60 minutes and then reported success. An optional `timeouts` block (create, update) bounds the wait; the default is 10 minutes for every type. Create, update and refresh also wait until the effective and inherited permissions agree with the written entry (two agreeing reads; roughly one extra second). Effective permissions are computed with deny winning over allow. Delete succeeds without a request when the principal is unknown or the token has no ACL, and only a real not-found counts as gone: a 400 about a missing permission is an error. UUIDs are lower-cased on import. `betterado_security_permissions` also no longer drops itself from state, or skips removal on destroy, when the principal lookup fails for a reason other than the principal not existing; the error is reported.
* `betterado_dashboard`: updating one attribute no longer blanks the description or overwrites widgets, and a read error other than 404 is reported instead of dropping the resource from state.
* `betterado_extension`: a read that fails with an authentication, server or network error is now reported; 2.0.2 removed the extension from state. Asking for a `version` other than the latest published one now fails with an error, because the service always installs the latest version.
* `data.betterado_feed`: a feed that does not exist now fails with 'Feed not found' instead of returning an empty data source.
* `betterado_group`: removing `description` from the configuration now clears it on the server (2.0.2 read the old value back), and a failed storage key lookup is reported instead of silently storing a null `group_id`. Removing a parent from `member_of` waits until the service stops listing it.
* `betterado_group_entitlement`: destroy now fails when the service reports the delete as failed, and importing an id that does not exist is refused.
* `data.betterado_identity_user`: the identity whose name equals the given name (case-insensitive) is selected under every `search_filter`, instead of the first partial hit, and several matches are an error.
* `betterado_notification_subscription`: `channel_address` and `filter_criteria` are now sent to the service and read back. In 2.0.2 they were dropped and the planned value echoed into state, so the service never held them; a subscription with either set can show a diff after upgrading, and the next apply writes the value.
* `data.betterado_notification_subscription`: a missing subscription, or an unconfigured provider, is now an error instead of an empty result.
* `data.betterado_pipeline`: a pipeline that does not exist is now an error instead of an empty result.
* `betterado_project`: create now polls the long-running operation with a delay and a timeout and reports a failed or cancelled operation (2.0.2 could loop without end). New optional `timeouts` block (`create`, `read`, `update`, `delete`) that bounds every API call of the operation: a wait inside it takes only what is left of the deadline. Creating a project from a process created in the same apply no longer fails with "No process template found"; the provider waits up to two minutes for the process to be listed.
* `betterado_feature_flag`: destroy writes back the state recorded when Terraform first managed the flag (`undefined` when none was set); 2.0.2 deleted the override. `betterado_project_features`: destroy restores the state each managed feature had when Terraform first managed it; 2.0.2 set the managed features to enabled. State written by 2.0.2 has no record, so destroy leaves the setting as it was written and warns. Every resource that manages a setting the service always has (the settings resources new in 3.0.0 included) adopts the value on create and puts it back on destroy.
* `betterado_project_pipeline_settings`: after a write the provider now polls for up to 45 seconds until the service reports the values it sent, and fails with an error naming any setting an organisation policy pins to another value; 2.0.2 stored the planned values without checking. For the fork and pull-request settings on private projects, which the service ignores, an unapplied setting is also an error. Destroy now restores the settings the project had when Terraform took the resource over; resources created before this release, and imported ones, leave the settings as they are.
* `betterado_release_folder`: new `force_destroy` (default `false`); destroying a folder that still holds release definitions is refused, listing them, because Azure DevOps deletes them with the folder.
* `data.betterado_security_namespace`: a name carried by more than one namespace now fails with the candidate ids instead of returning the first match. `data.betterado_security_namespace_token`: a missing required identifier (for example `project_id`) is an error instead of a malformed token, and `namespace_name` is matched case-insensitively.
* `data.betterado_service_principal`: the service principal whose name equals `display_name` is now picked before one that only contains it. If your configuration was bound to a longer-named principal because the service listed it first, it now binds to the exact one, and `descriptor`, `origin_id` and anything taken from them change.
* `betterado_serviceendpoint_*` (every service endpoint resource): create and update wait until the endpoint is ready and now report a failed operation status as an error. 2.0.2 reported success, for example for `betterado_serviceendpoint_azurerm` with the `PublishProfile` scheme or `betterado_serviceendpoint_kubernetes` with `AzureSubscription` authorisation and credentials the service rejects. The apply now fails with the service's message and the endpoint is tainted, so configurations that used placeholder credentials will fail.
* `betterado_serviceendpoint_azurerm`: `features { validate = true }` now tests the connection after create and update; 2.0.2 ignored it.
* `betterado_team`: the apply waits up to 60 seconds for the service to show the written name, description, members and administrators, and fails with a clear error if it does not. The name and description in state come from the create or update response, and a team's name, description and existence are read from the project's team list. `data.betterado_team` takes `name` and `description` from the same list, so it errors if the team is not listed. Deleting a team waits up to 30 minutes until the team reads as gone, then for its dashboards, and warns instead of failing if that runs out.
* `betterado_test_configuration`: a `values` map that cannot be converted is now an error; 2.0.2 sent empty values silently. `betterado_test_variable`: an unreadable `allowed_values` list is now an error instead of an empty list being sent.
* `data.betterado_variable_group`: a `name` lookup now matches the exact name and fails when no group, or more than one group, has it; 2.0.2 returned the first wildcard hit.
* `betterado_wiki`: creating a project wiki in a project that already has one now fails with an error; in 2.0.2 the provider renamed the existing wiki and later deleted it. Import it to manage it. A changed `version` is now sent to the service on update.
* `betterado_workitemquery`: a configured `is_public` that the service does not honour (it is derived from the area) is now reported as an error.
* `betterado_workitemtracking_field`: delete no longer treats VS402806 or VS402805 (a work item type still references the field) as 'already gone'; it retries and then reports the error. 2.0.2 reported a successful destroy that left the field behind.

#### Values in state and outputs that changed shape
* `data.betterado_accounts`: account fields the service omits are now null instead of empty strings.
* `betterado_area_permissions`, `betterado_build_definition_permissions`, `betterado_build_folder_permissions`, `betterado_git_permissions`, `betterado_iteration_permissions`, `betterado_library_permissions`, `betterado_project_permissions`, `betterado_release_definition_permissions`, `betterado_serviceendpoint_permissions`, `betterado_servicehook_permissions`, `betterado_tagging_permissions`, `betterado_variable_group_permissions`, `betterado_workitemquery_permissions` and `betterado_workitemtrackingprocess_process_permissions`, together with `betterado_security_permissions`: the permission values in state keep the spelling written in the configuration (`Allow`, `DENY`). 2.0.2 stored the service's lower-case value, so any value not in lower case showed a permanent diff. Configurations already in lower case are unaffected.
* `data.betterado_build_definition`: `ci_trigger` and `pull_request_trigger` were always empty lists in 2.0.2 and now reflect the definition; `agent_specification` was always empty and now holds the service's value; `repository.yml_path` now holds the pipeline YAML file name; `schedules` was always empty, and its `days_to_build` changes from a string to a set of day names with `branch_filter` a list. Expressions that relied on the empty values need review.
* `betterado_build_folder`: `id` is now `<project_id>/<path>` instead of the project id shared by every folder of a project. There is no state upgrader; the id is rewritten on the next refresh, and `path` is used to pick the folder.
* `data.betterado_serviceendpoint_github`: `description` is an empty string instead of null when the endpoint has none.
* `data.betterado_client_config`: `owner_id`, `tenant_id` and `status` are null instead of empty strings when the service omits them.
* `betterado_feed_permission`: `id` is now derived (`<feed_id>/<identity_descriptor>`, with the project id prefixed for project feeds) instead of a random value. Legacy ids are migrated on the next refresh.
* `data.betterado_git_repositories`: with a `name` filter and no project, a name that matches nothing now returns an empty list; 2.0.2 returned every repository.
* `data.betterado_identity_groups`: `id` is derived from `project_id` instead of being a new random value on every read.
* `data.betterado_pipeline_approvals`: `pipeline_run_id` now actually filters the result (the service ignored the parameter in 2.0.2, so every approval of the project came back), and is optional and validated as a positive integer. `comment` is read from the approval steps instead of always being empty, and `approved_by_id`, `comment` and `instructions` are null rather than empty strings when unset. `id` is `<project_id>/<pipeline_run_id>` as before when `pipeline_run_id` is set, and `<project_id>` when it is left out.
* `data.betterado_release_definition`: a lookup by name asks the service for an exact match and reads every page, so a name that is a prefix of other names, or exists in several folders, is resolved correctly instead of returning the first hit. `data.betterado_release_definitions` reads every page; 2.0.2 truncated the list at the first page.
* `data.betterado_securityrole_definitions`: `id` is derived from `scope` instead of a new random value on every read.
* `data.betterado_serviceendpoint_generic_v2`: `authorization_parameters` is now sensitive, so an output or expression that uses it must be marked `sensitive = true`.
* `betterado_servicehook_storage_queue_pipelines`: `account_key` stays null after an import instead of becoming an empty string.
* `data.betterado_teams`: `top` is now an input only and no longer computed; with it unset every team is returned instead of silently stopping at 100. Without `project_id` the organisation's teams are listed in one call.
* `data.betterado_test_run`: `failed_tests` now counts the results whose outcome is Failed; 2.0.2 reported the run's unanalysed-failure count, which under-reported. That count is now `unanalyzed_tests`.
* `data.betterado_variable_group`: `allow_access` now reflects the group's pipeline authorisation; 2.0.2 always returned `false`.

FEATURES:

* **New Data Source:** `betterado_wiki` looks a wiki up by project and name or ID
* **New Data Source:** `betterado_wiki_page` reads a wiki page by path or id, with its content, ETag, order, flags and sub-page tree
* `betterado_wiki_page` supports import using `<project_id>/<wiki_id>/<page_id>`
* **New Resource:** `betterado_wiki_attachment` uploads a file to a wiki's `.attachments` folder; read and delete go through the wiki's backing git repository
* **New Data Source:** `betterado_wikis` lists the wikis (project wiki and code wikis) of a project
* **New Data Source:** `betterado_wiki_pages` lists the ids and paths of all pages of a wiki, following the service's continuation token
* **New Data Source:** `betterado_securityrole_assignments` lists the role assignments (identity, role, access) of a resource within a security role scope.
* `betterado_project` accepts `abbreviation` and exports `state`, `revision`, `last_update_time`, `default_team_id`, `default_team_name`, `web_url` and `default_team_image_url`.
* `data.betterado_project` exports `abbreviation`, `state`, `revision`, `last_update_time`, `default_team_id`, `default_team_name`, `web_url` and `default_team_image_url`.
* **New Data Source:** `betterado_serviceendpoint_generic`
* **New Data Source:** `betterado_serviceendpoint_checkmarx_sca`
* **New Data Source:** `betterado_serviceendpoint_dynamics_lifecycle_services`
* `betterado_securityrole_assignment` can now be imported using `<scope>/<resource_id>/<identity_id>`.
* `betterado_build_definition` gains the `build_completion_trigger` block (`definition_id`, `requires_successful_build`, `branch_filter`) and the `gated_check_in_trigger` block (`path_filter`, `run_continuous_integration`, `use_workspace_mappings`) for TFVC repositories; `repository.repo_type` accepts `TfsVersionControl`.
* **New Data Source:** `betterado_workitemtrackingprocess_list` reads a picklist by id.
* **New Data Source:** `betterado_workitemtrackingprocess_lists` lists the picklists of the organisation.
* **New Data Source:** `betterado_workitemtrackingprocess_rules` reads the rules, system rules included, of a work item type in a process.
* **New Data Source:** `betterado_workitemtrackingprocess_states` reads the states, system states included, of a work item type in a process.
* **New Data Source:** `betterado_workitemtrackingprocess_process_field` reads one field of a process's field catalogue by reference name.
* betterado_group can be imported by descriptor.
* data betterado_variable_group: look a group up by `variable_group_id` as an alternative to `name` (exactly one is required).
* resource/betterado_agent_pool: new optional `agent_cloud_id`, `auto_size`, `options` and `metadata` arguments and computed `owner`, `created_by`, `created_on`, `is_hosted`, `is_legacy`, `size`, `target_size`, `scope` and `properties` attributes.
* data source/betterado_agent_pool: look a pool up by `pool_id` as well as by `name`, and return `agent_cloud_id`, `auto_size`, `options`, `owner`, `created_by`, `created_on`, `is_hosted`, `is_legacy`, `size`, `target_size`, `scope` and `properties`.
* resource/betterado_serviceendpoint_azurecr: support `terraform import` by `<project_id>/<service_endpoint_id>`.
* resource/betterado_serviceendpoint_azurecr: add a `credentials` block (`serviceprincipalid`, `serviceprincipalkey`, `serviceprincipalcertificate`) to create a connection with a service principal you supply.
* resource/betterado_serviceendpoint_azurecr: support the `ManagedServiceIdentity` authentication scheme.
* `betterado_build_definition` gains the `jobs` block to define a classic designer pipeline: jobs with `name`, `ref_name`, `condition`, `job_timeout_in_minutes`, `job_cancel_timeout_in_minutes`, `job_authorization_scope`, `variables`, `dependencies` (`scope`, `event`), a `target` (`type`, `agent_specification`, `allow_scripts_auth_access_option`, `demands`, `execution_options`, `queue`, `server_execution_options_type`) and `steps` (task, condition, inputs, environment, timeouts, retries). Azure DevOps organisations that disable classic build pipelines refuse such definitions.
* `betterado_build_definition` gains the `option` block (classic build options with `definition_id`, `enabled`, `inputs`), the `process_parameters` block (`inputs`, `source_definitions`, `data_source_bindings`) and the `retention_rule` block for classic pipelines (`branches`, `artifacts`, `artifact_types_to_delete`, `days_to_keep`, `minimum_to_keep`, `delete_build_record`, `delete_test_results`).
* betterado_build_definition gains the `schedules` block (scheduled build triggers: `days_to_build`, `start_hours`, `start_minutes`, `time_zone_id`, `schedule_only_with_changes`, `branch_filter`, computed `schedule_job_id`).
* betterado_build_definition gains `tags` and `variable_groups`.
* betterado_build_definition exports the computed `uri`, `type`, `web_url` and `yaml_errors`.
* data.betterado_build_definition can look a definition up by `definition_id` as an alternative to `name`.
* Add the `betterado_branch_policy_min_reviewers` data source, which reads one Minimum number of reviewers policy configuration by project and ID.
* **New Data Source**: `betterado_branch_policy_status_check` reads a status check branch policy configuration by project and policy id.
* New data source `betterado_repository_policy_max_file_size` reads one File size restriction policy configuration.
* Add the `betterado_branch_policy_auto_reviewers` data source, which reads one Required reviewers policy configuration by project and ID.
* New data source `betterado_branch_policy_build_validation` reads a Build validation branch policy configuration by project and id.
* **New Data Source:** `betterado_branch_policy_comment_resolution`
* New data source `betterado_branch_policy_merge_types` reads a Require a merge strategy branch policy.
* **New Data Source:** `betterado_branch_policy_work_item_linking`
* New data source `betterado_repository_policy_case_enforcement` reads one Git repository settings policy configuration.
* New data source `betterado_repository_policy_author_email_pattern` reads one Commit author email validation policy configuration.
* New data source `betterado_repository_policy_file_path_pattern` reads a File name restriction policy configuration.
* **New Data Source:** `betterado_repository_policy_max_path_length`
* new data source betterado_repository_policy_reserved_names
* **New Data Source:** `betterado_policy_types` lists the policy types available in a project
* **New Data Source:** `betterado_policy_type` reads one policy type by ID
* **New Data Source:** `betterado_policy_configurations` lists a project's policy configurations, optionally filtered by policy type or scope, including those created outside Terraform
* New data source betterado_project_pipeline_settings reads the pipeline general settings of a project.
* **New Data Source:** `betterado_projects_properties` reads the properties of one or more projects in a single call, optionally filtered by name with wildcards.
* New data source `betterado_project_features` reads whether boards, repositories, pipelines, testplans and artifacts are enabled on a project.
* **New Data Source:** `betterado_team_members` lists the members of a team with display name, unique name, id, descriptor and team-admin flag.
* **New Resource:** `betterado_project_properties` manages custom key/value properties of a project.
* **New Data Source:** `betterado_project_properties` reads the properties of a project, with an optional `keys` filter.
* **New Data Source:** `betterado_project_tags` reads the tags of a project.
* **New Data Source:** `betterado_project_settings` reads a project's settings (admin message).
* **New Data Source:** `betterado_project_collection` reads a project collection by id or name.
* **New Data Source:** `betterado_project_collections` lists the organization's project collections.
* **New Data Source:** `betterado_connected_services` lists a project's legacy connected services, optionally by kind.
* **New Resource:** `betterado_project_avatar` sets and removes a project's avatar image.
* **New Resource:** `betterado_connected_service` manages a project's legacy connected service (Azure DevOps has no delete route: destroy removes it from state only, with a warning).
* **New Data Source:** `betterado_project_history` reads the revision history of the organisation's projects, optionally from a `min_revision`.
* **New Resource:** `betterado_proxy` manages a proxy registration, keyed by its URL.
* **New Data Source:** `betterado_proxies` lists the organisation's proxy registrations.
* **New Resource:** `betterado_tag_definition` manages a Tagging-service tag definition of a project (name, active), with import.
* **New Data Source:** `betterado_tag_definitions` lists the tag definitions of a project, optionally with the inactive ones.
* **New Resource:** `betterado_workitemtrackingprocess_behavior` manages a custom backlog-level behavior of an inherited process (name, colour, parent behavior, reference name; import by `<process_id>/<reference_name>`).
* **New Data Source:** `betterado_workitemtrackingprocess_behavior` reads a system or custom behavior of a process, with its colour, rank, customization, parent and fields.
* `betterado_workitemtrackingprocess_page` accepts `is_contribution` and `contribution` for extension-contributed pages.
* New data source `betterado_workitemtrackingprocess_rule` reads one work item type rule, including system rules.
* New data source `betterado_workitemtrackingprocess_behaviors` lists the behaviors of a process, system behaviors included, with `abstract`, `overridden`, `custom`, `icon` and `fields` from the process admin route.
* new data source betterado_workitemtrackingprocess_field reads a field as assigned to a work item type of a process.
* **New Resource:** `betterado_workitemtrackingprocess_workitemtype_behavior` (associate a work item type with a backlog behavior and mark it the default)
* **New Data Source:** `betterado_workitemtrackingprocess_workitemtype_behavior`
* New data source `betterado_workitemtrackingprocess_process_fields` lists every field (reference name, name, type, description, `is_identity`, `is_locked`, url) of a process.
* **New Resource:** `betterado_workitemtrackingprocess_inherited_workitemtype` customizes the color, description, icon and enabled flag of a system or inherited work item type of a derived process
* **New Data Source:** `betterado_workitemtrackingprocess_state` reads one work item state by id or name
* **New Data Source:** `betterado_workitemtrackingprocess_layout` reads the form layout (pages, sections, groups, controls, system controls, extensions) of a work item type, system types included
* **New Data Source:** `betterado_workitemtrackingprocess_fields` lists the fields of a work item type
* **New Data Source:** `betterado_workitemtrackingprocess_system_controls` lists the edited system controls of a work item type in a process.
* **New Data Source:** `betterado_workitemtrackingprocess_workitemtype_behaviors` lists the backlog behaviors a work item type of a process is associated with.
* **New Resource:** `betterado_git_pull_request` manages a pull request: source and target branch, title, description, draft state, status (active, abandoned, completed), auto-complete, completion options, labels; destroying it abandons the pull request; computed artifact_id, created_by, creation_date, closed_by, closed_date, commit_ids, has_multiple_merge_bases, last_merge_commit_id.
* **New Data Source:** `betterado_git_pull_request` reads a pull request by repository and ID, or by ID alone, with its labels, work items, properties, merge fields and reviewers.
* `betterado_git_repository_file` resource: new `content_base64` (binary files) and `content_template` (create from a gitignore/readme server template); `content` is now optional (exactly one of the three).
* `betterado_git_repository_file` data source: new `commit_id` input to read a file at a commit; `commit_id` is also the resolved commit when branch or tag is used.
* New data source `betterado_git_repository_branch` reads one branch: tip commit, lock state, creator and commit statuses.
* `betterado_git_repository_branch` gains `is_locked` (lock or unlock a branch in place; a locked branch is unlocked before it is deleted) and the computed `locked_by`, `creator`, `statuses`, `last_commit_comment`, `last_commit_author` and `last_commit_committer`.
* **New Resource:** `betterado_git_repository_tag` manages a lightweight or annotated tag of a Git repository
* **New Data Source:** `betterado_git_repository_tag` reads a tag of a Git repository and the commit it resolves to
* **New Data Source:** `betterado_git_commit`
* **New Data Source:** `betterado_git_commit_changes`
* **New Data Source:** `betterado_git_commit_statuses`
* **New Resource:** `betterado_git_repository_limited_ref_criteria`
* **New Data Source:** `betterado_git_repository_limited_ref_criteria`
* **New Data Source:** `betterado_git_repository_forks`
* **New Data Source:** `betterado_git_repository_items`
* **New Data Source:** `betterado_git_repository_refs`
* **New Data Source:** `betterado_git_repository_tree`
* **New Data Source:** `betterado_git_templates`
* New resource `betterado_feed_package_version_promotion` promotes an npm, NuGet, Maven, PyPI or Universal package version into an Artifacts feed view; the service cannot remove a version from a view, so destroying the resource leaves the version in the view.
* New data source `betterado_feed_retention_policy` reads the retention policy of an Artifacts feed.
* **New Resource:** `betterado_feed_view`
* **New Data Source:** `betterado_feed_view`
* **New Data Source:** `betterado_deleted_feeds`
* **New Resource:** `betterado_feed_global_permission`
* **New Data Source:** `betterado_feed_global_permissions`
* **New Resource:** `betterado_feed_package_upstreaming_behavior` (npm, NuGet, Maven, PyPI, Cargo)
* **New Data Source:** `betterado_feed_package_upstreaming_behavior`
* **New Resource:** `betterado_feed_cargo_package_version_yank`
* New data source `betterado_feed_ids` listing the id, name and project of every Artifacts feed in the organisation or a project.
* New data source `betterado_feed_package` reading one feed package by id, or by name and protocol, with its versions and view membership.
* New data sources `betterado_feed_npm_package_version`, `betterado_feed_nuget_package_version` and `betterado_feed_maven_package_version` reading protocol-specific package version state (deprecation, listing, deletion dates, upstream source chain).
* New resource `betterado_feed_npm_package_dist_tag` managing an npm dist-tag of a package version in a feed.
* **New Resource:** `betterado_feed_package_version_deprecation` (set, change and remove the deprecation message of an npm package version in an Artifacts feed)
* **New Resource:** `betterado_feed_package_version_listing` (list or unlist a NuGet package version in an Artifacts feed)
* **New Data Source:** `betterado_feed_packages` (list the packages of an Artifacts feed)
* **New Data Source:** `betterado_feed_package_versions` (list the versions of a package in an Artifacts feed)
* **New Data Source:** `betterado_feed_package_version` (read one package version by id or version string)
* **New Data Source:** `betterado_feed_package_version_provenance` (read where a package version came from)
* New data source `betterado_feed_permissions` lists the permissions set on an Artifacts feed.
* New data source `betterado_feed_pypi_package_version` reads the PyPI-specific state of a package version (deletion dates, source chain).
* New data sources `betterado_feed_recycle_bin_package`, `betterado_feed_recycle_bin_package_version` and `betterado_feed_recycle_bin_package_versions` read deleted packages and versions from a feed's recycle bin, including their scheduled permanent deletion date.
* **New Data Source:** `betterado_feeds` lists the Azure Artifacts feeds of a project or of the organisation, optionally filtered by the caller's role
* **New Data Source:** `betterado_feed_views` lists the views of a feed, including the Local, Prerelease and Release views
* **New Data Source:** `betterado_feed_recycle_bin_packages` lists the packages in a feed's recycle bin
* **New Data Source:** `betterado_feed_universal_package_metadata` reads the manifest id, super-root id and size of a Universal Package version
* **New Data Source:** `betterado_feed_universal_package_version` reads a Universal Package version with its deletion dates
* data source betterado_workitem reads an existing work item by id.
* betterado_workitem gains assigned_to, a relation set (related, child, successor, hyperlink and artifact links), an attachment set (file uploads), destroy_on_delete, bypass_rules and suppress_notifications.
* **New Data Source**: `betterado_workitemquery` reads a work item query by id or path.
* New data source `betterado_workitemquery_folder` reads a work item query folder by id or path, including its children.
* **New Resource:** `betterado_area` manages an area (classification node): create, rename and move in place, delete (work items are reclassified to the root area), import by `<project_id>/<area path>`.
* **New Resource:** `betterado_iteration` manages an iteration (sprint path) with optional `start_date` and `finish_date`; rename and move keep the same node; import by `<project_id>/<path>`.
* New data source `betterado_workitemtracking_field` reads a work item field (built-in or custom) by reference name.
* **New Resource:** `betterado_workitem_tag` renames and deletes a work item tag definition (create adopts the tag a work item produced)
* **New Data Source:** `betterado_workitem_tag` reads a work item tag definition by name or ID
* **New Resource:** `betterado_workitem_template` manages a team work item template (name, description, work item type, field defaults)
* **New Data Source:** `betterado_workitem_template` reads a team work item template by ID
* **New Data Source:** `betterado_classification_nodes` reads a project's root classification nodes or nodes by integer ID
* **New Data Source:** `betterado_workitem_artifact_link_types` reads the outbound artifact link types of work item tracking
* **New Data Source:** `betterado_boards_github_connections` lists the Azure Boards GitHub connections of a project
* **New Data Source:** `betterado_boards_github_connection_repos` lists the repositories attached to an Azure Boards GitHub connection
* **New Resource:** `betterado_boards_github_connection_repos` attaches GitHub repositories to an Azure Boards GitHub connection
* **New Data Source:** `betterado_workitem_icons`
* **New Data Source:** `betterado_workitem_recyclebin`
* **New Data Source:** `betterado_workitem_relation_types`
* **New Data Source:** `betterado_workitem_tags`
* **New Data Source:** `betterado_workitem_templates`
* **New Data Source:** `betterado_workitem_type`
* New data source `betterado_workitem_types` lists the work item types of a project.
* New data sources `betterado_workitem_type_categories` and `betterado_workitem_type_category` read the work item type categories of a project.
* New data source `betterado_workitem_type_states` reads the states, colours and categories of a work item type.
* New data source `betterado_workitem_type_fields` reads the fields of a work item type with required flag, help text, default value, allowed values and dependent fields.
* New data source `betterado_workitem_type_colors_icons` reads the colours, icons and state colours of every work item type of a project.
* **New Data Source:** `betterado_workitemqueries` lists the work item query hierarchy of a project, searches queries by name, or reads queries by id
* **New Data Source:** `betterado_workitems` reads work items by id, by WIQL or by a saved query
* **New Data Source:** `betterado_workitemtracking_fields` lists the work item fields of the organization or a project
* **New Data Source:** `betterado_workitemtracking_field_allowed_values` reads the allowed values of a field for a work item type
* `betterado_notification_subscription` can be imported by subscription id.
* New data source `betterado_notification_event_type` reads one notification event type (category, publisher, roles, supported scopes, fields with their operators and values).
* **New Data Source:** `betterado_notification_subscription_templates` reads the subscription templates Azure DevOps defines: filter, event type, criteria and the embedded event type details.
* **New Resource:** `betterado_notification_subscription_diagnostics` manages the delivery and evaluation tracing switches of a notification subscription
* **New Data Source:** `betterado_notification_subscription_diagnostics` reads the tracing settings of a notification subscription
* **New Data Source:** `betterado_notification_subscriptions` lists notification subscriptions by subscriber (`target_id`), ids, query flags, or `condition` blocks (event type, filter type, flags, scope, subscriber, subscription id), returning every subscription with its channel, filter, criteria and status
* **New Resource:** `betterado_notification_subscriber` manages the default notification delivery preference and preferred email address of a user or group; destroying it restores the settings found when Terraform first managed it.
* **New Data Source:** `betterado_notification_subscriber` reads the delivery preference, preferred email address and flags of a user or group.
* New resource `betterado_notification_subscription_user_settings` opts a user in or out of a shared (team or default) notification subscription.
* New data source `betterado_notification_subscription_user_settings` reads whether a user is opted out of a shared notification subscription.
* New resource `betterado_notification_settings` manages the organisation-wide default group delivery preference.
* New data source `betterado_notification_settings` reads the organisation-wide notification settings.
* New data source `betterado_notification_event_types` lists notification event types, optionally for one publisher.
* New data source `betterado_extension` reads an installed extension (built-in extensions included) by publisher and extension id.
* **New Resource:** `betterado_extension_data_document` manages a document in the data store of an installed extension.
* **New Data Source:** `betterado_extension_data_document` reads one document of an extension's data store.
* **New Data Source:** `betterado_extension_data_collection` lists the documents of an extension data-store collection.
* **New Data Source:** `betterado_extension_audit_log` reads the install and update history of an extension.
* **New Data Source:** `betterado_extension_authorization` reads the OAuth scopes an installed extension is authorised for.
* **New Data Source:** `betterado_extension_policy` reads the extension install and request permission of a user.
* **New Data Source:** `betterado_extension_requests` lists extension requests, optionally for one extension.
* **New Data Source:** `betterado_extensions` lists the extensions installed in the organisation, with filters for disabled extensions, errors, installation issues and asset types
* **New Data Source:** `betterado_extension_states` lists the state (version, flags, last update, last version check, installation issues) of every installed extension
* **New Data Source:** `betterado_extension_scopes` reads the scopes (value, title, description) an extension requests, by extension id or by publisher, extension name and version
* New data source `betterado_feature` reads the definition of a contributed feature: name, description, default state, scopes, tags, order, rules, listeners and properties.
* resource betterado_feature_flag can now manage a feature at the organization scope: omit scope_name and scope_value.
* data source betterado_feature_flag can now read a feature's organization-wide state: omit scope_name and scope_value.
* resource betterado_feature_flag supports import, by <feature_id>/project/<project_id> or <feature_id> for the organization scope, and exposes a computed id.
* New resource `betterado_feature_availability_flag` sets the explicit state (On, Off or Undefined) of a service feature flag, optionally for one user or also at application level; import by flag name.
* New data source `betterado_feature_availability_flag` reads a service feature flag's explicit and effective state, optionally for a user (`user_email` or `user_id`).
* **New Data Source:** `betterado_feature_states` reads the effective state of several Feature Management features in one query (plain, default-scope and named-scope routes).
* New data source `betterado_features` lists the contributed feature definitions, optionally only those that target one contribution (`target_contribution_id`).
* New data source `betterado_feature_availability_flags` lists the service feature availability flags and their states, optionally for one user (`user_email`).
* `betterado_servicehook_webhook_tfs`: new `business_justification` argument and computed `action_description`, `event_description`, `created_date` and `created_by` attributes.
* `betterado_servicehook_webhook_tfs`: new `status` argument (`enabled` or `disabledByUser`; a subscription the service put on probation or disabled shows as a change back to the configured value), new `team_id` and `subscriber_id` arguments, and new computed `tfs_subscription_id`, `modified_date`, `modified_by`, `subscriber`, `probation_retries` and `last_probation_retry_date` attributes.
* `betterado_servicehook_storage_queue_pipelines` supports the `job_state_changed_event`, `approval_pending_event`, `approval_completed_event` and `check_updated_event` blocks.
* **New Resource:** `betterado_servicehook_subscription` manages a service hooks subscription for any publisher, event type, consumer and consumer action, with `publisher_inputs`, `consumer_inputs`, write-only `sensitive_consumer_inputs`, `status` and `resource_version`; subscriptions of the `rm`, `azurecontainerregistry` and `dockerhub` publishers are served through the release host automatically.
* **New Data Source:** `betterado_servicehook_subscription` reads one service hooks subscription by id.
* New resource `betterado_servicehook_subscription_diagnostics` manages the delivery tracing and evaluation tracing diagnostic settings of a service hook subscription (delivery results are reported read-only: the service rejects writes to them); destroying it switches both tracing settings off.
* New data source `betterado_servicehook_subscription_diagnostics` reads the diagnostic settings of a service hook subscription.
* resource/betterado_serviceendpoint_azurerm: support `terraform import` by `<project_id>/<service_endpoint_id>`.
* resource/betterado_serviceendpoint_azurerm: add the `PublishProfile` authentication scheme with `publish_profile` and `resource_id`.
* resource/betterado_serviceendpoint_azurerm: add the Azure Machine Learning workspace scope (`azurerm_ml_workspace_name`, `azurerm_ml_workspace_location`).
* `betterado_serviceendpoint_generic_v2` supports `terraform import` (`<project id or name>/<service endpoint id>`).
* `betterado_serviceendpoint_generic_v2` adds `shared_project_ids` to share the service connection with other projects.
* New data source `betterado_serviceendpoint_kubernetes` reads a Kubernetes service connection by ID or name.
* `betterado_serviceendpoint_kubernetes` supports `terraform import` (`<project id or name>/<service endpoint id>`); secrets are not returned by the API.
* betterado_serviceendpoint_bitbucket supports the Token scheme (`email` and write-only `api_token`) and the OAuth2 scheme (`oauth_configuration_id`).
* betterado_serviceendpoint_bitbucket can be imported by `<project id or name>/<service endpoint id>`.
* `betterado_serviceendpoint_github` can be imported with `terraform import betterado_serviceendpoint_github.<name> <project id or name>/<endpoint id>`.
* **New Data Source:** `betterado_serviceendpoint_github_enterprise`
* New data source betterado_serviceendpoint_servicefabric reads a Service Fabric service connection by id or name.
* betterado_serviceendpoint_servicefabric supports terraform import (<project id or name>/<service endpoint id>); certificates and passwords are write-only and are not read back.
* **New Data Source:** `betterado_serviceendpoint_externaltfs`
* **New Data Source:** `betterado_serviceendpoint_maven`
* Added the betterado_serviceendpoint_npm resource (it was lost in the framework port): url plus an access_token, or a username and password, with import.
* **New Data Source:** `betterado_serviceendpoint_nuget`
* `betterado_serviceendpoint_argocd` and `betterado_serviceendpoint_aws` data sources, reading an endpoint by `service_endpoint_id` or `service_endpoint_name`.
* `betterado_serviceendpoint_argocd` and `betterado_serviceendpoint_aws` can be imported with `<project id or name>/<service endpoint id>`.
* New data source `betterado_serviceendpoint_azure_service_bus`.
* New data source `betterado_serviceendpoint_gcp_terraform` reads a GCP Terraform service connection by ID or name.
* New data source `betterado_serviceendpoint_generic_git` reads a Generic Git service connection by ID or name.
* New data sources betterado_serviceendpoint_jfrog_artifactory_v2 and betterado_serviceendpoint_jfrog_distribution_v2 read an existing JFrog service connection by ID or name.
* new data sources betterado_serviceendpoint_jfrog_platform_v2 and betterado_serviceendpoint_jfrog_xray_v2 read an existing JFrog Platform or Xray service connection by id or name.
* New data sources `betterado_serviceendpoint_openshift` and `betterado_serviceendpoint_runpipeline` read an existing endpoint by ID or name.
* **New Resource:** `betterado_serviceendpoint_sonarcloud` (framework port; the SonarCloud marketplace extension must be installed in the organization)
* **New Data Source:** `betterado_serviceendpoint_snyk` (the Snyk marketplace extension must be installed in the organization)
* **New Data Source:** `betterado_serviceendpoint_sonarqube`
* **New Data Source:** `betterado_serviceendpoint_ssh`
* **New Data Source:** `betterado_serviceendpoint_visualstudiomarketplace`
* **New Data Source:** `betterado_serviceendpoint_artifactory`
* New data sources betterado_serviceendpoint_black_duck, betterado_serviceendpoint_checkmarx_one and betterado_serviceendpoint_checkmarx_sast look up a service connection by ID or name.
* New data sources betterado_serviceendpoint_gitlab, betterado_serviceendpoint_incomingwebhook and betterado_serviceendpoint_jenkins.
* **New Resource and Data Source:** `betterado_serviceendpoint_appcenter` (Visual Studio App Center service connection)
* **New Resource and Data Source:** `betterado_serviceendpoint_aws_terraform` (AWS for Terraform service connection, needs the extension that contributes the endpoint type)
* **New Resource and Data Source:** `betterado_serviceendpoint_azure_classic` (Azure Classic service connection, user name and password or management certificate)
* **New Resource and Data Source:** `betterado_serviceendpoint_azuredevops_workload_identity` (Azure DevOps service connection with workload identity federation, type workloadidentityuser)
* **New Resource and Data Source:** `betterado_serviceendpoint_cargo` (Cargo registry service connection, token or user name and password)
* **New Resource and Data Source:** `betterado_serviceendpoint_oauth_configuration` manages an organisation-level OAuth configuration (client id and secret) for GitHub-style service connections; only the name updates in place, the other attributes replace it
* **New Resource and Data Source:** `betterado_serviceendpoint_chef` manages a Chef service connection (url, node name, client key)
* **New Resource and Data Source:** `betterado_serviceendpoint_dockerhost` manages a Docker Host service connection (url, CA certificate, client certificate, client key)
* **New Resource and Data Source:** `betterado_serviceendpoint_github_enterprise_cloud` manages a GitHub Enterprise Cloud with data residency service connection authorized through an OAuth configuration
* **New Resource and Data Source:** `betterado_serviceendpoint_oci_terraform` manages an OCI for Terraform service connection (user, tenancy, region, fingerprint, private key); needs the extension contributing the endpoint type
* New resources `betterado_serviceendpoint_python_download`, `betterado_serviceendpoint_python_upload` and `betterado_serviceendpoint_subversion`, with import, and data sources of the same names to read an existing connection by id or name.
* New resource `betterado_serviceendpoint_share` shares an existing service connection into another project; destroying it removes the connection from that project only.
* New data source `betterado_serviceendpoint_types` lists the service connection types the organisation serves with their authentication schemes and inputs, filterable by type and scheme.
* New data source `betterado_serviceendpoint_oauth_configurations` lists the organisation's OAuth configurations, filterable by endpoint type and action.
* **New Data Source:** `betterado_serviceendpoints` lists the service endpoints of a project, filtered by type, owner, authorization scheme, id, failed state or action.
* **New Resource:** `betterado_git_pull_request_reviewer` manages a reviewer of a pull request: `is_required`, `is_flagged`, `has_declined`, with the read-only `vote`, `voted_for`, `display_name`, `descriptor` and `is_deleted_in_origin`.
* New Data Source: `betterado_git_commits` searches the commit history of a repository by branch, tag or commit, path, author, committer and date range.
* New Data Source: `betterado_git_deleted_repositories` lists the deleted repositories of a project, or only those in the recycle bin.
* New Data Source: `betterado_git_merge_bases` reads the merge base commits of two commits.
* New Data Source: `betterado_git_pull_request_iterations` reads the iterations of a pull request with, on request, their commits and file changes.
* New Data Source: `betterado_git_pull_request_reviewers` reads the reviewers of a pull request with their votes.
* New Resource: betterado_git_pull_request_status (`iteration_id` sets the status on one iteration of the pull request)
* New Data Source: betterado_git_pull_request_statuses
* New Data Source: betterado_git_pull_requests
* New Data Source: betterado_git_pushes
* New Data Source: betterado_git_repository_blob
* New Data Source: betterado_git_repository_branches
* New resource `betterado_repository_policy_secrets_scanning` manages the Secrets scanning restriction policy.
* New data source `betterado_repository_policy_secrets_scanning` reads a secrets scanning policy configuration.
* New data source `betterado_policy_configuration` reads any policy configuration of a project, with its settings as JSON.
* New data sources `betterado_policy_configuration_revision` and `betterado_policy_configuration_revisions` read one revision, or the revision history, of a policy configuration.
* betterado_workitemtrackingprocess_group: new optional `contribution`, `is_contribution` and `height` arguments for extension (contribution) groups, and computed `inherited` and `overridden` attributes.
* New resource `betterado_branch_policy_copilot_code_review` and data source of the same name manage and read the Automatic Copilot code review branch policy.
* New resource `betterado_branch_policy_proof_of_presence` and data source of the same name manage and read the Proof Of Presence branch policy (needs an organization connected to an Entra tenant).
* **New Data Source:** `betterado_serviceendpoint_nexus`
* **New Data Source:** `betterado_serviceendpoint_octopusdeploy`
* **New Data Source:** `betterado_servicehook_publishers` lists the service hooks publishers with their event types and input descriptors, optionally filtered by `publisher_ids` and `publisher_inputs`
* **New Resource:** `betterado_servicehook_appveyor_trigger_build`
* **New Resource:** `betterado_servicehook_azuqua_post_event_to_flo`
* **New Resource:** `betterado_servicehook_azure_app_service_deploy_web_app`
* **New Resource:** `betterado_servicehook_azure_service_bus_service_bus_notification_hub_send`
* **New Resource:** `betterado_servicehook_azure_service_bus_service_bus_queue_send`
* **New Resource:** `betterado_servicehook_azure_service_bus_service_bus_topic_send` manages a service hooks subscription that sends a message to an Azure Service Bus topic, with typed `connection_string` (sensitive), `topic_name`, `bypass_serializer`, `resource_details_to_send`, `messages_to_send` and `detailed_messages_to_send`.
* **New Resource:** `betterado_servicehook_bamboo_queue_build` manages a service hooks subscription that queues a Bamboo plan build on `git.push`, `build.complete` or `tfvc.checkin`, with typed `server_base_url`, `username`, `password` (sensitive) and `plan_name`.
* **New Data Source:** `betterado_servicehook_consumers` lists the service hooks consumers with their authentication type, input descriptors and actions.
* **New Data Source:** `betterado_servicehook_consumer` reads one service hooks consumer with its input descriptors and actions.
* **New Data Source:** `betterado_servicehook_consumer_actions` lists the actions of a service hooks consumer with their supported event types, resource versions and input descriptors.
* **New Data Source:** `betterado_servicehook_consumer_action` reads one action of a service hooks consumer.
* **New Resource:** `betterado_servicehook_datadog_post_event_in_datadog`
* **New Resource:** `betterado_servicehook_grafana_add_annotation`
* **New Resource:** `betterado_servicehook_jenkins_trigger_generic_build`
* **New Resource:** `betterado_servicehook_jenkins_trigger_git_build`
* **New Data Source:** `betterado_servicehook_event_type`
* **New Data Source:** `betterado_servicehook_event_types`
* **New Resource:** `betterado_servicehook_mobile_center_send_notification`
* **New Resource:** `betterado_servicehook_myget_publish_package`
* **New Resource:** `betterado_servicehook_myget_trigger_build`
* **New Data Source:** `betterado_servicehook_notification` reads one delivery record (notification) of a service hooks subscription
* **New Data Source:** `betterado_servicehook_notifications` lists the delivery history of a service hooks subscription, filtered by status and result
* **New Data Source:** `betterado_servicehook_notifications_summary` runs the service hooks notifications query: result counts per subscription and the matched notifications
* **New Resource:** `betterado_servicehook_slack_post_message_to_channel`
* **New Resource:** `betterado_servicehook_office365_post_message_to_group`
* **New Resource:** `betterado_servicehook_teams_post_message_to_team`
* **New Resource:** `betterado_servicehook_trello_create_card`
* **New Data Source:** `betterado_servicehook_publisher`
* **New Data Source:** `betterado_servicehook_subscriptions`
* **New Resource:** `betterado_servicehook_trello_create_list`
* **New Resource:** `betterado_servicehook_uservoice_send_linked_work_item_event`
* **New Resource:** `betterado_servicehook_vso_simulate_acr_push`
* **New Resource:** `betterado_servicehook_vso_simulate_build_completion`
* **New Resource:** `betterado_servicehook_vso_simulate_code_push`
* **New Resource:** `betterado_servicehook_vso_simulate_comment`
* **New Resource:** `betterado_servicehook_vso_simulate_docker_push`
* **New Resource:** `betterado_servicehook_vso_simulate_pull_request`
* **New Resource:** `betterado_servicehook_workplace_messaging_apps_http_request`
* **New Resource:** `betterado_servicehook_zapier_send_notification`
* **New Resource:** `betterado_servicehook_zendesk_create_private_comment`
* New resource `betterado_service_principal` adds a Microsoft Entra service principal to the organization (`origin_id`, optional `service_principal_id` and `member_of`), imports by descriptor and disables it on destroy.
* **New Resource:** `betterado_user` adds an existing Entra ID or Microsoft account identity to the organisation by `mail_address`, `principal_name` or `origin_id`, with `member_of` groups, an optional `user_id` storage key, `update_mapping` to map the user to another identity, and import by descriptor.
* New data source `betterado_graph_members` reads graph members (descriptor, display name, origin, origin id, subject kind, domain, mail address, principal name, legacy descriptor and, for Entra-backed members, directory alias, deleted-in-origin flag and meta type) by descriptor, or lists them by scope and subject type.
* **New Resource:** `betterado_graph_avatar` manages the custom avatar image of a subject (user, service principal or group), importable by subject descriptor.
* **New Data Source:** `betterado_graph_avatar` reads a subject's avatar in the small, medium or large rendition, as base64 JSON or the raw png.
* **New Data Source:** `betterado_graph_subject` resolves a set of graph descriptors to their subjects (users, groups, scopes, system subjects) in one batch, exposing descriptor, display_name, origin, origin_id, subject_kind and legacy_descriptor.
* resource/betterado_group_membership: support import by group descriptor.
* **New Data Source:** `betterado_graph_subjects` searches users and groups by name prefix, optionally within a scope and restricted to users or groups.
* **New Data Source:** `betterado_service_principals` lists the service principals of an organisation or project scope (Entra-backed organisations only).
* **New Data Source:** `betterado_membership_state` reports whether a subject is active.
* new data source betterado_pipeline_authorization reads which pipelines are authorized to use a resource.
* **New Data Source:** `betterado_check_rest_api` reads an Invoke REST API check by id or by its target resource.
* **New Data Source:** `betterado_check_required_template` reads an existing required template check by id or by its target resource.
* **New Data Source:** `betterado_check_branch_control` reads a branch control check by id or by the resource it is attached to.
* New data source `betterado_check_approval` reads an approval check by id or by the resource it is placed on.
* New data source `betterado_check_business_hours` reads a business hours check by id or by the resource it is placed on.
* New data source `betterado_check_exclusive_lock` reads an exclusive lock check by id or by its target resource.
* New resource and data source `betterado_check_azure_function`: the Invoke Azure Function check.
* New resource and data source `betterado_check_azure_monitor`: the Query Azure Monitor alerts check.
* New resource and data source `betterado_check_evaluate_artifact`: the Evaluate artifact check (Rego policy over container image artifacts).
* New resource and data source `betterado_pipeline_permissions`: the authoritative set of pipelines authorised to use a resource (all pipelines flag plus pipeline ids). A plan that would remove authorisation warns, naming the pipeline ids that lose it, including when ids are not yet known and on a replace. Do not manage the same resource with this and with `betterado_pipeline_authorization`.
* **New Data Source:** `betterado_check_configuration` reads one check configuration of any type by id
* **New Data Source:** `betterado_check_configurations` lists every check configured on one resource
* **New Data Source:** `betterado_check_configurations_query` lists the checks configured on several resources in one call
* `betterado_pipeline`: import by `<project_id>/<pipeline_id>`.
* `betterado_pipeline`: new `repo_type`, `repo_name` and `repo_service_connection_id` arguments (GitHub, GitHub Enterprise and Bitbucket repositories) and a computed `web_url`.
* `betterado_pipeline` data source: look a pipeline up by `name` (and `folder`), read a past revision with `pipeline_version`, and read `configuration_path`, `repository_id`, `repository_type` and `web_url`.
* New data source `betterado_pipeline_run_logs` lists the logs (id, timestamps, line count) of a pipeline run.
* New data source `betterado_pipeline_run_log` reads the metadata of one log of a pipeline run.
* New data source `betterado_pipeline_run_artifact` reads one named artifact of a pipeline run.
* New data source `betterado_pipeline_detected_build_frameworks` reads the build frameworks the service detects in a repository.
* New data source `betterado_pipeline_repository_configurations` reads the candidate YAML pipeline configurations of a repository branch.
* **New Data Source:** `betterado_pipelines` lists the pipelines of a project (id, name, folder, revision), following the service's continuation token.
* **New Data Source:** `betterado_pipeline_runs` lists the runs of a pipeline (id, name, state, result, created and finished dates).
* **New Data Source:** `betterado_build_folder` reads a build folder by project and path, including its created/last-changed audit fields.
* **New Data Source:** `betterado_build_artifacts` reads the artifacts of a build, or one by name
* **New Data Source:** `betterado_build_changes` reads the changes of a build, or between two builds
* **New Resource:** `betterado_build_definition_template` manages a custom build definition template
* **New Data Source:** `betterado_build_definition_template` reads a built-in or custom build definition template by id or name
* **New Resource:** `betterado_build_retention_lease` keeps a pipeline run from being deleted by retention
* **New Data Source:** `betterado_build_retention_lease` finds retention leases by lease, build, owner or user
* **New Resource:** `betterado_build_retention_settings` manages a project's run, artifact, pull request run and protected-branch retention settings
* **New Data Source:** `betterado_build_retention_settings` reads a project's retention settings and their bounds
* New resource `betterado_build_settings` manages the build retention settings of a project: the default and maximum retention policy day counts and minimums, and how long deleted builds are kept. Destroying it restores the previous values.
* New data source `betterado_build_settings` reads the default and maximum retention policy of builds for a project or the organisation.
* New data source `betterado_build` reads a run by ID or the latest run of a pipeline definition.
* New data source `betterado_build_timeline` reads the stages, jobs and tasks of a run, or the records of one stage.
* New data source `betterado_build_work_items` reads the work items linked to a run or between two runs.
* New data source `betterado_build_attachments` reads the attachments of a run by type.
* New data source `betterado_build_definition_revisions` reads the revision history of a build definition.
* **New Data Source:** `betterado_build_definitions` lists the build definitions of a project, filtered by name, folder, repository, process type, task or YAML file name
* **New Data Source:** `betterado_build_folders` lists the build folders of a project under a path
* **New Data Source:** `betterado_build_information_nodes` reads the information nodes of a build
* **New Data Source:** `betterado_build_logs` lists the logs of a build
* **New Data Source:** `betterado_build_option_definitions` reads the catalogue of build options and their inputs
* **New Data Source:** `betterado_build_pipeline_analysis` reads the pipeline failure analysis of a build (needs failure analysis enabled)
* **New Data Source:** `betterado_build_run_properties` reads the properties of a build run.
* **New Data Source:** `betterado_build_run_tags` reads the tags of a build run.
* **New Data Source:** `betterado_build_source_providers` lists a project's source providers with their capabilities and triggers.
* **New Data Source:** `betterado_build_source_repositories` lists the repositories a source provider exposes to a project.
* **New Data Source:** `betterado_build_source_branches` lists the branches of a repository through a source provider.
* **New Data Source:** `betterado_build_source_pull_request` reads a pull request through a source provider.
* **New Data Source:** `betterado_build_tags` lists the tags in use on a project's builds.
* **New Data Source:** `betterado_builds` lists a project's builds with filters (definitions, queues, build numbers, times, requester, reason, status, result, tags, branch, repository, top) and returns build number, status, result, source branch and version, queue, start and finish times, definition, requester, repository and tags.
* **New Data Source:** `betterado_build_source_webhooks` lists the webhooks registered for a source-provider repository.
* **New Data Source:** `betterado_identity` reads one identity by id, descriptor, subject descriptor or social descriptor, with membership (`query_membership`), a property filter and the full identity record (`custom_display_name`, `is_active`, `is_container`, `member_ids`, `member_of`, `members`, `meta_type_id`, `properties`, `resource_version` and more).
* **New Resource:** `betterado_identity` manages the custom display name and properties of an existing identity, through the single or the batch (`allow_metadata_update`) identity update; destroying it clears them; import by identity id.
* **New Resource:** `betterado_identity_scope` manages an identity scope (create, rename in place, import by scope ID, delete)
* **New Data Source:** `betterado_identity_scope` looks up an identity scope by ID or by name
* **New Data Source:** `betterado_identities` looks up identities by identity id, descriptor, subject descriptor or social descriptor (Identity batch API), with optional `property_names`, `query_membership` and `include_restricted_visibility`.
* **New Resource:** `betterado_identity_service` creates a framework identity (service, aggregate or imported identity). The service offers no delete route: destroying the resource removes it from state only and the identity stays in the organization.
* **New Data Source:** `betterado_identity_snapshot` reads a snapshot of an identity scope (scopes, groups, identity IDs and memberships).
* **New Data Source:** `betterado_identity_group_members` lists the members of an identity group, or checks one member, through the Identity (IMS) membership routes
* **New Data Source:** `betterado_identity_member_of` lists the groups an identity belongs to, or checks one group, through the Identity (IMS) membership routes
* **New Data Source:** `betterado_identity_scope_identities` lists every identity inside an identity scope such as a project
* **New Data Source:** `betterado_identity_users` lists the user identity ids of a Microsoft Entra domain
* **New Resource:** `betterado_identity_claims` creates or binds an organization identity from a claims source identity (destroy removes it from state only; the API has no delete)
* **New Resource:** `betterado_advanced_security_organization_enablement`
* **New Resource:** `betterado_advanced_security_project_enablement`
* **New Resource:** `betterado_advanced_security_repository_enablement`
* **New Data Source:** `betterado_advanced_security_organization_enablement`
* **New Data Source:** `betterado_advanced_security_project_enablement`
* **New Data Source:** `betterado_advanced_security_repository_enablement`
* **New Data Source:** `betterado_file_containers`
* **New Data Source:** `betterado_file_container_items`
* **New Data Source:** `betterado_token_revocation_rules`
* **New Resource:** `betterado_location_service_definition` (writing needs the service definitions write permission)
* **New Data Source:** `betterado_location_service_definitions`
* **New Resource:** `betterado_reporting_chart_configuration`
* **New Resource:** `betterado_tfvc_branch`
* **New Data Source:** `betterado_tfvc_branches`
* **New Data Source:** `betterado_tfvc_changeset`
* New resource `betterado_tfvc_file` manages a text file in a Team Foundation Version Control repository as add/edit/delete changesets.
* New data source `betterado_tfvc_changesets` lists TFVC changesets by author, date, id range, path or explicit ids.
* New data source `betterado_tfvc_item` reads a TFVC file or folder, its text content and the items below a folder.
* New data source `betterado_tfvc_labels` lists TFVC labels and, optionally, the items of each.
* New data source `betterado_tfvc_shelvesets` lists TFVC shelvesets with their changes and work items.
* **New Data Source:** `betterado_pipeline_approval` reads one pipeline approval by project and ID, with its steps, history, permissions and the pipeline run it belongs to.
* New data source `betterado_group_entitlement` reads a group entitlement by id (licence rule, rule status, last execution, project entitlements).
* New data source betterado_service_principal_entitlement reads a service principal entitlement by id.
* betterado_service_principal_entitlement gains project_entitlements (project_id, group_type, team_ids, with read-only project_name, group_display_name, team_names, assignment_source, project_permission_inherited) and msdn_license_type.
* New data source `betterado_user_entitlement` reads a user entitlement by id, principal name or descriptor: licence, dates, identity fields, group assignments, project entitlements and the licensing account entitlement.
* New data source betterado_licensing_account_entitlement reads the licence of one user by user_id, or of the calling identity with me = true.
* New data source betterado_licensing_account_entitlements lists the licences of the organization, optionally narrowed with a filter.
* New data source betterado_commerce_package reads the offer meter catalogue, the offer subscriptions and the configuration of the commerce package.
* New data source `betterado_commerce_offer_meters` reads the quantities and state of the named Commerce meters (`resource_names`, required, at least one); for every meter of the organisation use `betterado_commerce_package` (`offer_meters`).
* New data source betterado_group_entitlement_members reads the direct members of a group entitlement with their licence data.
* **New Data Source:** `betterado_group_entitlements`
* **New Data Source:** `betterado_group_licensing_rule`
* **New Data Source:** `betterado_group_licensing_rules`
* **New Data Source:** `betterado_licensing_account_assigned_extensions`
* **New Data Source:** `betterado_licensing_account_usage`
* **New Data Source:** `betterado_user_entitlements` searches user entitlements by filter, order and select, with licence, member, extension, group and project detail
* **New Data Source:** `betterado_member_entitlements` searches member (user or service principal) entitlements by filter, order and select
* **New Data Source:** `betterado_users_summary` reads the organisation-wide licence counts, default access level and group options
* **New Data Source:** `betterado_licensing_extension_status` reads whether an extension is assigned to each user
* **New Data Source:** `betterado_licensing_user_extension_entitlements` reads the extensions assigned to one user
* **New Resource:** `betterado_dashboard_widget` manages a widget (Markdown and the other dashboard widget types) on a project or team dashboard, with import.
* **New Data Source:** `betterado_dashboard_widget` reads one widget of a dashboard.
* **New Data Source:** `betterado_dashboard_widget_types` lists the dashboard widget catalogue (allowed sizes, scopes, tags, configuration and lightbox options) for a scope and optional project.
* New data source `betterado_dashboard` reads one dashboard by project, optional team and dashboard id.
* New resource `betterado_dashboard_group` sets the name and position of the dashboards in a team's dashboard group, and exposes the team's dashboard permission (read-only: the service does not accept a change to it).
* New data source `betterado_dashboard_group` reads a team's dashboard group: its dashboards with name, position, description and refresh interval, and the team's dashboard permission.
* **New Data Source:** `betterado_dashboards` lists the dashboards of a project or a team.
* **New Data Source:** `betterado_dashboard_widgets` lists the widgets of a dashboard and exposes the widget list's `etag`.
* **New Data Source:** `betterado_dashboard_widget_type` reads one widget type of the widget catalogue by contribution ID.
* `betterado_test_plan` can be imported with `<project_id>/<plan_id>`.
* New data source `betterado_test_suite` reads a test suite by ID, or by name within a test plan.
* `betterado_test_suite` can be imported by `<project_id>/<plan_id>/<suite_id>`.
* New data source `betterado_test_configuration` reads a test configuration by `configuration_id` or by `name` (for example the project's default "Windows 10" configuration).
* betterado_test_variable: supports import by <project_id>/<variable_id>.
* new data source betterado_test_variable reads one test variable by id or name.
* New resource `betterado_test_suite_test_case`: puts a test case in a test suite with the test configurations it is assigned (`point_assignment_configuration_ids`); import by `<project id>/<plan id>/<suite id>/<test case id>`.
* New resource and data source `betterado_test_result_retention_settings`: a project's automated and manual test result retention; destroying the resource restores the settings the project had.
* New resource and data source `betterado_test_flaky_settings`: a project's flaky test detection and reporting settings; destroying the resource restores the settings the project had.
* New resource and data source `betterado_test_settings`: test settings definitions (.testsettings content) of a project; the service cannot update them, so any change replaces the resource, and it cannot delete a private one.
* **New Resource:** `betterado_test_failure_type`
* **New Resource:** `betterado_test_extension_field`
* **New Data Source:** `betterado_test_configurations`
* **New Data Source:** `betterado_test_case_suites`
* **New Data Source:** `betterado_test_cases`
* **New Data Source:** `betterado_test_suites_recycle_bin`
* New Data Source: `betterado_test_failure_types`
* New Data Source: `betterado_test_resolution_states`
* New Data Source: `betterado_test_plans`
* New Data Source: `betterado_test_plans_recycle_bin`
* New Data Source: `betterado_test_points`
* New Resource: `betterado_test_point_tester`
* New data source `betterado_test_runs` lists the test runs of a project, filterable by build URI, plan, owner and automation.
* New data source `betterado_test_results` lists the results of a test run, filterable by outcome.
* New data sources `betterado_test_run_attachments` and `betterado_test_result_attachments` list the attachment metadata of a test run or test result.
* New data source `betterado_test_run_log_attachments` lists the log-store attachments of a test run.
* New data source `betterado_test_sessions` lists the test sessions of a project or team.
* **New Data Source:** `betterado_test_settings_list` lists the test settings of a project
* **New Data Source:** `betterado_test_variables` lists the test variables of a project
* **New Data Source:** `betterado_test_suites` lists the test suites of a test plan
* **New Data Source:** `betterado_test_suite_entries` lists the child suites and test cases of a test suite in order
* **New Data Source:** `betterado_test_sub_result_attachments` lists the attachment metadata of a test sub result
* **New Resource:** `betterado_test_suite_entry_order` manages the order of the entries of a test suite
* betterado_task_group can be imported by <project id or name>/<task group id>.
* betterado_task_group gains comment (revision comment), delete_comment (audit comment sent on delete) and input[].validation { expression, message }.
* betterado_task_group and its data source expose created_by, created_on, modified_by, modified_on, deleted, deprecated, disabled, contents_uploaded, contribution_identifier, contribution_version, help_markdown, help_url, host_type, minimum_agent_version, and agent_execution, execution, demands, groups, data_source_bindings as JSON documents; the data source also exposes comment.
* betterado_task_group parent_definition_id creates a task group as a draft of another one.
* betterado_task_group preview and disable_prior_versions: set preview to false to publish a preview version of a task group.
* the betterado_task_group data source finds a task group by name as an alternative to its id.
* **New Data Source:** `betterado_elastic_pool` reads an elastic pool by `pool_id` or `name`.
* **New Resource:** `betterado_agent` registers and manages an agent in an agent pool: enabled, max_parallelism, version, os_description, user and system capabilities, the RSA public key, with the service-reported authorization, status, timestamps, pending update and properties as computed attributes; import by `<pool_id>/<agent_id>`.
* **New Data Source:** `betterado_agent` reads an agent of a pool by `agent_id` or by `name`.
* **New Resource:** `betterado_agent_cloud` manages an Azure DevOps agent cloud (name, type, endpoints, acquisition timeout, max parallelism, shared secret); import by agent_cloud_id or UUID
* **New Data Source:** `betterado_agent_cloud` reads an agent cloud by agent_cloud_id or name, including the internal Azure Pipelines cloud
* **New Resource:** `betterado_agent_pool_maintenance_definition` manages the scheduled maintenance (working directory cleanup) of an agent pool.
* **New Data Source:** `betterado_agent_pool_maintenance_definition` reads the maintenance definition of an agent pool.
* New data source `betterado_deployment_group` to read a deployment group by name or id.
* **New Data Source:** `betterado_environment_resource_kubernetes` looks up a Kubernetes environment resource by `resource_id` or `name`.
* **New Data Source:** `betterado_agent_packages` lists the downloadable pipeline agent packages (version, platform, download URL, hash, file name, info URL, creation time), optionally for one platform or one exact version.
* **New Data Source:** `betterado_deployment_targets` lists the deployment targets of a deployment group, with filters `tags`, `name`, `partial_name_match`, `agent_status`, `agent_job_result`, `enabled`, `expand` and `property_filters`
* **New Resource:** `betterado_secure_file` uploads and manages a project secure file (content, name, properties, pipeline access)
* **New Data Source:** `betterado_secure_file` looks up a secure file by id or name
* **New Data Source:** `betterado_agents` lists the agents of an agent pool, with filters `agent_name`, `demands`, `include_capabilities`, `include_assigned_request`, `include_last_completed_request` and `property_filters`.
* **New Data Source:** `betterado_agent_queues` lists the agent queues of a project, filterable by `queue_ids`, `queue_names`, `pool_ids` and `action_filter`.
* **New Data Source:** `betterado_deployment_groups` lists the deployment groups of a project, filterable by `name`, `ids`, `action_filter` and `expand`.
* **New Resource:** `betterado_deployment_target` adopts a registered deployment target, manages its tags and exposes its agent and properties
* **New Data Source:** `betterado_deployment_target` reads a deployment target by id or name
* **New Resource:** `betterado_environment_virtual_machine_group`
* **New Resource:** `betterado_environment_resource_virtual_machine`
* **New Data Source:** `betterado_environment_virtual_machine_group`
* **New Data Source:** `betterado_environment_resource_virtual_machine`
* **New Data Source:** `betterado_agent_cloud_types`
* New data source `betterado_resource_limits` lists the hosted and self-hosted parallelism limits of the organisation.
* New data source `betterado_agent_clouds` lists the agent clouds of the organisation.
* New data source `betterado_agent_pool_maintenance_definitions` lists the maintenance definitions of an agent pool.
* New resource `betterado_task_hub_license` manages the purchased parallel-job counts of a pipeline hub.
* New data source `betterado_task_definition` reads a pipeline task definition (inputs, runs-on, version).
* New resource `betterado_task_definition` uploads a custom task package to the organisation.
* New data source `betterado_task_groups` lists the task groups of a project, filtered by task, order, id or name.
* New data source `betterado_elastic_pools` lists the elastic (scale set) agent pools of the organization.
* New data source `betterado_elastic_nodes` lists the nodes of an elastic pool, optionally filtered by node state.
* New data source `betterado_environments` lists the pipeline environments of a project, optionally filtered by name.
* New data source `betterado_hub_license` reads the parallel job licence counts of a hub (read only, nothing is purchased).
* New data source `betterado_resource_usage` reads the pipeline parallelism usage and limit, including running job requests.
* New resource `betterado_secure_file_permissions` manages the ACL permissions of a principal on a secure file; values written with capital letters (`Allow`) keep their spelling and do not plan a change on every run.
* **New Data Source:** `betterado_variable_groups` lists the variable groups of a project, filtered by name, ids or action filter
* **New Data Source:** `betterado_secure_files` lists the secure files of a project, filtered by name, id or action filter
* **New Data Source:** `betterado_task_definitions` lists the task catalogue of the organisation, filtered by name, hub visibility or local scope
* **New Data Source:** `betterado_task_group_revisions` reads the revision history of a task group
* **New Resource:** `betterado_task_group_permissions` manages the permissions of a principal on a task group; values written with capital letters (`Allow`) keep their spelling and do not plan a change on every run
* **New Resource:** `betterado_variable_group_project_share` shares an existing variable group with another project
* **New Data Source:** `betterado_connection_data` reads the organization connection data (instance and deployment ids, deployment type, authenticated and authorized identity, location service access mappings, last user access) with optional `connect_options` and `last_change_id64` inputs.
* New resource `betterado_profile` manages settings of the signed-in identity's Azure DevOps profile (display name, e-mail address, country, contact preference, language, phone number, profile state); import with `me` or the profile GUID. Destroying it stops managing the profile and does not revert it.
* **New Data Source:** `betterado_organization` reads the account-level organization record (Organizations/Me): id, name, type, status, preferred_region, preferred_geography, collections, date_created, last_updated, properties.
* **New Resource:** `betterado_organization` adopts the account-level organization record (importable by id); it never creates, renames or deletes an organization and destroying it only removes it from state.
* **New Resource:** `betterado_profile_avatar` sets and resets a profile's avatar image (opt-in live verification only)
* **New Data Source:** `betterado_profile_avatar` reads a profile's avatar (size and format selectable)
* New data source `betterado_resource_areas` lists the resource areas of the Azure DevOps location service (id, name, location_url), from the organisation host or another service host (`host`), with the `organization_name`, `enterprise_name` and `host_id` filters.
* **New Resource:** `betterado_organization_properties` manages custom properties of the Azure DevOps organization (scope `collection`) or of the parent organization record (scope `organization`), read back by name, with import by `<record id>/<name>,...`
* **New Resource:** `betterado_collection_avatar` sets the organization's avatar from a base64 image
* **New Resource:** `betterado_collection_properties` manages keys in the organization's property bag
* **New Data Source:** `betterado_collection_avatar` reads the organization's avatar
* **New Data Source:** `betterado_resource_area` looks up one location-service resource area by id (and optionally host id) and exposes its name and location URL
* **New Data Source:** `betterado_oauth_app_registration` reads an OAuth application registration by id.
* **New Data Source:** `betterado_personal_access_tokens` lists the metadata (name, scope, validity, expiry) of the personal access tokens or SSH keys of a user, never a token value.
* **New Data Source:** `betterado_audit_stream` (reads an audit stream by id)
* **New Data Source:** `betterado_oauth_authorizations` lists the delegated OAuth authorizations of a user (the signed-in user by default).
* **New Data Source:** `betterado_organization_policy` reads one organization policy with its value, effective value, description and documentation link.
* **New Data Source:** `betterado_oauth_host_authorization` reads the authorization of the organization for an OAuth app registration, by id or by registration id.
* **New Resource:** `betterado_settings_entry` manages one entry of the organisation's settings store (organisation-wide or in a project scope) as a JSON value at a slash-separated key, with import by `<user_scope>/<scope_name>/<scope_value>/<key>`.
* **New Data Source**: `betterado_audit_actions` lists the actions the organisation's audit log records, optionally narrowed to one area.
* **New Data Source:** `betterado_tenant_policy` reads the value of one tenant policy (`is_set`, `value`)
* **New Data Source:** `betterado_audit_streams` lists the audit streams of the organisation (sink inputs are never returned)
* **New Data Source:** `betterado_oauth_app_registrations` lists the OAuth application registrations of the organisation (the client secret is never returned)
* **New Data Source:** `betterado_organization_policy_information` reads the description the service holds for an organisation policy name
* **New Data Source:** `betterado_oauth_whitelist_entries` lists the entries of the organization's OAuth whitelist.
* **New Data Source:** `betterado_organization_policies` reads the values of several organization policies in one data source.
* **New Data Source:** `betterado_settings_entries` lists the settings entries shared by all users, organization-wide or in a named scope such as a project.
* `data.betterado_security_namespaces` accepts `local_only` to list only the organization's local security namespaces.
* `betterado_security_permissions` can now be imported using `<namespace_id>/<token>/<principal>`; every permission the principal has allowed or denied on the token is adopted.
* **New Data Source:** `betterado_git_permissions` reads a principal's explicit, inherited and effective Git permissions on a project, repository or branch.
* New data source `betterado_serviceendpoint_permissions` reads a principal's explicit, inherited and effective service endpoint permissions.
* `betterado_serviceendpoint_permissions` can be imported with `<acl token>/<principal descriptor>`.
* New data source `betterado_workitemtrackingprocess_process_permissions` reads a principal's explicit, inherited and effective permissions on a process.
* New data source `betterado_area_permissions` reads a principal's explicit, inherited and effective permissions on an area.
* `betterado_area_permissions` can be imported with `<project id>/<principal>` or `<project id>/<area path>/<principal>`.
* Added the `betterado_build_definition_permissions` data source, reading a principal's explicit, inherited and effective permissions on a build definition.
* `betterado_build_definition_permissions` can now be imported (`<acl token>/<principal descriptor>`).
* New data source `betterado_build_folder_permissions` reads the explicit, inherited and effective permissions of a principal on a build folder.
* `betterado_build_folder_permissions` can be imported (`<acl token>/<principal descriptor>`), adopting every permission the ACE sets.
* **New Data Source** `betterado_iteration_permissions`: reads the explicit, inherited and effective permissions of a principal on an iteration.
* `betterado_iteration_permissions` supports `terraform import` by `<project id>[/<iteration path>]/<principal descriptor>`.
* New data source `betterado_release_definition_permissions` reads the permissions, effective permissions and inherited permissions a principal holds on a release definition.
* `betterado_release_definition_permissions` can be imported with `<project id>[/<release definition id>]/<principal descriptor>`.
* **New Data Source:** `betterado_security_access_control_lists` lists the access control lists of a security namespace (token, inherit_permissions, and per-identity allow/deny/effective/inherited bit masks), with optional token, descriptors, include_extended_info and recurse arguments.
* **New Data Source:** `betterado_servicehook_permissions`
* **New Data Source:** `betterado_tagging_permissions` reads the explicit, effective and inherited tagging permissions a principal holds on a project (or the organisation root).
* `betterado_tagging_permissions` can be imported with `<token>/<principal descriptor>` (for example `/<project id>/<descriptor>`).
* **New Data Source**: `betterado_workitemquery_permissions` reads a principal's explicit, inherited and effective permissions on a work item query folder or the query root.
* `betterado_workitemquery_permissions` supports `terraform import` (`<project id>[/<path>]/<principal>` or the resource ID).
* New data source `betterado_library_permissions` reads a principal's library permissions: explicit, inherited and effective.
* `betterado_library_permissions` can be imported with `Library/<project id>/<principal descriptor>`.
* **New Data Source:** `betterado_project_permissions`
* New data source `betterado_variable_group_permissions` reads the explicit, inherited and effective permissions of a principal on a variable group.
* New resource `betterado_environment_permissions` manages a user's or group's permissions on one pipeline environment or on every environment of a project.
* New resource `betterado_agent_pool_permissions` manages a user's or group's permissions on an agent pool, or on one or all agent queues of a project.
* New resource `betterado_security_acl` manages the whole access control list of a security token: inherit_permissions and the complete set of entries.
* New data source `betterado_security_permission` reads one principal's access control entry on a token: explicit, effective and inherited permissions.
* New data source `betterado_permissions_reports` lists the organisation's permissions reports, or reads one by id.
* New resource `betterado_tfvc_permissions` manages the permissions of a principal on a path of a project's TFVC repository (VersionControlItems namespace), with import; values written with capital letters (`Allow`) keep their spelling and do not plan a change on every run.
* **New Resource:** `betterado_delivery_plan` (delivery plans of a project: name, teams, card settings; import by `<project>/<plan id>`)
* **New Data Source:** `betterado_delivery_plan`
* `betterado_delivery_plan` gains `tag_style_settings` (tag colour rules: `name`, `is_enabled`, `settings`) and, on the data source, the same attribute.
* **New Data Source:** `betterado_team_backlog` reads one backlog level of a team (id, name, rank, type, color, is_hidden, work_item_count_limit, default_work_item_type, work_item_types, add_panel_fields, column_fields).
* **New Data Source:** `betterado_work_process_configuration` reads a project's process configuration (bug, requirement, task and portfolio backlog categories with their work item types, and the type fields such as Effort, Order, RemainingWork and Team).
* New data source `betterado_board` reads one Kanban board of a team by id or name, exposing revision, can_edit, is_valid, allowed_mappings, field reference names, columns and rows.
* **New Resource:** `betterado_board_card_rules` sets the card styling rules (`fill`) and tag colour rules (`tagStyle`) of a team's Kanban board, with import by `project_id/team_id/board`
* **New Data Source:** `betterado_board_card_rules` reads the card styling and tag colour rules of a team's Kanban board, including the filter clauses the service derives
* **New Resource:** `betterado_team_member_capacity` manages one team member's capacity (activities with hours per day, and days off) in one iteration of a team; destroying it resets the capacity.
* **New Data Source:** `betterado_team_member_capacity` reads one team member's capacity in an iteration of a team.
* New resource `betterado_team_settings` manages a team's backlog iteration, default iteration (id or macro), bugs behaviour, working days and backlog level visibilities; destroying it restores the settings the team had when the resource first managed them.
* New data source `betterado_team_settings` reads a team's settings, including the resolved paths and names of the backlog and default iterations.
* **New Data Source:** `betterado_team_backlog_configuration` reads the effective backlog configuration of a team (backlog levels, mapped work item states, bugs behavior, hidden backlogs and backlog field mapping).
* **New Resource:** `betterado_taskboard_columns` manages the columns of a team's sprint taskboard and the work item type states mapped to each column
* **New Data Source:** `betterado_taskboard_columns` reads the taskboard columns of a team, with their work item type state mappings, `is_customized`, `is_valid` and `validation_message`
* New resource `betterado_board_columns` manages the columns of a team's board (type, work-in-progress limit, split, definition of done and state mappings per column).
* New data source `betterado_board_columns` reads the columns of a team's board.
* **New Resource:** `betterado_team_iteration` adds an iteration to a team's iterations (import by `<project_id>/<team_id>/<iteration_id>`)
* **New Data Source:** `betterado_team_iteration` reads one iteration of a team: name, path, start and finish date, time frame
* **New Data Source:** `betterado_iteration_capacities` reads the capacity of one iteration rolled up across every team that uses it (total capacity per day, total days off and each team's share).
* **New Resource:** `betterado_team_field_values` manages the area paths a team owns (default area path, area paths and include_children)
* **New Data Source:** `betterado_team_field_values` reads the area paths a team owns
* **New Resource:** `betterado_board_card_settings` sets which fields are shown on the cards of a team's Kanban board
* **New Data Source:** `betterado_board_card_settings` reads which fields are shown on the cards of a team's Kanban board
* Add the `betterado_board_rows` resource and data source to manage and read the swimlanes (rows) of a team's board.
* Wire the Azure DevOps work SDK client into the provider's aggregated client.
* **New Resource:** `betterado_team_iteration_capacity` writes the whole capacity of one iteration of a team in one authoritative replace (every member's activities with hours per day, and days off); destroying it resets every member. Do not combine it with `betterado_team_member_capacity` on the same iteration.
* **New Data Source:** `betterado_team_iteration_capacity` reads the capacity of every member of a team in one iteration with the totals the service computes (total capacity per day, total days off).
* **New Resource:** `betterado_board_chart` manages the settings of a chart of a team's board (cumulative flow start date, hide incoming and outgoing column).
* **New Resource:** `betterado_team_iteration_days_off` manages the days the whole team is off in one of its iterations.
* **New Data Source:** `betterado_board_chart` reads the settings of a chart of a team's board.
* **New Data Source:** `betterado_team_iteration_days_off` reads the days the whole team is off in an iteration.
* **New Data Source:** `betterado_board_column_suggested_values` reads the board column names in use in a project or the organization.
* **New Data Source:** `betterado_boards` lists the Kanban boards of a team
* **New Data Source:** `betterado_board_charts` lists the charts of a team's board
* **New Data Source:** `betterado_team_iterations` lists the iterations a team has subscribed to, optionally only the current one (`timeframe`)
* **New Data Source:** `betterado_board_row_suggested_values` reads the board row names in use in a project or the organization
* **New Resource:** `betterado_board_options` sets the options of a team's board (write-only: the API offers no way to read them back)
* **New Data Source:** `betterado_team_backlogs` lists the backlog levels of a team.
* **New Data Source:** `betterado_delivery_plans` lists the delivery plans of a project.
* **New Resource:** `betterado_taskboard_card_settings` sets the fields shown on a team's taskboard cards (write-only: the service offers no read, so there is no drift detection or import).
* **New Resource:** `betterado_taskboard_card_rules` sets the card styling and tag colour rules of a team's taskboard (write-only: the service offers no read, so there is no drift detection or import).
* betterado_release_definition: new triggers[].package_trigger block (alias) for package feed release triggers.
* betterado_release_definition: new triggers[].cd_artifact_trigger[].trigger_conditions for tag filters and flags that differ per branch (mutually exclusive with branch_filters, tag_filter, use_build_definition_branch and create_release_on_build_tagging).
* betterado_release_definition: new attributes comment, is_disabled, force_delete and properties.
* betterado_release_definition: new computed attributes created_by, created_on, modified_by, modified_on, is_deleted, last_release_id, source and stages[].badge_url.
* betterado_release_definition: workflow tasks and gate tasks gain ref_name, environment and override_inputs; gate tasks also gain continue_on_error and a computed check_config.
* betterado_release_definition stages[].process_parameters[].data_source_binding manages the data source bindings of a stage's process parameters (data_source_name, endpoint_id, endpoint_url, headers, parameters and the callback and initial context templates).
* betterado_release_definition: stages[].process_parameters[].source_definition[] (auth_key, endpoint, key_selector, selector, target) manages the source definitions of a stage's process parameters.
* **New Resource:** `betterado_release_definition_environment_template` manages a reusable release stage template; the release service cannot change a template in place, so changing any argument replaces it
* **New Data Source:** `betterado_release_definition_environment_template` reads a release stage template (built-in ones included) by id or name
* **New Resource:** `betterado_release_settings` manages retain_build of the default release retention policy of a project (the one release retention or compliance setting the service lets a project change); the other values are exposed read-only
* **New Data Source:** `betterado_release_settings` reads the release retention and compliance settings of a project
* **New Resource:** `betterado_release_organization_pipeline_settings` (organization-wide release pipeline settings: `org_enforce_job_auth_scope`, computed `has_manage_pipeline_policies_permission`)
* **New Data Source:** `betterado_release_organization_pipeline_settings`
* New Resource: `betterado_release_folder_permissions` manages the permissions of a principal on a release folder.
* New Data Source: `betterado_release_folders` lists the release folders of a project, optionally in `ascending` or `descending` order.
* New Data Source: `betterado_release` reads one release with its status, definition, artifacts and stages.
* New Data Source: `betterado_release_agent_artifacts` lists the agent artifact definitions of a release.
* New Data Source: `betterado_release_approval_history` reads the approval record and history of a release approval step.
* New data source `betterado_release_approvals` lists the release approval queue of a project with status, type, assignee, release and order filters.
* New data source `betterado_release_artifact_types` lists the artifact types a release definition can use, with their inputs.
* New data source `betterado_release_changes` lists the changes (commits) associated with a release.
* New data source `betterado_release_definition_environment_templates` lists the release stage templates of a project.
* New data source `betterado_release_definition_environments` lists the release definition stages that use a task group or carry given properties.
* New data source `betterado_release_definition_source_branches` reads the source branches of a release definition's artifacts.
* New data source `betterado_release_definition_tags` reads the tags in use on a project's release definitions, or those of one release definition.
* New data source `betterado_release_deployment_resource` reads a deployment tracking record as JSON.
* New data source `betterado_release_deployments` lists a project's release deployment history with optional filters.
* New data source `betterado_release_environment` reads the state and deployment attempts of one stage of a release.
* New data source `betterado_release_environment_tasks` lists the tasks that ran in a stage of a release.
* **New Data Source:** `betterado_release_history`
* **New Data Source:** `betterado_release_issues`
* **New Data Source:** `betterado_release_manual_intervention`
* **New Data Source:** `betterado_release_manual_interventions`
* **New Data Source:** `betterado_release_tags`
* **New Data Source:** `betterado_release_task_attachments`
* **New Data Source:** `betterado_releases` lists the releases of a project with filters for definition, status, creator, creation time, artifact, tags and path
* **New Data Source:** `betterado_release_work_items` reads the work items linked to a release

ENHANCEMENTS:

* resource `betterado_wiki`: new computed attributes `is_disabled` and `properties`, and `versions` (optional, computed) to publish several branches of a code wiki; a changed `version` is now sent on update
* resource `betterado_wiki`: import also accepts `<project>/<wiki name>`; `project_id`, `repository_id` and `name` are validated at plan time; a codeWiki must set `repository_id`, `mapped_path` and `version` (or `versions`) and a projectWiki may not
* `betterado_wiki_page` gains `order` to position a page among its siblings and `comment` to set the commit message of each page operation
* `betterado_wiki_page` gains the computed attributes `git_item_path`, `is_parent_page`, `is_non_conformant` and `remote_url`
* `betterado_project` has a `timeouts` block (`create`, `read`, `update`, `delete`).
* `data.betterado_project` requires exactly one of `name` and `project_id`, and `project_id` must be a UUID (BREAKING: a project name in `project_id` is now rejected; use `name`).
* `betterado_serviceendpoint_generic`, `betterado_serviceendpoint_checkmarx_sca` and `betterado_serviceendpoint_dynamics_lifecycle_services` support `terraform import` by `<project id or name>/<service endpoint id>`
* `betterado_securityrole_assignment` exposes the computed attributes `identity_display_name`, `identity_unique_name`, `role_display_name`, `role_allow_permissions`, `role_deny_permissions`, `role_identifier`, `role_description`, `access` and `access_display_name`.
* `betterado_securityrole_assignment` accepts a `timeouts` block for create, update and delete (default 10 minutes).
* `betterado_build_definition` gains `description`, `build_number_format`, `badge_enabled`, `job_timeout_in_minutes`, `job_cancel_timeout_in_minutes`, `comment`, `demands` and `drop_location`.
* `betterado_build_definition` exports `agent_pool_id`, `agent_pool_is_hosted`, `authored_by`, `created_date`, `draft_of`, `drafts` and `repository.name`.
* `betterado_build_definition` `agent_specification` is now sent to the API as `process.target.agentSpecification` (the service honours it only for classic pipelines).
* betterado_workitemtrackingprocess_workitemtype resource: new computed attributes customization, behaviors, states, layout (system_controls, extensions), and the page, section, group and control fields (label, order, visible, locked, inherited, overridden, is_contribution, contribution, control_type, read_only, metadata, watermark, height).
* betterado_workitemtrackingprocess_workitemtype data source: new computed attributes behaviors, states and layout (pages, system_controls, extensions), so page, group and control ids of system and inherited work item types can be looked up.
* `betterado_team` exposes the computed attributes `project_name`, `identity_url` and `identity_descriptor` (the legacy `Microsoft.TeamFoundation.Identity;...` descriptor).
* `data.betterado_team` exposes `project_name`, `identity_url` and `identity_descriptor`, and can look a team up by `team_id` as an alternative to `name` (exactly one of the two).
* `betterado_workitemtrackingprocess_process`: new computed `projects` attribute listing the projects that use the process.
* betterado_git_repository: new computed attributes project_name, is_in_maintenance, valid_remote_urls and parent_repository; parent_repository_id is refreshed from the service (an imported fork reports its parent) and forces a new repository when it changes.
* betterado_git_repository: new optional initialization settings source_overwrite, delete_service_endpoint_after_import, source_ref (limit a fork to one branch) and the TFVC import settings tfvc_path, tfvc_import_history, tfvc_import_history_duration_in_days (source_type Tfvc).
* betterado_git_repository: plan-time validation of name (not empty, no leading or trailing whitespace), default_branch (refs/heads/ ref) and initialization.service_connection_id (UUID).
* data.betterado_git_repository: can look a repository up by repository_id (exactly one of name and repository_id) and exposes project_name, is_in_maintenance, valid_remote_urls, parent_repository_id and parent_repository.
* betterado_group gains member_of (parent groups joined at creation and reconciled on update; only the listed parents are managed), is_deleted, and now accepts a chosen group_id (storage key) and descriptor at creation.
* betterado_group validates scope as a UUID, group_id as a UUID and descriptor as a well-formed group descriptor at plan time.
* data betterado_group exposes description, mail, domain, principal_name, subject_kind and is_deleted, and finds a group by descriptor, group_id or origin_id as well as by name.
* `betterado_agent_queue`: new `authorize_pipelines` argument authorizes all pipelines to use the queue at creation and can be changed in place; it tracks the current setting when omitted.
* `betterado_agent_queue`: new computed attributes `pool_name`, `pool_is_hosted`, `pool_is_legacy`, `pool_type`, `pool_options`, `pool_scope` and `pool_size` describing the backing agent pool.
* `data.betterado_agent_queue`: new `queue_id` argument to look a queue up by id, and new computed `pool_name`, `pool_is_hosted`, `pool_is_legacy`, `pool_type`, `pool_options`, `pool_scope` and `pool_size` attributes.
* betterado_variable_group: new `variable[].is_read_only` attribute, and computed `type`, `is_shared`, `created_by`, `created_on`, `modified_by`, `modified_on` and `key_vault[].last_refreshed_on`; the data source exposes the same.
* `betterado_environment` resource and data source: new computed attributes `created_by`, `created_on`, `last_modified_by`, `last_modified_on` and `resources` (the resources registered in the environment, with id, name, type and tags).
* `betterado_environment` resource: `project_id` must be a UUID and `name` is validated against the Azure DevOps environment-name rules at plan time.
* `betterado_environment` data source: exactly one of `environment_id` and `name` must be set, `project_id` must be a UUID and `name` must not be blank; previously a missing or doubled lookup key returned an arbitrary environment.
* resource/betterado_agent_pool: `name` rejects blank values and `pool_type` is validated against automation and deployment.
* resource/betterado_serviceendpoint_azurecr: add `role`, `access_token` and `access_token_fetching_method` for automatically created service principals.
* resource/betterado_serviceendpoint_azurecr: expose computed `registry_id`, `login_server`, `creation_mode` and `workload_identity_federation_issuer_type`.
* resource/betterado_serviceendpoint_azurecr: `service_endpoint_authentication_scheme` is validated at plan time, and combinations the service cannot honour (`credentials` with `ManagedServiceIdentity`, a key together with a certificate, `role` or `access_token` with `credentials`) are rejected at plan time.
* data-source/betterado_serviceendpoint_azurecr: add `description`, `workload_identity_federation_issuer` and `workload_identity_federation_subject`; a lookup by name also finds connections the service flags as failed, and a lookup by name or by id checks the endpoint type.
* `betterado_build_definition` exports `latest_build` (id, build number, status, result, source branch and version, queue, start and finish time).
* `betterado_build_definition` gains `properties` and `process_type`, `repository.checkout_submodules`, `repository.clean`, `repository.root_folder` and `repository.properties`, and `pull_request_trigger.forks.allow_full_access_token`.
* `betterado_build_definition` `pull_request_trigger.comment_required` accepts `NonTeamMembersAndNonContributors`.
* `betterado_build_definition` exports `quality`, `queue_id`, `process_resources` and `latest_completed_build`.
* data.betterado_build_definition returns the CI trigger overrides (`batch`, `branch_filter`, `path_filter`, `max_concurrent_builds_per_branch`, `polling_interval`, `polling_job_id`), the pull request trigger overrides and forks, the gated check-in trigger and the server job execution options.
* data.betterado_build_definition reports `schedules`, `build_completion_trigger`, the settings of each classic job (`name`, `ref_name`, `condition`, timeouts, `job_authorization_scope`, `dependencies`), and `description`, `comment`, `build_number_format`, `badge_enabled`, `job_timeout_in_minutes`, `job_cancel_timeout_in_minutes`, `demands`, `drop_location`, `created_date`, `authored_by`, `draft_of`, `drafts`, `agent_pool_id` and `agent_pool_is_hosted`.
* data.betterado_build_definition reports the `variables`, `target` (`type`, `agent_specification`, `allow_scripts_auth_access_option`, `demands`, `execution_options`, `queue`) and `steps` of each classic job.
* data.betterado_build_definition reports `option`, `process_parameters`, `process_resources` and `process_type`.
* data.betterado_build_definition reports `tags`, `variable_groups`, `properties`, `retention_rule`, `uri`, `type`, `quality`, `queue_id`, `web_url` and `yaml_errors`.
* data.betterado_build_definition reports the `checkout_submodules`, `clean`, `root_folder` and `properties` of its `repository`.
* `betterado_branch_policy_min_reviewers` exposes the computed `revision`, `created_by` and `created_date` attributes and the optional `is_enterprise_managed` attribute.
* `betterado_branch_policy_min_reviewers` validates `settings.scope.match_type` (Exact, Prefix or DefaultBranch; default Exact).
* `betterado_branch_policy_status_check`: new computed attributes `revision`, `created_by` and `created_date`, and a new optional `is_enterprise_managed` attribute.
* `betterado_branch_policy_status_check`: create and update now take state from the service's write response instead of a follow-up read.
* `betterado_repository_policy_max_file_size` exposes `revision`, `created_by` and `created_date`, and accepts `is_enterprise_managed` and `use_uncompressed_size`.
* `betterado_repository_policy_max_file_size.max_file_size` accepts any positive size in MiB (for example 25 or 1.5), no longer only 1, 2, 5, 10, 50, 100 and 200.
* `betterado_branch_policy_auto_reviewers` exposes the computed `revision`, `created_by` and `created_date` attributes and the optional `is_enterprise_managed` attribute.
* `betterado_branch_policy_auto_reviewers` validates `settings.scope.match_type` (Exact, Prefix or DefaultBranch; default Exact).
* `betterado_branch_policy_build_validation` exposes the computed `revision`, `created_by` and `created_date` attributes.
* `betterado_branch_policy_build_validation` accepts `is_enterprise_managed` and reads it back.
* `betterado_branch_policy_build_validation` builds its state from the create and update responses instead of a read issued straight after the write.
* `betterado_branch_policy_comment_resolution`: new computed attributes `revision`, `created_by` and `created_date`, and new optional `is_enterprise_managed`
* `betterado_branch_policy_comment_resolution`: `settings.scope.match_type` is validated (Exact, Prefix, DefaultBranch) and defaults to Exact
* `betterado_branch_policy_merge_types` gains computed `revision`, `created_by` and `created_date`, and optional `is_enterprise_managed`.
* `betterado_branch_policy_merge_types` Create and Update build state from the write response instead of a read issued straight after the write.
* resource/betterado_branch_policy_work_item_linking: add `revision`, `created_by` and `created_date` computed attributes and an optional `is_enterprise_managed` attribute
* `betterado_repository_policy_case_enforcement` exposes `revision`, `created_by` and `created_date`, and accepts `is_enterprise_managed`.
* `betterado_repository_policy_case_enforcement` accepts the other settings of the Git repository settings policy: `reject_dot_git`, `revert_enabled`, `strict_vote_mode`, `repo_pull_request_as_draft_by_default`, `repo_pull_request_auto_complete_by_default`, `inherit_pull_request_creation_mode`, `optimized_by_default`, `detect_rename_false_positives_by_default`, `copilot_reviewer_enabled`, `copilot_review_effort_level`, `gvfs_only`, `gvfs_exempt_users`, `gvfs_allowed_version_ranges`, `allowed_fork_targets` and `breadcrumb_days`.
* `betterado_repository_policy_author_email_pattern` exposes `revision`, `created_by` and `created_date`, and accepts `is_enterprise_managed`.
* `betterado_repository_policy_file_path_pattern` exposes `revision`, `created_by` and `created_date` and accepts `is_enterprise_managed`.
* `betterado_repository_policy_max_path_length` - add computed `revision`, `created_by`, `created_date` and optional `is_enterprise_managed`
* betterado_repository_policy_reserved_names: new computed attributes revision, created_by and created_date, and an optional is_enterprise_managed
* `betterado_project_pipeline_settings` manages `disable_classic_release_pipeline_creation`, `disable_implied_yaml_ci_trigger`, `enable_shell_tasks_args_sanitizing`, `enable_shell_tasks_args_sanitizing_audit`, `disable_classic_build_pipeline_creation`, `disable_classic_pipeline_creation`, `builds_enabled_for_forks`, `audit_enforce_settable_var` and `enforce_even_stricter_job_auth_scope_in_run_related_apis`, and reports `allow_projects_to_enable_pipeline_failure_analysis` (read-only).
* destroying `betterado_project_pipeline_settings` now restores the settings the project had when Terraform took it over (resources created before this release, and imported ones, leave the settings as they are).
* `betterado_project_pipeline_settings` waits for the service to report a write before storing state, and fails with a clear error naming a setting an organization policy pins to another value.
* betterado_project_pipeline_settings manages nine more settings: enforce_job_scope_for_forks, enforce_no_access_to_secrets_from_forks, enforce_referenced_github_repo_scoped_token, fork_protection_enabled, is_comment_required_for_pull_request, project_pipeline_failure_analysis_enabled, require_comments_for_non_team_member_and_non_contributors, require_comments_for_non_team_members_only and restrict_eol_node_versions (Optional and Computed; the originals are restored on destroy). The service ignores the fork and pull-request settings on private projects: Terraform reports the unapplied setting as an error instead of storing it.
* data.betterado_projects now returns description, visibility, abbreviation, default_team_image_url, last_update_time and revision for each project.
* data source betterado_teams: each listed team now has descriptor, project_name, identity_url and identity_descriptor; new optional arguments skip and mine.
* `betterado_team_members` can now be imported with `<project_id>/<team_id>` (imported in `add` mode with every current member).
* `betterado_team_administrators` can be imported with `<project_id>/<team_id>` or `<project_id>/<team_id>/<mode>`.
* betterado_workitemtrackingprocess_inherited_control now exports the computed attributes control_type, inherited, overridden, is_contribution, height and contribution.
* betterado_workitemtrackingprocess_inherited_page exports page_type, locked, inherited, overridden, is_contribution, contribution and sections (with groups and controls).
* `betterado_workitemtrackingprocess_page` exports `page_type`, `locked`, `inherited`, `overridden`, `sections[*].overridden` and `sections[*].groups`.
* `betterado_workitemtrackingprocess_system_control` gains `metadata` and `watermark` (writable) and `is_contribution` (computed).
* `betterado_workitemtrackingprocess_rule` exposes the computed `customization_type` (`system`, `inherited` or `custom`).
* resource betterado_workitemtrackingprocess_field now exports the computed attributes name, description and type.
* resource betterado_workitemtrackingprocess_field waits for the service to reflect a create or update before writing state.
* `betterado_workitemtrackingprocess_inherited_state` now exposes the computed attributes `color`, `state_category`, `order` and `customization_type`.
* `betterado_workitemtrackingprocess_state` exposes the computed `customization_type` and `hidden` attributes
* `betterado_workitemtrackingprocess_workitemtypes` data source returns `behaviors`, `states` and `layout` for every work item type
* `betterado_git_pull_request` gains `source_repository_id` (pull request from a fork), `merge_options`, `properties` and `work_item_ids`.
* `betterado_git_pull_request` gains the computed `merge_status`, `last_merge_source_commit_id`, `last_merge_target_commit_id`, `merge_failure_type`, `merge_failure_message`, `supports_iterations` and `reviewers`.
* `betterado_git_pull_request` changing `target_branch` now retargets the pull request in place instead of replacing it.
* `betterado_git_repository_file` resource: new computed `commit_id`, `object_id`, `original_object_id`, `is_symlink`, `is_folder`, `git_object_type`, `content_metadata`, `last_change_commit_id`, `author_date`, `author_image_url`, `committer_date`, `committer_image_url`.
* `betterado_git_repository_file` data source: new computed `content_base64`, `author_name`, `author_email`, `author_date`, `committer_name`, `committer_email`, `committer_date`, `object_id`, `original_object_id`, `is_folder`, `is_symlink`, `git_object_type`, `content_metadata`, `last_change_commit_id`.
* `betterado_git_repository_file`: `file` and `branch` are validated at plan time (`branch` must be a full `refs/heads/...` ref); the data source validates exactly one of `branch`, `tag`, `commit_id` at plan time.
* `betterado_git_repository_branch` rejects at plan time conflicting `ref_branch`/`ref_tag`/`ref_commit_id`, a `ref_commit_id` that is not a 40 character SHA-1, and a `name` with the `refs/heads/` prefix; create and update now wait until the service serves the written branch and lock.
* data source betterado_git_repositories lists is_fork, parent_repository_id, is_in_maintenance, valid_remote_urls and project_name for each repository, and takes include_all_urls to have the service return every clone URL.
* `betterado_feed` gains `description`, `badges_enabled`, `hide_deleted_package_versions`, `upstream_enabled`, `is_enabled`, `default_view_id`, `allow_upstream_name_conflict` and an `upstream_source` list (replaces the whole list; `[]` removes every source).
* `betterado_feed` exports the computed `capabilities`, `deleted_date`, `fully_qualified_id`, `fully_qualified_name`, `is_read_only`, `permanent_deleted_date`, `project_name`, `project_visibility`, `scheduled_permanent_delete_date`, `upstream_enabled_changed_date`, `view`, `view_id` and `view_name`.
* `betterado_feed` validates the feed name at plan time (at most 64 characters, no whitespace, no leading underscore or period, no trailing period, none of the characters the service rejects).
* `betterado_feed` `upstream_source` elements gain `id`, `display_location`, `status`, `status_details` (computed) and the optional `internal_upstream_collection_id`, `internal_upstream_feed_id`, `internal_upstream_project_id`, `internal_upstream_view_id`, `service_endpoint_id` and `service_endpoint_project_id`.
* `data.betterado_feed` exports `description`, `badges_enabled`, `hide_deleted_package_versions`, `is_enabled`, `is_read_only`, `capabilities`, `default_view_id`, `fully_qualified_id`, `fully_qualified_name`, `deleted_date` and `permanent_deleted_date`.
* data source betterado_feed exposes project_name, project_visibility, upstream_enabled, upstream_enabled_changed_date, scheduled_permanent_delete_date and the upstream_source list (id, name, protocol, location, display_location, upstream_source_type, the internal_upstream_* and service_endpoint_* references, status, status_details, deleted_date).
* data source betterado_feed read through a view (name = "<feed>@<view>") fills view, view_id and view_name.
* `betterado_feed_permission` exposes the computed attribute `is_inherited_role`.
* `betterado_feed_retention_policy` builds state from the write response (polling a bounded, stale-tolerant read when needed), tolerates an already-deleted policy on destroy, and validates import IDs as `<feedId>` or `<projectId>/<feedId>` UUIDs.
* betterado_workitem exposes the server-computed reason, created_by, created_date, changed_by, changed_date, comment_count, rev, comment_version_ref, state_change_date, revised_date, authorized_as, authorized_date, watermark, team_project, area_id, iteration_id, the read-only board_column, board_lane and board_column_done, and a fields map of the whole server field bag; relations gains the link attributes.
* betterado_workitem builds state from the create and update response instead of a follow-up read.
* betterado_workitem validates additional_fields_json as a JSON object and each tag (no semicolon, trimmed, case-insensitively unique).
* `betterado_workitemquery`: import by `<project_id>/<query_id>`; `wiql`, `parent_id` and `area` are now read back, so imported queries and queries edited or moved in the portal are detected.
* `betterado_workitemquery`: new read-only attributes `columns`, `sort_columns`, `query_type`, `query_recursion_option`, `filter_options`, `clauses`, `link_clauses`, `source_clauses`, `target_clauses`, `is_invalid_syntax`, `created_by`, `created_date`, `last_modified_by`, `last_modified_date`, `last_executed_by`, `last_executed_date`.
* `betterado_workitemquery`: `wiql` is validated against the service at plan time.
* `betterado_workitemquery`: new `is_deleted` argument (only `false`) restores a query that was deleted outside Terraform.
* `betterado_workitemquery`: changing `parent_id` or `area` moves the query in place instead of replacing it.
* `betterado_workitemquery_folder` renames (`name`) and moves (`parent_id`, `area`) a folder in place, keeping its id and the queries inside it, instead of destroying and recreating it.
* `betterado_workitemquery_folder` can be imported with `<project_id>/<folder_id>`, and `parent_id`/`area` are refreshed from the server path so a folder moved in the portal is detected.
* `betterado_workitemquery_folder` exposes `path`, `is_public`, `has_children`, `children`, `created_by`, `created_date`, `last_modified_by`, `last_modified_date` and `is_deleted`; a folder soft-deleted outside Terraform is restored (with its descendants) on the next apply.
* data source `betterado_area` exposes `node_id`, `structure_type` and `attributes`, and each child exposes `node_id` and `attributes`.
* data source `betterado_area` accepts `depth` to read the whole tree below an area; `children` lists every descendant depth first.
* data source `betterado_iteration` exposes `attributes` (start and finish dates), `node_id` and `structure_type`, and each child carries `node_id` and `attributes`.
* data source `betterado_iteration` gains `depth` to fetch descendants to any level; `children` then lists every descendant depth first.
* `betterado_workitemtracking_field` gains `is_deleted` (computed; a field found soft-deleted is restored on the next apply) and an optional `project_id` that the create request is sent under.
* `betterado_workitemtracking_field` is built from the create and update responses instead of a read straight after the write, and import accepts `<project_id>/<reference_name>`.
* betterado_notification_subscription: new attributes description, channel_use_custom_address, admin_settings (block_user_opt_out) and read-only diagnostics.
* betterado_notification_subscription: Create and Update build state from the service's write response.
* `betterado_notification_subscription` gains writable `status` (`enabled` or `disabled`) and `status_message`.
* `betterado_notification_subscription` `project_id` is now optional; omitting it scopes the subscription to the whole organization.
* `betterado_notification_subscription` exposes computed `flags`, `permissions`, `modified_date`, `scope_name`, `extended_properties`, `subscriber_descriptor`, `subscriber_display_name`, `last_modified_by_id`, `last_modified_by_display_name`, `last_modified_by_descriptor`, `last_modified_by_is_deleted_in_origin` and the `diagnostics.evaluation_tracing_*` window and counters; the data source gains the same values.
* `betterado_notification_subscription` `filter_type` is validated: it must be `Expression`, `Actor` or `Artifact`; changing it to or from `Artifact` replaces the subscription.
* `betterado_notification_subscription` gains `filter_clause` and `filter_group` to describe the expression criteria as structured clauses and groups, and a computed `filter_max_group_level`; the service derives group levels and the maximum, so `filter_group[].level` and `filter_max_group_level` are read-only.
* `betterado_notification_subscription` supports `filter_type` `Actor` with `filter_inclusions` and `filter_exclusions`, and `filter_type` `Artifact` (follow a work item) with `filter_artifact_id` and `filter_artifact_type`; the computed `filter_artifact_uri` reports the artifact URI the service fills in (it cannot be set: the service refuses a write by URI).
* `betterado_notification_subscription` exposes computed `subscriber_is_deleted_in_origin` and `user_settings.opted_out`.
* `betterado_notification_subscription` validates `subscriber_id` as an identity UUID.
* the `betterado_notification_subscription` data source accepts `query_flags` and exposes the filter roles, artifact, structured criteria, `subscriber_is_deleted_in_origin` and `user_settings`.
* `betterado_extension` now exports the installed extension's manifest and install state: `base_uri`, `fallback_base_uri`, `marketplace_base_uri`, `demands`, `event_callbacks`, `files`, `flags`, `language`, `licensing`, `manifest_version`, `restricted_to`, `service_instance_type`, `last_published`, `registration_id`, `install_state_last_updated`, `install_state_installation_issues`, `install_state_flags` and `last_version_check`.
* `betterado_extension` accepts `uninstall_reason` and `uninstall_reason_code`, sent to the service when the extension is uninstalled.
* `betterado_extension` rejects an empty or whitespace-only `publisher_id` or `extension_id` at plan time.
* `betterado_feature` accepts `service_host` to read a feature definition that only another service host of the organization serves (vsrm, feeds, vssps, vsaex, extmgmt, auditservice).
* resource betterado_feature_flag accepts change_reason and change_reason_code, recorded by the service when the state is set.
* betterado_feature_flag validates scope_name (only project) and scope_value (a project id) at plan time, and requires both or neither.
* `betterado_servicehook_webhook_tfs`: validate `repository_id` as a UUID, `build_status`, `merge_result` and `notification_type` against the service's allowed values, `basic_auth_username` and `basic_auth_password` (no whitespace, at most 256 characters) and `http_headers` names and values.
* `betterado_servicehook_webhook_tfs`: validate `repository_id` as a UUID on `repository_deleted`, `repository_forked`, `repository_renamed` and `repository_status_changed`, `tfvc_checkin.path` (must start with `$/`, none of `& < > ' "`) and `work_item_commented.comment_pattern` (a non-whitespace character, none of `& < > ' "`, at most 1024 characters) at plan time.
* `betterado_servicehook_storage_queue_pipelines` adds `status`, `resource_version`, `resource_details_to_send`, `messages_to_send`, `detailed_messages_to_send`, `business_justification`, `team_id` and `subscriber_id`.
* `betterado_servicehook_storage_queue_pipelines` exposes the computed `created_by`, `created_date`, `modified_by`, `modified_date`, `event_description`, `action_description`, `probation_retries` and `last_probation_retry_date`.
* resource/betterado_serviceendpoint_azurerm: add `role`, `access_token`, `access_token_fetching_method` and `obo_authorization` for automatically created service principals.
* resource/betterado_serviceendpoint_azurerm: expose computed `app_object_id`, `spn_object_id`, `az_spn_role_assignment_id`, `az_spn_role_permissions`, `identity_type`, `scope_level`, `creation_mode`, `is_draft`, `revert_scheme_deadline` and `workload_identity_federation_issuer_type`.
* data-source/betterado_serviceendpoint_azurerm: add `description`.
* betterado_serviceendpoint_* resources and data sources: new computed attributes is_ready, is_shared, is_outdated, created_by, modified_by, readers_group, operation_status, creation_date, modification_date, service_endpoint_project_references and data.
* betterado_serviceendpoint_* resources: new optional attributes owner, is_disabled and service_management_reference.
* betterado_serviceendpoint_azurerm and betterado_serviceendpoint_azurecr: new optional attribute delete_service_principal, which also deletes the service principal Azure DevOps created in automatic mode.
* betterado_serviceendpoint_* resources: create and update wait until the service endpoint is ready and report a failed operation status as an error.
* `betterado_serviceendpoint_generic_v2` and its data source expose the computed `is_ready`, `is_shared`, `owner` and `created_by`; the data source also exposes `shared_project_ids` and `parameters` (the same map as `data`).
* `betterado_serviceendpoint_generic_v2` `server_url` accepts any URL scheme (for example `ssh://`, `svn://`, `tcp:`), not only http and https.
* `betterado_serviceendpoint_generic_v2` data source requires exactly one of `id` and `name` at plan time and marks `authorization_parameters` sensitive.
* `betterado_serviceendpoint_kubernetes` exposes `azure_subscription.spn_id`, `spn_key`, `spn_creation_method`, `azure_access_token`, `azure_access_token_fetching_method`, `create_namespace`, `create_or_reuse_namespace` and `operation_type`, and `service_account.is_created_from_secret_yaml`.
* `betterado_serviceendpoint_kubernetes` exposes the computed `service_account_name`, `secret_name` and `role_binding_name` the service records when it provisions a service account.
* `betterado_serviceendpoint_kubernetes` validates `authorization_type` and requires the matching `azure_subscription`, `kubeconfig` or `service_account` block at plan time.
* betterado_serviceendpoint_bitbucket `username` and `password` are now optional (the legacy scheme is withdrawn by Azure DevOps in June 2026); exactly one complete credential set is required.
* betterado_serviceendpoint_bitbucket exposes the computed `display_name` and `avatar_url` of the owning Bitbucket account.
* the betterado_serviceendpoint_bitbucket data source exposes `username` and `description`.
* `betterado_serviceendpoint_github` accepts the `auth_personal` and `auth_oauth` block syntax (alongside the existing `personal_access_token` and `oauth_configuration_id` attributes); an `auth_personal` block without a token takes it from `AZDO_GITHUB_SERVICE_CONNECTION_PAT`.
* `betterado_serviceendpoint_github` supports GitHub App (Azure Pipelines) authentication with the new `installation_name` and `app_configuration_id` attributes.
* the `betterado_serviceendpoint_github` data source exposes `description`, `authorization` and `oauth_configuration_id`.
* `betterado_serviceendpoint_github_enterprise`: support import by `<project id or name>/<service endpoint id>`
* `betterado_serviceendpoint_github_enterprise`: add `username` and `password` for basic authentication
* `betterado_serviceendpoint_github_enterprise`: add `accept_untrusted_certs`
* betterado_serviceendpoint_servicefabric validates at plan time that exactly one authentication block is set, that server_certificate_lookup is Thumbprint or CommonName, and that the thumbprint or common name matching the lookup is set (and the other is not).
* betterado_serviceendpoint_servicefabric now reflects the server certificate lookup, thumbprint, common name, username, unsecured and cluster_spn the service holds, so changes made outside Terraform show as drift.
* `betterado_serviceendpoint_externaltfs`: supports `terraform import` (`<project id or name>/<service endpoint id>`)
* `betterado_serviceendpoint_externaltfs`: new `auth_basic` block (`username`, `password`) for the UsernamePassword scheme; exactly one of `auth_personal` and `auth_basic` is required
* `betterado_serviceendpoint_maven`: support `terraform import` by `<project id or name>/<service endpoint id>`
* `betterado_serviceendpoint_maven`: a configuration without exactly one `authentication_token` or `authentication_basic` block is rejected at validate time instead of at apply
* The betterado_serviceendpoint_npm data source exposes description and authorization, looks up only npm endpoints, and requires exactly one of service_endpoint_id or service_endpoint_name.
* `betterado_serviceendpoint_nuget`: support `terraform import` by `<project id or name>/<service endpoint id>`
* `betterado_serviceendpoint_nuget`: exactly one of `api_key`, `personal_access_token` or `username` (with `password`) is now required, and is validated at plan time
* `betterado_serviceendpoint_azure_service_bus` and `betterado_serviceendpoint_dockerregistry` can be imported as `<project id or name>/<service endpoint id>`.
* The `betterado_serviceendpoint_dockerregistry` data source exposes `description`.
* `betterado_serviceendpoint_gcp_terraform` and `betterado_serviceendpoint_generic_git` can be imported by `<project id or name>/<service endpoint id>`.
* betterado_serviceendpoint_jfrog_artifactory_v2 and betterado_serviceendpoint_jfrog_distribution_v2 can be imported with <project id or name>/<service endpoint id>; the token and password stay write-only.
* betterado_serviceendpoint_jfrog_platform_v2 and betterado_serviceendpoint_jfrog_xray_v2 can be imported with <project id or name>/<service endpoint id>.
* `betterado_serviceendpoint_openshift` and `betterado_serviceendpoint_runpipeline` support `terraform import` with `<project id or name>/<service endpoint id>`.
* `betterado_serviceendpoint_snyk`: import by `<project id or name>/<service endpoint id>` (the API token is not returned and shows as a change on the first plan)
* `data.betterado_serviceendpoint_sonarcloud`: new computed attributes `description` and `url`
* `betterado_serviceendpoint_sonarqube`: support `terraform import` by `<project id or name>/<service endpoint id>`
* `betterado_serviceendpoint_ssh`: support `terraform import` by `<project id or name>/<service endpoint id>`
* resource/betterado_serviceendpoint_visualstudiomarketplace: support `terraform import` by `<project id or name>/<service endpoint id>`
* resource/betterado_serviceendpoint_artifactory: support `terraform import` by `<project id or name>/<service endpoint id>`
* betterado_serviceendpoint_black_duck, betterado_serviceendpoint_checkmarx_one and betterado_serviceendpoint_checkmarx_sast can be imported with <project id or name>/<service endpoint id> (secrets are write-only and stay in configuration).
* betterado_serviceendpoint_gitlab, betterado_serviceendpoint_incomingwebhook and betterado_serviceendpoint_jenkins support terraform import by <project id or name>/<service endpoint id>.
* betterado_workitemtrackingprocess_group: create and update now wait until the layout reflects the write instead of trusting the first read.
* `betterado_repository_policy_check_credentials` exposes `revision`, `created_by` and `created_date`, and accepts `is_enterprise_managed`.
* `betterado_serviceendpoint_nexus` and `betterado_serviceendpoint_octopusdeploy`: support `terraform import` by `<project>/<endpoint id>`
* Data source `betterado_service_principal` can look a service principal up by `descriptor` as well as `display_name`, and exposes `service_principal_id`, `application_id`, `subject_kind`, `domain`, `principal_name`, `mail_address`, `directory_alias`, `is_deleted_in_origin`, `meta_type` and `legacy_descriptor`.
* data source `betterado_user` exposes `directory_alias`, `is_deleted_in_origin`, `meta_type`, `user_id` (storage key) and `legacy_descriptor`.
* data source `betterado_users` now returns `subject_kind`, `domain`, `directory_alias`, `is_deleted_in_origin`, `meta_type` and `legacy_descriptor` for each user.
* data source `betterado_users` accepts `scope_descriptor` to list the users of a project or collection scope.
* data source betterado_group_membership: new direction (down/up), container_descriptors and memberships attributes, and subject_descriptors to read several subjects at once; group_descriptor rejects an empty value.
* data source `betterado_groups` now returns `description`, `subject_kind` and `is_deleted` for each group.
* data source `betterado_groups` accepts an optional `subject_types` filter (for example `vssgp`, `aadgp`).
* data source `betterado_descriptor` rejects a `storage_key` that is not a UUID at plan time.
* betterado_pipeline_authorization accepts the resource types securefile and agentpool.
* betterado_pipeline_authorization exports authorized_by and authorized_on, for all-pipelines and per-pipeline authorizations.
* `betterado_check_rest_api`: new computed attributes `target_resource_name`, `check_type_name`, `created_by`, `created_on`, `modified_by`, `modified_on` and `issue`.
* `betterado_check_rest_api`: schema validation restored for `project_id`, `target_resource_id`, `target_resource_type`, `display_name`, `connected_service_name_selector`, `connected_service_name`, `method`, `completion_event`, `retry_interval` and `timeout`.
* `betterado_check_rest_api`: state after create and update is built from the service's write response, so a read that lags behind the write no longer produces an inconsistent result.
* `betterado_check_required_template` gains `timeout` (optional) and the computed `target_resource_name`, `check_type_name`, `created_by`, `created_on`, `modified_by`, `modified_on` and `issue`.
* `betterado_check_required_template` validates `project_id` (UUID), `target_resource_id` (not blank), `target_resource_type`, at least one `required_template` block, `repository_type` and a non-empty `repository_name`, `repository_ref` and `template_path`.
* `betterado_check_branch_control`: new computed attributes `target_resource_name`, `check_type_name`, `created_by`, `created_on`, `modified_by`, `modified_on` and `issue`.
* `betterado_check_branch_control`: new optional attributes `linked_variable_group` and `retry_interval`.
* `betterado_check_branch_control`: `project_id` must be a UUID, `target_resource_id` must not be blank, `target_resource_type` must be one of the six resource types, `timeout` must be between 1 and 2147483647 and `display_name` must not be empty.
* `betterado_check_approval` gains `execution_order` (`anyOrder` or `inSequence`) and `blocked_approvers`.
* `betterado_check_approval` gains the computed attributes `target_resource_name`, `check_type_name`, `created_by`, `created_on`, `modified_by`, `modified_on` and `issue`.
* `betterado_check_approval` validates `project_id` and approvers as UUIDs, `target_resource_id` as non-blank, `target_resource_type` against the six resource types and `timeout` between 1 and 43200.
* `betterado_check_business_hours` gains the optional `linked_variable_group` and `retry_interval` settings.
* `betterado_check_business_hours` gains the computed attributes `target_resource_name`, `check_type_name`, `created_by`, `created_on`, `modified_by`, `modified_on` and `issue`.
* `betterado_check_business_hours` validates `project_id` as a UUID, `target_resource_id` as non-blank, `target_resource_type` against the six resource types, `display_name` as non-empty and `timeout` between 1 and 2147483647.
* `betterado_check_exclusive_lock` gains `lock_behavior` (`sequential` or `runLatest`) and the computed attributes `target_resource_name`, `check_type_name`, `created_by`, `created_on`, `modified_by`, `modified_on` and `issue`.
* `betterado_check_exclusive_lock` validates `project_id` (UUID), `target_resource_id` (not blank), `target_resource_type` (one of the six resource types) and `timeout` (1 to 43200) at plan time.
* `betterado_pipeline`: `yaml_path` can be changed without replacing the pipeline; `configuration_type` accepts every service value; a yaml pipeline without `yaml_path` or a repository is rejected at plan time.
* data source betterado_pipeline_run now exposes pipeline_name, pipeline_folder, pipeline_revision, pipeline_web_url, web_url, final_yaml, tags, template_parameters, variables, resources_repositories, resources_pipelines, resources_containers, resources_builds and yaml_details.
* `betterado_build_folder` exports the computed `created_by`, `created_on`, `last_changed_by` and `last_changed_date` attributes (the last-changed pair is null until the service reports it).
* `betterado_identity_user` data source now exposes provider_display_name, custom_display_name, is_active, is_container, master_id, member_ids, member_of, members, meta_type_id, properties, resource_version, social_descriptor and unique_user_id.
* `betterado_identity_user` data source accepts query_membership, properties_filter, include_restricted_visibility and options, and search_filter LocalGroupName (search Azure DevOps groups only).
* `betterado_identity_user` validates search_filter (General, AccountName, DisplayName, MailAddress, LocalGroupName) and rejects a blank name at plan time.
* data source betterado_identity_group exposes provider_display_name, custom_display_name, is_active, is_container, master_id, meta_type_id, resource_version, social_descriptor, unique_user_id, member_ids, member_of, members and the properties bag.
* data source betterado_identity_group accepts query_membership, include_deleted, recurse and property_names.
* data source betterado_identity_group validates name (not blank) and project_id (UUID) at plan time.
* data source betterado_identity_groups exposes is_active, is_container, custom_display_name, master_id, meta_type_id, properties, resource_version, social_descriptor and unique_user_id on each group.
* data source betterado_identity_groups gains query_membership (None, Direct, Expanded, ExpandedUp, ExpandedDown) and the computed member_ids, member_of and members per group.
* data source betterado_identity_groups gains include_deleted, recurse and properties filters; project_id is validated as a UUID.
* `betterado_pipeline_approval` can now be updated in place (a deferred approval can be approved or rejected; the service resolves an approval once, so a closed decision fails with the service message).
* `betterado_pipeline_approval` accepts `status = "deferred"` with `deferred_to`, and `status = "pending"` with `reassign_to` to hand an approval to another approver; `assigned_approver` selects the step a decision is for.
* `betterado_pipeline_approval` exports `created_on`, `last_modified_on`, `execution_order`, `min_required_approvers`, `blocked_approvers`, `instructions`, `permissions`, `pipeline` and `steps` (with per-step approvers, comment, status, history and timestamps).
* `betterado_pipeline_approval` can be imported using `<project_id>/<approval_id>`; `approval_id`, `reassign_to` and `assigned_approver` are validated as UUIDs at plan time.
* data.betterado_pipeline_approvals now lists approvals through the Azure DevOps SDK and filters by `approval_ids`, `assigned_to`, `state`, `top` and `expand`; `pipeline_run_id` is now optional and validated as a positive integer.
* data.betterado_pipeline_approvals exposes `created_on`, `last_modified_on`, `execution_order`, `min_required_approvers`, `blocked_approvers`, `permissions`, `pipeline` and `steps` (actual and assigned approver, comment, deferred_to, initiated_on, last_modified_by/on, order, permissions, status, history) for each approval.
* `betterado_group_entitlement` gains `description`, `msdn_license_type`, `rule_option`, `remove_group_membership` and `project_entitlements` (project, project group and team placement), and the read-only `subject_kind`, `domain`, `mail_address`, `is_deleted`, `assignment_source`, `license_display_name`, `license_status`, `license_status_message`, `status` and `last_executed`.
* `betterado_group_entitlement` validates `account_license_type`, `licensing_source`, `msdn_license_type` and `rule_option` at plan time.
* resource `betterado_group_entitlement`: add computed attribute `github_license_type`, the GitHub licence type of the group's licence rule.
* resource `betterado_group_entitlement`: add computed attribute `last_updated`, the time the group's licensing rule was last updated (RFC 3339, null when the group has no rule or the token may not read it).
* betterado_service_principal_entitlement exposes date_created, last_accessed_date, group_assignments, assignment_source, license_display_name, license_status, license_status_message, principal_name, subject_kind, domain, mail_address, directory_alias, is_deleted_in_origin, meta_type and application_id and github_license_type.
* betterado_service_principal_entitlement validates account_license_type and licensing_source at plan time.
* `betterado_user_entitlement` exposes `date_created`, `last_accessed_date`, `display_name`, `subject_kind`, `domain`, `mail_address`, `directory_alias`, `meta_type`, `is_deleted_in_origin`, `assignment_source`, `license_display_name`, `license_status`, `license_status_message`, `github_license_type` and `group_assignments` as read-only attributes.
* `betterado_user_entitlement` exposes `account_entitlement` (rights level and reason, licensing origin, assignment, external sync and last update dates) as a read-only attribute.
* `betterado_user_entitlement` accepts `msdn_license_type` and `project_entitlements` (project, project group and team placement).
* `betterado_user_entitlement` rejects invalid `account_license_type`, `licensing_source` and `msdn_license_type` values at plan time.
* `betterado_dashboard` gains `position` (writable; set on create, moved through the dashboard group on update) and the computed `dashboard_scope`, `etag`, `modified_by`, `modified_date`, `widget_ids` and `global_parameters_config`.
* `betterado_dashboard` rejects at plan an empty, blank or over-32-character `name` and a `project_id` or `team_id` that is not a UUID.
* data source `betterado_test_result` now exposes the full test result: `afn_strip_id`, `area`, `associated_bugs`, `automated_test_id`, `automated_test_name`, `automated_test_storage`, `automated_test_type`, `automated_test_type_id`, `build`, `build_reference`, `comment`, `completed_date`, `computer_name`, `configuration`, `created_date`, `custom_fields`, `failing_since`, `iteration_details`, `last_updated_by`, `last_updated_date` and `owner`.
* data source `betterado_test_result` now exposes the rest of the test result: `priority`, `project`, `release`, `release_reference`, `reset_count`, `resolution_state`, `resolution_state_id`, `result_group_type`, `revision`, `run_by`, `stack_trace`, `started_date`, `state`, `sub_results` (the sub result tree flattened depth first, each entry naming its `parent_id`), `test_case`, `test_case_reference_id`, `test_case_revision`, `test_plan`, `test_point`, `test_run` and `test_suite`.
* data source `betterado_test_run` now exposes the whole test run: build, build_configuration, comment, controller, created_date, custom_fields, drop_location, dtl_aut_environment, dtl_environment, dtl_environment_creation_details, due_date, error_message, filter, incomplete_tests, is_automated, iteration, last_updated_by, last_updated_date, not_applicable_tests, owner, phase, pipeline_reference, plan, post_process_state, project, release, release_environment_uri, release_uri, revision, run_statistics, substate, tags, test_message_log_id, test_settings, unanalyzed_tests and web_access_url.
* `betterado_test_plan` gains `description`, `state`, `owner`, `build_id`, `build_definition_id`, `release_definition_id`, `release_environment_definition_id` and `sync_outcome_across_suites`, and the computed `revision`, `updated_by`, `updated_date`, `previous_build_id`, `root_suite_name` and `build_definition_name`.
* The `betterado_test_plan` data source now exposes `description`, `state`, `owner`, `build_id`, `build_definition_id`, `build_definition_name`, `release_definition_id`, `release_environment_definition_id`, `sync_outcome_across_suites`, `revision`, `previous_build_id`, `root_suite_id`, `root_suite_name`, `updated_by` and `updated_date`.
* `betterado_test_suite` gains `default_configuration_ids`, `default_testers`, `inherit_default_configurations` and `requirement_id` (required for `requirementTestSuite`).
* `betterado_test_suite` exposes the computed `revision`, `last_error`, `last_populated_date`, `last_updated_by`, `last_updated_date`, `has_children`, `children`, `plan_name` and `parent_suite_name`.
* `betterado_test_suite` validates `name` (not blank, at most 255 characters), `plan_id`, `parent_suite_id` and the combination of `suite_type` with `query_string` and `requirement_id` at plan time.
* `betterado_test_configuration` gains an Optional/Computed `state` attribute (`active` or `inactive`).
* `betterado_test_configuration` can be imported with `<project_id>/<configuration_id>`.
* `betterado_test_configuration` rejects an empty, blank or over-256-character `name` at plan time.
* betterado_test_variable: name must not be blank or longer than 256 characters; allowed_values must be unique ignoring case and each value at most 256 characters (rejected at plan time).
* betterado_task_group rejects an empty or whitespace-only category, friendly_name and input name at plan time; the betterado_task_group data source id must be a UUID at plan time.
* betterado_task_group builds its state from the create and update responses instead of a read issued straight after the write.
* betterado_task_group validates name, project_id, task and version at plan time again (not blank, UUID, at least one task, exactly one version, non-negative numbers), and its data source validates project_id.
* betterado_task_group and its data source expose the remaining read-only task group fields (owner, package location and type, output variables, pre/post job execution, release notes, restrictions, satisfies, server owned, show environment variables, source definitions and location, visibility, preview, parent definition id).
* `betterado_elastic_pool` adds `os_type`, `orchestration_type`, `max_saved_node_count`, `auto_size` and `authorize_all_pipelines`, and the computed `desired_size`, `offline_since`, `sizing_attempts`, `state`, `agent_queue_id`, `options`, `size`, `target_size`, `created_on`, `created_by`, `owner`, `is_hosted`, `is_legacy`, `scope` and `properties`.
* `betterado_elastic_pool` validates `name`, `service_endpoint_id`, `service_endpoint_scope`, `desired_idle`, `max_capacity` and `time_to_live_minutes` at plan time instead of at apply time.
* `betterado_elastic_pool` creates the pool with `autoProvisionProjectPools` and `authorizeAllPipelines` in the create call, waits for the service to reflect a create or update before storing state, and can be imported as `<project id>/<pool id>` to record `project_id` and `agent_queue_id`.
* data source betterado_agent_pools now returns agent_cloud_id, auto_size, options, owner, created_by, created_on, is_hosted, is_legacy, size, target_size, scope and properties for every pool.
* data source betterado_agent_pools accepts the filters name, pool_type, action_filter, properties and ids.
* `betterado_deployment_group` now exposes computed `machine_tags`, `project_name`, `pool_name`, `pool_is_hosted`, `pool_is_legacy`, `pool_type`, `pool_options`, `pool_scope` and `pool_size`.
* `betterado_deployment_group` validates at plan time that `project_id` is a UUID and `name` is not blank.
* `betterado_environment_resource_kubernetes` supports import (`<project_id>/<environment_id>/<resource_id>`).
* `betterado_environment_resource_kubernetes` exposes computed `type`, `created_by`, `created_on`, `last_modified_by` and `last_modified_on`.
* `betterado_variable_group_variable` gains `is_read_only`; the flag is written on create and update and read back.
* `betterado_variable_group_variable` validates `project_id` (UUID), `variable_group_id` (numeric id) and `name` (not empty), and requires exactly one of `value` and `secret_value`, at plan time.
* data source betterado_connection_data now also exposes properties, provider_display_name, resource_version, social_descriptor, subject_descriptor and unique_user_id on authenticated_user and authorized_user.
* data source betterado_connection_data now also exposes location_service_data.default_access_mapping_moniker, last_change_id64, service_owner and service_definitions (the latter with connect_options = "IncludeServices").
* data source betterado_profile now exposes core_revision, country_name, contact_with_offers, the core_attributes map (descriptor, revision, time_stamp, value per attribute) and application_container.
* data source betterado_profile accepts details and core_attributes_filter to control which profile attributes the service returns.
* `betterado_profile` data source gains `profile_id`, `profile_state`, `revision`, `time_stamp`, `unconfirmed_email_address`, `terms_of_service_version`, `terms_of_service_accept_date`, `avatar_base64`, `avatar_size`, `avatar_is_auto_generated` and `avatar_time_stamp`, and the request options `force_refresh`, `partition` and `with_attributes`.
* `betterado_profile` data source `id` is validated to be `me` or a profile GUID.
* data.betterado_client_config exposes date_created, last_updated, preferred_region, preferred_geography, properties and data of the organization collection.
* data source `betterado_accounts`: `member_id` is validated as a UUID at plan time, and its description now says it is an identity ID, not a graph subject descriptor.
* data source `betterado_accounts`: account fields the service omits are null instead of empty strings.
* data.betterado_security_namespace_token: token templates for the AccountAdminSecurity, BoardsExternalIntegration, DashboardsPrivileges, DistributedTask, Environment, Identity, Library, MetaTask, Plan, ReleaseManagement, UtilizationPermissions, VersionControlItems, WorkItemTrackingAdministration, WorkItemTrackingProvision and Workspaces namespaces.
* data.betterado_security_namespace_token: exactly one of namespace_id and namespace_name is validated at plan time, and namespace_name is matched case-insensitively (a name shared by two namespaces resolves to the one with a token template).
* `betterado_security_namespace` data source: new computed attributes `dataspace_category`, `element_length`, `extension_type`, `is_remotable`, `read_permission`, `separator_value`, `structure_value`, `system_bit_mask`, `use_token_translator`, `write_permission` and `actions[].namespace_id`.
* `data.betterado_security_namespaces` exposes `dataspace_category`, `element_length`, `extension_type`, `is_remotable`, `read_permission`, `separator_value`, `structure_value`, `system_bit_mask`, `use_token_translator` and `write_permission` on each namespace, and `namespace_id` on each action.
* `betterado_security_permissions` exposes the computed `inherit_permissions`, `effective_permissions` and `inherited_permissions` attributes.
* `betterado_security_permissions` accepts a `timeouts` block for create, update and delete (default 5 minutes).
* `betterado_security_permissions` validates `permissions` values at plan time and accepts them in any case (`Allow`, `DENY`).
* `betterado_git_permissions` supports import (`<acl token>/<principal descriptor>`).
* `betterado_git_permissions` exposes the computed `inherit_permissions`, `effective_permissions` and `inherited_permissions` attributes and a `timeouts` block (create, update) for the post-write sync wait.
* `betterado_git_permissions` validates `permissions` values (allow, deny, notset in any letter case) and `branch_name` (requires `repository_id`) at plan time; `main` and `refs/heads/main` no longer force a replacement.
* `betterado_serviceendpoint_permissions` exposes `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and accepts a `timeouts` block for create and update.
* `betterado_serviceendpoint_permissions` accepts permission values in any letter case and rejects values other than allow, deny and notset at plan time.
* `betterado_workitemtrackingprocess_process_permissions` exposes computed `inherit_permissions`, `effective_permissions` and `inherited_permissions`, supports `terraform import` (`<acl token>/<principal descriptor>`), and has a `timeouts` block for create and update (default 10 minutes).
* `betterado_workitemtrackingprocess_process_permissions` validates `permissions` values (`allow`, `deny`, `notset`) case-insensitively at plan time.
* `betterado_area_permissions` exposes computed `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and a `timeouts` block (create, update) bounding the wait for the service.
* `betterado_area_permissions` accepts permission values in any letter case and keeps the configured case, so `Allow` no longer produces a permanent diff.
* `betterado_build_definition_permissions` exposes computed `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and has a `timeouts` block for create and update.
* `betterado_build_definition_permissions` accepts permission values in any letter case and rejects values other than allow, deny or notset at plan time.
* `betterado_build_folder_permissions` exposes the computed `inherit_permissions`, `effective_permissions` and `inherited_permissions`.
* `betterado_build_folder_permissions` accepts a `timeouts` block (create, update) that bounds the wait for the service to report the written permissions.
* `betterado_build_folder_permissions` validates `permissions` values (`allow`, `deny`, `notset`) in any letter case at plan time.
* `betterado_iteration_permissions` exposes `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and accepts a `timeouts` block for create and update.
* `betterado_iteration_permissions` `permissions` values are validated (`allow`, `deny`, `notset`) and compared case-insensitively, so `Allow` no longer produces a permanent diff.
* `betterado_release_definition_permissions` exposes `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and accepts a `timeouts` block (create, update; default 5 minutes).
* `betterado_release_definition_permissions` validates permission values as allow, deny or notset in any case and keeps the case as written.
* `betterado_servicehook_permissions`: add `inherit_permissions`, `effective_permissions` and `inherited_permissions` computed attributes and a `timeouts` block (create, update)
* `betterado_servicehook_permissions`: support `terraform import` with `<PublisherSecurity[/project id]>/<principal descriptor>`
* `betterado_tagging_permissions` exposes the computed `inherit_permissions`, `effective_permissions` and `inherited_permissions` attributes and a `timeouts` block (create, update; default 5 minutes).
* `betterado_tagging_permissions` validates `permissions` values as allow, deny or notset in any letter case at plan time and keeps the case as written.
* `betterado_workitemquery_permissions` exposes `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and a `timeouts` block for create and update.
* `betterado_library_permissions` exposes computed `inherit_permissions`, `effective_permissions` and `inherited_permissions`, and a `timeouts` block (create, update) for the sync wait.
* `betterado_library_permissions` validates permission values (`allow`, `deny`, `notset`, any letter case) at plan time and no longer diffs on mixed-case values.
* resource/betterado_project_permissions: add computed `inherit_permissions`, `effective_permissions` and `inherited_permissions`, a `timeouts` block for the permission sync wait, and import by `<project token>/<principal>`
* resource/betterado_project_permissions: `permissions` values are validated as `allow`, `deny` or `notset` ignoring case
* `betterado_variable_group_permissions` exposes `inherit_permissions`, `effective_permissions` and `inherited_permissions`, supports `terraform import` (ID `Library/<project id>/VariableGroup/<variable group id>/<principal descriptor>`) and has a `timeouts` block (create, update; default 10 minutes).
* `betterado_variable_group_permissions` accepts `allow`, `deny` and `notset` in any letter case and no longer shows a permanent diff for `Allow`; other values are rejected at plan time.
* Every `betterado_*_permissions` resource (all twenty) shows a plan-time warning when a plan that creates or updates it with `replace = true` will clear permissions the principal holds that `permissions` does not name; the warning lists them, and says that `replace = false` keeps them. A plan that cannot read the current entry warns that the check could not be made. The six that are new in 3.0.0 (`betterado_agent_pool_permissions`, `betterado_environment_permissions`, `betterado_release_folder_permissions`, `betterado_secure_file_permissions`, `betterado_task_group_permissions` and `betterado_tfvc_permissions`) clear unnamed permissions with `replace = true`, as the other fourteen do.
* `betterado_delivery_plan` exposes `card_settings` (`show_assigned_to`, `assigned_to_display_format`, `show_child_rollup`, `show_empty_fields`, `show_id`, `show_parent`, `show_state`, `show_tags`, read-only `core_fields`), `team_backlog_mappings` and `created_by.display_name`
* `betterado_delivery_plan` gains `description`, `criteria` (`field_name`, `index`, `logical_operator`, `operator`, `value`), `markers` (`color`, `date`, `label`) and `style_settings` (`name`, `is_enabled`, `filter`, `clauses`, `settings`)
* `betterado_delivery_plan` exposes read-only `revision`, `created_date`, `modified_date`, `modified_by` and `created_by.id`
* `betterado_delivery_plan` data source returns the description, criteria, markers, style settings, dates, revision and `modified_by`
* `betterado_delivery_plan` gains `type` (Optional, forces a new resource) and `user_permissions` (Computed); the data source exposes both.
* `betterado_taskboard_columns` rejects at plan time a column `order` that differs from the column's position in `columns` (the service numbers the columns from 0 in the order given)
* betterado_release_definition: pull_request_trigger gains status_policy_name and code_repository_reference (system_type, repository_reference); schedule_trigger gains the computed job_id.
* betterado_release_definition: artifact gains the computed is_retained and the writable definition_reference_names; artifact.type is validated against the artifact types the service serves (Build, Git, GitHub, TFVC, PackageManagement, GitHubRelease, AzureContainerRepository, DockerHub, Jenkins).
* betterado_release_definition: deploy_phase gains ref_name; deployment_input gains image_id, artifacts_download_input (per-artifact selective download), and deployment_health_option, health_percent and tags for deployment group phases; parallel_execution and workflow_task gain continue_on_error; workflow_task gains the computed check_config.
* betterado_release_definition: a definition configured with is_disabled = true is disabled right after creation (the service ignores the flag on create); a failure of that follow-up leaves the definition in state.
* betterado_release_definition rejects at plan time a condition_type, phase_type, parallel_execution type, email_notification_type, environment trigger_type or approval execution_order the service does not accept, a queue_depth_count other than 0 or 1, an approval timeout_in_minutes outside 0..525600 and a workflow_task task_id that is not a UUID.
* betterado_release_definition exposes the computed stages[].current_release_id, stages[].deploy_step_id, stages[].condition[].result and stages[].environment_trigger[].release_definition_id.
* betterado_release_definition: stages[].process_parameters[].input[] gains aliases, group_name, help_markdown, label, options, properties, required, validation_expression, validation_message and visible_rule.
* betterado_release_definition: stages[].process_parameters[].data_source_binding[] gains request_content, request_verb, result_selector, result_template and target.
* betterado_release_definition: the approver of a stage approval exposes the computed display_name and unique_name the service reports.
* betterado_release_definition: a stage name must not be empty, a stage rank must be at least 1, days_to_release must be 0-127 (1-127 for a stage schedule), start_hours 0-23 and start_minutes 0-59; invalid values are rejected at plan time.
* `betterado_release_definition`: approvers gain `is_notification_on` (the approval notification flag) and a read-only `step_id`; pre and post deployment gates gain a read-only `id` and each gate a read-only `is_generated`.
* `data.betterado_release_definition` now reads the whole definition: `artifact`, `stages` (with approvers, gates, phases and schedules), `triggers`, `variables`, `variable_groups`, `tags`, `comment`, `properties`, `revision`, `source`, `is_disabled`, `is_deleted`, `last_release_id`, `created_by`, `created_on`, `modified_by` and `modified_on`.
* `data.betterado_release_definition` accepts `path` to look a name up within one folder, and a configured `path` that is not the folder of the definition found by id is an error.
* data source `betterado_release_definitions` now reads every page of release definitions instead of silently truncating at the first page.
* data source `betterado_release_definitions` lists revision, description, release_name_format, created_by, created_on, modified_by, modified_on, is_deleted, is_disabled, source, tags, last_release_id, environments, artifacts, triggers and variables for each definition.
* data source `betterado_release_definitions` accepts top, continuation_token (with the computed next_continuation_token), query_order, expand, artifact_type, artifact_source_id, is_exact_name_match, tag_filter, property_filters, definition_id_filter, is_deleted and search_text_contains_folder_name.
* betterado_release_folder resource and data source expose the computed created_by, created_on, last_changed_by and last_changed_date.
* betterado_release_folder gains force_destroy (default false): destroying a folder that still holds release definitions is refused, listing them, because Azure DevOps deletes them with the folder.
* `betterado_release_definition_history` exposes `api_version`, `changed_by_id` and `changed_by_unique_name` on each revision.
* `betterado_release_definition_revision` now exposes the revision's name, path, description, release name format, source, created/modified metadata, tags, variable groups, stages, artifacts, variables and triggers as typed attributes next to `json_content`.
* `terraform import` of a `betterado_*_permissions` resource reads through the same settle as refresh, so it no longer adopts a lagging effective-permissions result.
* `betterado_organization_properties` settles on two agreeing reads on apply, refresh and destroy, so a refresh straight after an apply plans no change that was already made.
* The `azurecr`, `azurerm`, `bitbucket`, `dockerregistry` and `sonarcloud` service endpoint data sources have a read-only `authorization` attribute that holds the scheme only, never credentials.
* `betterado_serviceendpoint_runpipeline` reads the organisation from the legacy `https://<org>.visualstudio.com` address as well. `https://<org>.visualstudio.com` now works wherever the service accepts it, on the vssps, vsrm, vsaex and other service hosts.
* `betterado_pipeline_authorization`: the documented import id is one the provider accepts; the page shows the accepted forms.
* Every resource and data source page has an example, and every example is validated on its own in CI.
* The pages of `betterado_extension`, `betterado_pipeline_authorization` and `betterado_serviceendpoint_runpipeline` show the `moved` block that carries state from the removed type they replace.

BUG FIXES:

* resource `betterado_git_repository`: a repository with an `initialization` block and no `parent_repository_id` is no longer rejected at plan time ("must be configured together"); only the reverse is required
* resource `betterado_wiki`: changing `mapped_path` or `repository_id` now replaces the wiki instead of failing with an inconsistent result error
* resource `betterado_wiki`: creating a project wiki in a project that already has one now fails with an error instead of silently renaming and later deleting the existing wiki; import it to manage it
* resource `betterado_wiki`: rename and version changes wait until the API serves them, so the state read back after update is no longer stale
* `betterado_wiki_page` now moves a page in place (keeping its id) when `path` changes, instead of failing the update
* `betterado_wiki_page` reads, edits and deletes a page by path on the branch given in `version`, and replaces the page when `version` changes
* `betterado_wiki_page` decides a page is gone from the HTTP status, not from the error text, and refreshes `path` when the page was moved outside Terraform
* `betterado_securityrole_definitions` data source `id` is now derived from `scope` instead of a new random value on every read.
* `betterado_securityrole_assignment` no longer risks a provider panic when the service returns an assignment without an identity; an identity with no assignment is reported as not found.
* `betterado_project` stores the project id on create (every create failed with an unknown id after apply).
* `betterado_project` `description` and `visibility` default to empty and `private`; removing them from the configuration now resets them, and a description cleared outside Terraform is detected.
* `betterado_project` create polls the long-running operation with a delay and a timeout and reports a failed or cancelled operation instead of looping without end.
* `betterado_serviceendpoint_generic`, `betterado_serviceendpoint_checkmarx_sca` and `betterado_serviceendpoint_dynamics_lifecycle_services` are removed from state when the service endpoint was deleted outside Terraform, instead of the read failing
* `betterado_securityrole_assignment` now forces a new resource when `scope` or `identity_id` changes instead of leaving the previous assignment behind.
* `betterado_securityrole_assignment` detects an explicit assignment removed outside Terraform while the role is still inherited, and plans to recreate it.
* `betterado_securityrole_assignment` no longer shows a perpetual diff for an upper-case `identity_id`.
* `betterado_securityrole_assignment` fails fast on authentication and bad-request errors while waiting for the assignment, honours cancellation, waits for two consistent reads, and works for per-object scopes (service connections) whose role definition reports a different scope.
* `betterado_build_definition` now accepts `repository`, `variable`, `ci_trigger`, `pull_request_trigger` (and nested `override`, `forks`, `branch_filter`, `path_filter`) as blocks, as in earlier releases; configurations using block syntax failed with 'Unsupported block type'.
* `betterado_build_definition` updates no longer fail with 'inconsistent result after apply' on `revision`, and a stale revision is retried only on the service's CannotUpdateStaleDefinitionException instead of any error mentioning 400 or revision.
* `betterado_build_definition` reads `repository.yml_path` back correctly, reports drift when all variables are removed out of band, and no longer shows a permanent diff for variables.
* `betterado_build_definition` `pull_request_trigger.comment_required` is sent under the keys the API uses, and `initial_branch` is written as the branch filter when `use_yaml` is true.
* `betterado_build_definition` import (`<project_id>/<definition_id>`) now populates the full definition.
* betterado_workitemtrackingprocess_workitemtype: a work item type deleted outside Terraform (the service answers HTTP 500 ProcessWorkItemTypeNotFoundException) is now removed from state instead of failing the refresh.
* `betterado_team` rejects a description over 256 characters, and whitespace-only `administrators` / `members` elements, at plan instead of at apply.
* `betterado_team` waits until the service shows the written name, description, members and administrators before saving state, so an update no longer fails with an inconsistent result or leaves a plan diff.
* `betterado_team` no longer trusts a read straight after a write: the name and description in state come from the create/update response, the team's name, description and existence are read from the project's team list (a GET by id can keep returning the previous name for minutes after a rename, or a deleted team), and the apply waits, up to 60 seconds, for the service to show the write, failing with a clear error if it does not.
* betterado_git_repository: renaming a repository no longer fails with an inconsistent result for remote_url, ssh_url and web_url.
* betterado_git_repository: a configuration without an initialization block is rejected at validation instead of creating a repository and waiting ten minutes for a default branch.
* betterado_git_repository: the write-only initialization.password is read from the configuration, so an import with username and password no longer creates a connection with an empty password.
* betterado_git_repository: a source_url that is only known at apply time no longer fails validation with a false 'requires source_url' error.
* removing description from a betterado_group configuration now clears it on the server instead of reading the old value back.
* betterado_group reports a failed storage key lookup instead of silently storing a null group_id.
* renaming or re-describing a betterado_group updates it in place (computed origin_id and mail no longer force a replacement), and the write waits until the Graph service serves the new values consistently.
* the betterado_group and betterado_groups data sources no longer panic on a group without a domain or display name, and organisation-scope lookups find Entra and AD groups.
* `betterado_agent_queue`: `name` and `agent_pool_id` are now validated as mutually exclusive and one is required; previously both set gave an inconsistent result after apply and neither sent an empty name to the API.
* data betterado_variable_group: `allow_access` now reflects the group's pipeline authorisation instead of always being false.
* data betterado_variable_group: a `name` lookup now matches the exact name and fails when no group, or more than one group, has it instead of silently returning the first wildcard hit.
* betterado_variable_group: updating a group that was shared with other projects no longer drops those project references.
* betterado_variable_group: a failed removal of the pipeline authorisation during delete is reported as a warning instead of being discarded.
* betterado_variable_group: plan-time validation restored: `project_id` and `key_vault.service_endpoint_id` must be UUIDs, `name` and `key_vault.name` must not be blank, at least one `variable`, at most one `key_vault`, `value`/`secret_value`/`is_secret` cannot be combined with `key_vault` or with each other.
* data betterado_variable_group: `project_id` must be a UUID and `name` must not be blank.
* resource/betterado_agent_pool: `pool_type = "Automation"` (the documented spelling) no longer fails with an inconsistent-result error after apply or plans a replacement on every run.
* resource/betterado_agent_pool: apply waits until the service reports the written `name`, `options`, `auto_size` and `metadata`, so a lagging read no longer fails with an inconsistent-result error.
* resource/betterado_serviceendpoint_azurecr: an omitted `resource_group` no longer produces a `resourceGroups//` scope.
* resource/betterado_serviceendpoint_azurecr: changing `azurecr_spn_tenantid`, `azurecr_subscription_id`, `azurecr_subscription_name` or the credentials now replaces the connection instead of failing at apply (the service does not update them); only the name and the description update in place.
* resource/betterado_serviceendpoint_azurecr: renaming a WorkloadIdentityFederation connection no longer fails with an inconsistent `workload_identity_federation_subject`, and a connection deleted outside Terraform (404) is removed from state on refresh.
* `betterado_build_definition` create and update now take their state from the service's response to the write instead of a read issued straight after it, so an eventually consistent read can no longer report the previous revision.
* `betterado_build_definition` rejects `retention_rule` on a YAML pipeline at plan time; Azure DevOps silently drops retention rules for YAML pipelines.
* data.betterado_build_definition always returned empty `ci_trigger` and `pull_request_trigger` lists; they now reflect the definition.
* data.betterado_build_definition read `repository.yml_path` from the TFVC workspace mapping property; it now reads the pipeline YAML file name.
* data.betterado_build_definition always returned an empty `agent_specification`; it now reports the agent specification the service holds.
* data.betterado_build_definition `schedules` was always empty; its `days_to_build` is now a set of day names and `branch_filter` a list, matching the resource.
* `betterado_branch_policy_min_reviewers` returns an error instead of crashing the provider when the `settings` block is omitted.
* `betterado_branch_policy_min_reviewers` builds its state from the create/update response, so a stale read after a write no longer gives an inconsistent result.
* `betterado_branch_policy_min_reviewers` with `on_push_reset_all_votes = true` no longer fails with an inconsistent result: `on_push_reset_approved_votes` now reads back false whenever all votes are reset.
* `betterado_branch_policy_status_check`: an absent `settings` block, or more than one, is now a validation error instead of a provider panic.
* `betterado_branch_policy_status_check`: `scope.match_type` is validated against Exact, Prefix and DefaultBranch and defaults to Exact.
* `betterado_branch_policy_status_check`: an unexpected type for `policyApplicability` or `filenamePatterns` in the API response is reported as an error instead of a panic or a silently emptied list.
* `betterado_repository_policy_max_file_size` no longer truncates a size that is not a whole number of MiB on read, and builds its state from the write response instead of a read straight after the write.
* `betterado_branch_policy_auto_reviewers` returns an error instead of crashing the provider when the `settings` block is omitted.
* `betterado_branch_policy_auto_reviewers` builds its state from the create/update response, so a stale read after a write no longer gives an inconsistent result.
* `betterado_branch_policy_build_validation` with no `settings` block, or more than one, is now a validation error instead of a provider panic.
* `betterado_branch_policy_build_validation` rejects a `scope.match_type` other than Exact, Prefix or DefaultBranch at plan time and defaults it to Exact.
* `betterado_branch_policy_comment_resolution`: omitting the `settings` block is a validation error instead of a provider panic
* `betterado_branch_policy_comment_resolution`: state after create and update is built from the write response rather than a read-back that can be stale
* `betterado_branch_policy_merge_types` returns a validation error instead of panicking when the `settings` block is omitted.
* `betterado_branch_policy_merge_types` rejects an invalid `settings.scope.match_type` at plan time and defaults it to `Exact`.
* resource/betterado_branch_policy_work_item_linking: an omitted or repeated `settings` block is rejected at validation instead of panicking the provider
* resource/betterado_branch_policy_work_item_linking: `settings.scope.match_type` is validated against Exact, Prefix and DefaultBranch and defaults to Exact
* resource/betterado_branch_policy_work_item_linking: Create and Update build state from the write response instead of a read that can return the previous object
* `betterado_repository_policy_case_enforcement` builds its state from the write response instead of a read straight after the write.
* `betterado_repository_policy_author_email_pattern` builds its state after create and update from the service's write response instead of an immediately repeated read, which the eventually consistent service can answer with the previous revision.
* `betterado_repository_policy_file_path_pattern` builds its state from the create/update response instead of a read straight after the write, and reads an empty pattern list as an empty list.
* `betterado_repository_policy_max_path_length` - state after create and update is built from the write response instead of a read issued straight after the write; a configuration without a `maxPathLength` setting is reported instead of read as 0
* betterado_repository_policy_reserved_names: state after create and update is built from the write response instead of a read that can return the previous revision
* `betterado_project_pipeline_settings` no longer fails with an unknown value after apply when a setting is omitted from the configuration.
* data source betterado_teams without project_id lists the organisation's teams in one call instead of one call per project, and with top unset returns every team instead of silently truncating at 100 (top is now an input only and no longer computed).
* `betterado_project_features` no longer fails with 'inconsistent result after apply' when the service still serves the old feature states right after a write; apply waits (bounded) until the read reflects the write.
* `betterado_project_features` is removed from state when its project was deleted outside Terraform, instead of failing the refresh.
* `betterado_team_members` in `add` mode now detects a managed member removed outside Terraform and plans to re-add it.
* `betterado_team_members` waits for the service's membership reads to show a write before it returns, fixing 'refresh plan was not empty' after overwrite-mode updates.
* destroying `betterado_team_members` no longer fails when the team or project was already deleted outside Terraform.
* `betterado_team_administrators` no longer hides the removal of every managed administrator outside Terraform, waits for the service to show a change, and can be destroyed after its team or project was deleted.
* `betterado_project_tags` is removed from state when its project was deleted outside Terraform, can be destroyed after that, and waits for the service to show a change.
* betterado_workitemtrackingprocess_inherited_control no longer leaves label unknown after apply, no longer drops the resource from state on a read error other than not-found, and waits for the layout to reflect a customisation before storing state.
* betterado_workitemtrackingprocess_inherited_page no longer drops itself from state when a read fails for a reason other than the page being gone; the error is reported.
* betterado_workitemtrackingprocess_inherited_page waits for the service to reflect a label change before saving state.
* `betterado_workitemtrackingprocess_page` no longer drops the resource from state on any read error (auth, throttling, 5xx); only a not-found removes it. Create and update take state from the write response and wait for the layout when the response is incomplete.
* `betterado_workitemtrackingprocess_system_control` no longer drops the resource from state when reading the controls fails for a reason other than the control being gone; create and update take state from the write response.
* betterado_workitemtrackingprocess_field allow_groups is now write-only (the API never returns it), so it is no longer stored in state or shown as drift after import; changing only allow_groups does not trigger an update.
* `betterado_workitemtrackingprocess_control` no longer fails apply with unknown `inherited`, `overridden`, `metadata` and `watermark` values when the service omits them.
* `betterado_workitemtrackingprocess_control` Read removes the resource from state only when the control is gone (404); other errors are reported instead of silently dropping the resource.
* `betterado_workitemtrackingprocess_control` keeps non-string contribution input values (booleans, numbers, objects) instead of dropping them on read.
* `betterado_workitemtrackingprocess_control` waits for the layout to show an update before building state.
* work item type `states[*].hidden` reads `false` instead of null for a visible state
* `betterado_git_repository_file`: updating the content no longer fails with 'inconsistent result after apply' on `commit_message`; state after create/update is built from the pushed commit instead of a possibly stale branch read.
* `betterado_git_repository_file`: destroy succeeds when the repository, branch or file was already removed outside Terraform; author, committer and message are read from the commit that last changed the file, not the branch head.
* `betterado_git_repository_branch` no longer fails with 'Update not supported' when a `ref_branch`, `ref_tag` or `ref_commit_id` is configured on a branch that was imported (the ref is recorded in state).
* data source betterado_git_repositories with a name filter and no project no longer returns every repository when none matches the name; it returns an empty list.
* `betterado_feed` now renames in place instead of destroying and recreating the feed (and soft-deleting its packages), and `update` sends the changed fields instead of an empty request.
* `data.betterado_feed` now fails with "Feed not found" when the feed does not exist instead of returning an empty data source.
* `betterado_feed_permission` id is now derived (`<feed_id>/<identity_descriptor>`, with the project id prefixed for project feeds) instead of a random value, so an imported resource has an id; legacy ids are migrated on the next refresh.
* `betterado_feed_permission` no longer reads an inherited role back as the directly set role, no longer treats an inherited role as an existing permission on create, and waits for the written role to be visible before saving state.
* `betterado_feed_retention_policy` no longer drops itself from state on a transient or authorisation error during refresh; it is removed only when the feed or its policy no longer exists.
* betterado_workitem changes the work item type in place instead of destroying and recreating the work item.
* betterado_workitem no longer panics or builds a wrong parent link for organization URLs other than https://dev.azure.com/<org>, and no longer ignores invalid additional_fields_json on create.
* betterado_workitem detects a parent link, description, assignee, tags or additional field removed outside Terraform.
* betterado_workitem removes several links in one update without shifting indexes, and an explicitly empty description reads back as empty.
* `betterado_workitemquery`: destroying a query that is already gone no longer fails; create and update wait for the service to reflect the write; a configured `is_public` the service does not honour (it is derived from the area) is reported with a clear error.
* `betterado_workitemquery_folder` no longer fails on destroy when the folder is already gone.
* data source `betterado_iteration` accepts a `path` with a leading slash, and "/" for the root iteration.
* `betterado_workitemtracking_field` `is_picklist_suggested` now forces a new field when changed, is rejected at plan without `picklist_id`, and a value the service ignores is reported clearly instead of as an inconsistent result after apply.
* `betterado_workitemtracking_field` delete no longer treats VS402806/VS402805 (a work item type still referencing the field) as 'already gone', which left the field behind after a successful destroy; it retries and then reports the error.
* betterado_notification_subscription: channel_address is now sent to the service and read back; it was silently dropped and the plan value echoed.
* betterado_notification_subscription: filter_criteria is now sent to the service and read back; it was silently ignored.
* betterado_notification_subscription: changing subscriber_id or subscription_type now replaces the subscription instead of failing with an inconsistent result.
* betterado_notification_subscription: a non-UUID project_id is rejected at validation instead of being replaced with the nil UUID, and an unconfigured provider now fails every operation instead of skipping it.
* betterado_notification_subscription: channel_type now accepts only EmailHtml, EmailPlaintext, User and Group, the channel types the service accepts.
* the `betterado_notification_subscription` data source reports the real `channel_address` and `filter_criteria` (null when the service reports none) instead of empty strings, and fails with an error on a missing subscription or an unconfigured provider instead of returning an empty result.
* Reading a notification event type that has fields no longer fails on the numeric `subscriptionFieldType` the service returns.
* notification SDK: the subscription filter now carries criteria, inclusions, exclusions and artifact fields, and the subscription channel carries address and useCustomAddress; they were dropped on send and read.
* `betterado_extension` no longer drops the extension from state on an authentication, server or network error while reading; only a 404 does, any other error is reported.
* `betterado_extension` waits for the service to show the installed version and disabled state before it saves state, and keeps the extension in state when a step after the install fails so that destroy uninstalls it.
* `betterado_extension` recognises the `disabled` state flag when the service lists it with other flags, and fails with a clear message when a `version` other than the installed latest one is requested (the service always installs the latest published version).
* betterado_feature_flag reason is now computed only (a configured value was an inconsistent-result error) on the resource and the data source.
* betterado_feature_flag no longer fails with 'Feature flag not found after create' on the service's stale reads: Create, Update and Delete wait until the state is served consistently and re-issue a write that was dropped.
* betterado_feature_flag scope_name 'host' and an empty scope_value, which the descriptions advertised but the service rejects, are no longer documented and are rejected at plan time.
* `betterado_servicehook_webhook_tfs`: `links_changed` on `work_item_created` and `work_item_updated` is now sent to the service and read back instead of failing with an inconsistent result.
* `betterado_servicehook_webhook_tfs`: an empty `repository_created {}` block no longer fails with an inconsistent result; the nested `project_id` of `repository_created`, `service_connection_created` and `service_connection_updated` is no longer sent as a publisher input, always equals the top-level `project_id`, and a different value is rejected at plan time.
* `betterado_servicehook_webhook_tfs`: a configuration with no event block is now rejected at plan time (exactly one is required).
* `betterado_servicehook_webhook_tfs`: `http_headers` values keep leading and trailing spaces on read, and basic auth, headers or an imported password removed outside Terraform are detected as drift.
* `betterado_servicehook_storage_queue_pipelines` now requires exactly one event block instead of sending an empty event type when none is set, and validates `queue_name`, `account_name`, `visi_timeout` and `ttl` against the service limits at plan time.
* `betterado_servicehook_storage_queue_pipelines` keeps `account_key` null after an import instead of an empty string.
* resource/betterado_serviceendpoint_azurerm: `features { validate = true }` now tests the connection after create and update instead of being ignored.
* resource/betterado_serviceendpoint_azurerm: a deleted service endpoint (404) is removed from state on refresh, and `service_endpoint_authentication_scheme` is read back from the service.
* betterado_serviceendpoint_* resources: create and update no longer report success when the service reports a failed operation status (for example betterado_serviceendpoint_azurerm with the `PublishProfile` scheme or betterado_serviceendpoint_kubernetes with `AzureSubscription` authorization and credentials the service rejects); the apply now fails with the service's message and the endpoint is tainted. Behaviour change for configurations that used placeholder credentials.
* `betterado_serviceendpoint_generic_v2` refreshes `authorization_parameters` (non-secret keys) and `parameters` from the service, so changes made outside Terraform are detected; a resource without `parameters` no longer fails with an unknown value after apply.
* `betterado_serviceendpoint_generic_v2` Read treats a 404 as deleted outside Terraform, and Create and Update build state from the write response instead of a read straight after the write.
* `betterado_serviceendpoint_kubernetes`: `azure_subscription` is now a list block, so a non-default `namespace`, `cluster_admin` or `azure_environment` is kept when planning.
* `betterado_serviceendpoint_kubernetes` Read now reflects the API (drift in the blocks is detected, a deleted endpoint is removed from state, other errors are reported), and changing an `azure_subscription` value the service cannot update replaces the endpoint instead of failing the update.
* `betterado_serviceendpoint_kubernetes` create waits for the service to finish verifying the new endpoint, so an update applied straight afterwards is no longer overwritten by the service; a failed verification is reported as a warning.
* betterado_serviceendpoint_bitbucket removes the resource from state when the endpoint was deleted outside Terraform and returns an error instead of panicking on a malformed ID.
* `betterado_serviceendpoint_github` now requires exactly one way of authenticating instead of silently creating an endpoint with an empty GitHub App scheme, and no longer panics on a malformed project or endpoint ID.
* `betterado_serviceendpoint_github` removes itself from state when the endpoint was deleted outside Terraform (404 on read).
* `betterado_serviceendpoint_github_enterprise`: a configuration with no authentication method is rejected at plan time instead of creating an endpoint with an unsupported InstallationToken scheme
* `betterado_serviceendpoint_github_enterprise`: an endpoint deleted outside Terraform is removed from state on refresh instead of failing
* betterado_serviceendpoint_servicefabric removes the resource from state when the service connection was deleted outside Terraform instead of failing the refresh.
* `betterado_serviceendpoint_externaltfs`: `auth_personal` is a block again (`auth_personal { ... }`), as documented; the framework port had made it a nested attribute, so the documented configuration was rejected
* `betterado_serviceendpoint_externaltfs`: a service endpoint deleted outside Terraform is removed from state instead of failing the refresh
* `betterado_serviceendpoint_maven`: a service endpoint deleted outside Terraform is removed from state on refresh instead of failing the read
* `betterado_serviceendpoint_nuget`: a service endpoint deleted outside Terraform is removed from state instead of failing the read
* `betterado_serviceendpoint_argocd` and `betterado_serviceendpoint_aws` are removed from state when the endpoint was deleted outside Terraform instead of failing the refresh.
* `betterado_serviceendpoint_azure_service_bus` and `betterado_serviceendpoint_dockerregistry` are removed from state when the endpoint was deleted outside Terraform, instead of failing the read.
* `betterado_serviceendpoint_gcp_terraform` and `betterado_serviceendpoint_generic_git` are removed from state when the endpoint was deleted outside Terraform (HTTP 404 on read) instead of failing the plan.
* betterado_serviceendpoint_jfrog_artifactory_v2 and betterado_serviceendpoint_jfrog_distribution_v2 are removed from state when the endpoint was deleted outside Terraform, instead of failing the refresh.
* betterado_serviceendpoint_jfrog_platform_v2 and betterado_serviceendpoint_jfrog_xray_v2 are removed from state when the service connection was deleted outside Terraform, instead of failing the refresh.
* `betterado_serviceendpoint_openshift` and `betterado_serviceendpoint_runpipeline` are removed from state when the endpoint was deleted outside Terraform instead of failing the refresh.
* `betterado_serviceendpoint_openshift` now reads `accept_untrusted_certs` and `certificate_authority_file` back from the API, and `betterado_serviceendpoint_runpipeline` reads `organization_name`.
* `betterado_serviceendpoint_snyk`: a service endpoint deleted outside Terraform is removed from state on refresh instead of failing the read
* `betterado_serviceendpoint_sonarqube`, `betterado_serviceendpoint_ssh`: a service endpoint deleted outside Terraform is removed from state on refresh instead of failing the read
* resource/betterado_serviceendpoint_visualstudiomarketplace and betterado_serviceendpoint_artifactory: a service endpoint deleted outside Terraform is removed from state on refresh instead of failing with an error
* betterado_serviceendpoint_black_duck, betterado_serviceendpoint_checkmarx_one and betterado_serviceendpoint_checkmarx_sast are removed from state when the service connection was deleted outside Terraform instead of failing the refresh.
* betterado_serviceendpoint_gitlab, betterado_serviceendpoint_incomingwebhook and betterado_serviceendpoint_jenkins are removed from state when the endpoint was deleted outside Terraform instead of failing on refresh.
* Branch policy resources no longer panic when the service returns a policy scope entry that is not a JSON object; the read reports an error instead.
* betterado_workitemtrackingprocess_group: a failed read (anything other than not-found) is reported as an error instead of silently removing the group from state.
* betterado_workitemtrackingprocess_group: changing the `control` list now replaces the group (the group update API cannot change controls) instead of being ignored or failing the post-apply consistency check.
* betterado_workitemtrackingprocess_group: non-string contribution input values are kept (as JSON text) instead of being dropped on read, and controls without a contribution no longer fail with an inconsistent result after apply.
* `betterado_repository_policy_check_credentials` builds its state from the write response instead of a read straight after the write.
* `betterado_serviceendpoint_nexus` and `betterado_serviceendpoint_octopusdeploy`: a service endpoint deleted outside Terraform (404) is removed from state instead of failing the read
* Data source `betterado_service_principal` binds a display name to the service principal of exactly that name before one that merely contains it, and reports the API error (and a missing subject descriptor) instead of only the descriptor.
* data source `betterado_users` rejects `principal_name` combined with `origin` or `origin_id` at plan time instead of silently AND-ing the filters.
* data source `betterado_users` no longer panics when the service returns an empty continuation token list.
* resource/betterado_group_membership: a group deleted outside Terraform now removes the membership from state instead of leaving it unchanged.
* The vendored Azure DevOps graph SDK's CreateServicePrincipal now accepts an originId creation context, so a service principal can be materialised from its Entra object id (groundwork for betterado_service_principal).
* betterado_pipeline_authorization now detects an all-pipelines authorization revoked outside Terraform while other pipelines remain authorized, and no longer treats an empty pipelines list as a confirmed authorization.
* `betterado_check_rest_api`: setting `success_criteria` with `completion_event = "Callback"` is now rejected at plan time instead of failing at apply with an inconsistent result.
* `betterado_check_rest_api`: destroying a check that was already removed outside Terraform no longer fails.
* `betterado_check_required_template` no longer fails to destroy a check that was already deleted outside Terraform, and builds its state from the write response rather than a read taken straight after it.
* `betterado_check_branch_control`: destroying a check already removed outside Terraform no longer fails.
* `betterado_check_branch_control`: `ignore_unknown_protection_status = true` without `verify_branch_protection = true` is rejected at plan time instead of failing with an inconsistent result after apply.
* `betterado_check_branch_control`: state after create and update is built from the service's write response instead of a read that can return the previous revision.
* `betterado_check_approval` no longer reads `requester_can_approve`, `instructions` and `minimum_required_approvers` as null after an import, and builds its state from the write's response instead of a read issued straight after the write.
* `betterado_check_business_hours` no longer fails to destroy a check that was already removed, and builds its state from the write's response instead of a read issued straight after the write.
* `betterado_check_exclusive_lock` no longer fails to destroy a check that was already deleted outside Terraform, and builds its state from the write response instead of a read that can be stale.
* `betterado_pipeline`: updating the name or folder in place no longer fails with "The requested resource does not support http method 'PATCH'"; the update now goes through the pipeline's build definition and retries only on a revision conflict.
* `betterado_pipeline`: `yaml_path` and `repo_id` are read back from the service, so out-of-band changes are detected and imported pipelines no longer force replacement.
* `betterado_pipeline` data source: a pipeline that does not exist is now an error instead of an empty result.
* `betterado_build_folder` `id` is now `<project_id>/<path>` instead of the project ID shared by every folder of a project; Read picks the folder named by `path` rather than the first folder returned for the subtree; Create and Update no longer trust a read issued straight after the write.
* the vendored build SDK's `GetBuildProperties` returned nothing for every call; it now returns the properties collection.
* `betterado_identity_user` no longer panics on an identity with missing or non-map properties or with no id.
* `betterado_identity_user` selects the identity whose name equals the given name (case-insensitive) under every search_filter, including General, instead of the first partial or unrelated hit, and reports several matches as an error.
* data source betterado_identity_group no longer panics when the service returns a group without a display name or without an id.
* data source betterado_identity_groups id is derived from project_id instead of a new random value on every read.
* data source betterado_identity_groups reads group identities in chunks of 50 ids and no longer dereferences a group listed without an id.
* `betterado_pipeline_approval` now reads the approval with its steps expanded, so `comment` is refreshed from the deciding step and drift is detected; the state keeps the recorded decision while other approvers are still to act instead of failing with an inconsistent result.
* data.betterado_pipeline_approvals `pipeline_run_id` now filters correctly (the service ignored the undocumented runId parameter and returned every approval of the project); `comment` is now read from the approval steps instead of always being empty; `approved_by_id`, `comment` and `instructions` are null rather than an empty string when unset.
* `betterado_group_entitlement` updates the licence through `/licenseRule` (a group entitlement has no `accessLevel`) and waits for the service to reflect it.
* `betterado_group_entitlement` no longer fails with an inconsistent result when `account_license_type` or `licensing_source` is configured as an alias or in mixed case (`basic`, `Express`, `Account`).
* `betterado_group_entitlement` returns an error instead of panicking on an empty add or update result, fails the destroy when the service reports the delete failed, and refuses to import an id that does not exist.
* The `betterado_group_entitlement` example no longer sets `origin` and `origin_id` together with `display_name`.
* betterado_service_principal_entitlement no longer fails with 'inconsistent result after apply' for mixed-case or 'basic' license values.
* importing a non-existent betterado_service_principal_entitlement now fails with 'Cannot import non-existent remote object'.
* betterado_service_principal_entitlement builds state from the write response or polls until the write is visible instead of trusting an immediate read.
* `betterado_user_entitlement` accepts `basic` as `account_license_type` and keeps the configured letter case of `principal_name`; in 2.0.2 a `principal_name` in another case than the service's failed after apply or planned a replacement on every run.
* Changing `account_license_type` or `licensing_source` of `betterado_user_entitlement` updates the user in place. In 2.0.2 the change planned a replacement of the user, because the computed `origin_id` and `origin` were treated as changed.
* `betterado_user_entitlement` waits for the service to show a written licence or project placement before saving state, and reports an empty or failed add/update response instead of panicking.
* Importing a `betterado_user_entitlement` that does not exist now fails with "Cannot import non-existent remote object".
* `betterado_user_entitlement` accepts `account_license_type` and `licensing_source` in any letter case (for example `Express`, `earlyAdopter`) without a plan error, and keeps the configured spelling.
* `betterado_dashboard` no longer drops the resource from state when the service answers a read with an error other than 404.
* `betterado_dashboard` no longer blanks the description or overwrites widgets when another attribute is updated.
* `betterado_dashboard` destroy tolerates a dashboard deleted outside Terraform and no longer fails on the last dashboard of a team (it is deleted with the team, with a warning).
* `betterado_dashboard` create and update wait for the service to show the write instead of failing on a stale read.
* data source `betterado_test_run`: `failed_tests` now counts the results whose outcome is Failed; it previously reported the run's unanalysed-failure count, which under-reported failures. The old value is available as `unanalyzed_tests`.
* `betterado_test_plan` no longer silently drops an unparsable `start_date` or `end_date`: they are validated as RFC 3339 at plan time, `end_date` may not be before `start_date`, and `name` may not be blank.
* `betterado_test_plan` treats a 404 on delete as already gone and recognises a 404 returned as a pointer error as a deleted plan on refresh.
* Changing `parent_suite_id` of `betterado_test_suite` moves the suite in place instead of destroying and recreating it, which lost its test cases.
* A `requirementTestSuite` can now be created: `requirement_id` was missing although the service requires it.
* `betterado_test_suite` no longer ignores a non-numeric `parent_suite_id` silently, and waits for the service to reflect a write before saving state.
* `betterado_test_configuration` no longer silently sends empty `values` when the values map cannot be converted; the error is reported.
* betterado_test_variable: an unreadable allowed_values list is now an error instead of silently sending an empty list.
* betterado_test_variable: allowed_values given in an order other than the service's sorted order no longer fails with 'inconsistent result after apply'; the configured order is kept.
* betterado_task_group no longer shows an update on every plan when version is left out of the configuration.
* betterado_task_group update keeps version, input and runs_on when the plan leaves them unknown instead of dropping them from the group.
* `betterado_elastic_pool` `project_id` is create-only: changing it now replaces the pool instead of silently recording a value that was never applied.
* `betterado_deployment_group` create and update wait for the service to reflect the write before setting state (no more inconsistent result after apply); importing a missing group is now an error instead of an empty state.
* `betterado_environment_resource_kubernetes` validates `project_id` and `service_endpoint_id` as UUIDs and rejects empty tags at plan time; create builds state from the create response instead of an immediate read.
* `betterado_variable_group` accepts `variable` as blocks (`variable { ... }`), as the SDKv2 resource and the docs wrote it; configuration in block syntax was rejected at plan. The `variable = [{...}]` attribute syntax is no longer accepted; state is unchanged.
* `betterado_variable_group` rejects a configuration with no `variable` block at plan.
* Errors of Azure DevOps routes that answer {count, value: text} now carry the service message instead of only the status code.
* data source betterado_profile reports an unknown profile as a clear "Profile not found" error instead of an opaque null-state failure, and no longer treats a 5xx that mentions 404 as not found.
* data source betterado_profile keeps the configured id instead of overwriting it with the resolved GUID, escapes it in the request path, and derives the organisation VSSPS host from the organisation URL (dev.azure.com and visualstudio.com) with a bounded HTTP client.
* `betterado_profile` data source: `avatar_url` is now computed-only and deprecated (it holds base64 image data, not a URL, and a configured value was silently overwritten); use `avatar_base64`.
* data.betterado_client_config returns an error instead of panicking when the service response lacks the organization id or name, and no longer assumes the organization URL shape.
* data.betterado_client_config sets owner_id, tenant_id and status to null instead of an empty string when the service omits them.
* the organization metadata client reads Collections/Me from vssps.dev.azure.com with an api-version instead of the legacy visualstudio.com host; data.betterado_accounts uses the same client for its collection fallback.
* data source `betterado_accounts`: when the accounts list cannot be read with the credential in use, the failures are no longer discarded; the single organization built from the organization record is returned with a warning that names the source and every earlier failure, and an error lists every cause when nothing answers.
* data source `betterado_accounts`: organizations configured with a legacy `https://<org>.visualstudio.com` URL no longer skip every fallback; the VSSPS host is derived from the organization URL.
* data source `betterado_accounts`: requests go through the provider connection (credentials, user agent, transport) instead of hand-rolled HTTP calls.
* data source `betterado_accounts`: a `member_id` other than the signed-in member is no longer answered with the connection's organization when the accounts list is unreadable.
* data.betterado_security_namespace_token: the ServiceEndpoints namespace now builds the endpoints/{project_id}[/{service_endpoint_id}] token instead of always failing.
* data.betterado_security_namespace_token: a missing required identifier (for example project_id) is now an error instead of a malformed token.
* `betterado_security_namespace` data source: looking a namespace up by a name that more than one namespace carries now fails with the candidate ids instead of silently returning the first match.
* `betterado_security_namespace` data source: exactly one of `id` and `name` must be set; setting both or neither is rejected at validation.
* `betterado_security_permissions` fails with a clear error when the service has not served a write or a delete within the timeout, instead of reporting success.
* `betterado_security_permissions` waits for the written permissions to be served on consecutive reads, fixing an intermittent non-empty plan right after apply.
* `betterado_security_permissions` with only `notset` permissions is no longer recreated on every plan.
* `betterado_security_permissions` no longer drops the resource from state, or skips the removal on destroy, when the principal lookup fails for a reason other than the principal not existing.
* `betterado_git_permissions` no longer shows a permanent diff when permission values are written with capital letters such as `Allow`.
* `betterado_git_permissions` with `replace = true` now clears permissions the configuration does not name, as the generic security resource does.
* `betterado_git_permissions` now fails with a timeout error instead of reporting success when the service never reports the written permissions.
* `betterado_serviceendpoint_permissions` with `replace = true` now clears permissions the configuration does not name.
* `betterado_serviceendpoint_permissions` fails with an error naming the unsynced permissions when the service does not report the written permissions in time, instead of returning success.
* `betterado_workitemtrackingprocess_process_permissions` no longer shows a permanent diff when values are written as `Allow` or `DENY`.
* `betterado_workitemtrackingprocess_process_permissions` now fails with a clear timeout error instead of reporting success when the service never shows the written permissions.
* `betterado_workitemtrackingprocess_process_permissions` with `replace = true` now clears permissions the configuration does not name, as the generic permissions resource does.
* `betterado_workitemtrackingprocess_process_permissions` is removed from state, and destroys cleanly, when its process was deleted outside Terraform.
* `betterado_area_permissions` with `replace = true` now clears permissions the configuration does not name, as documented.
* `betterado_area_permissions` fails with a clear error when the service never reports the written permissions, instead of reporting success.
* `betterado_area_permissions` is removed from state on refresh, and destroys cleanly, when its area was deleted outside Terraform.
* `betterado_build_definition_permissions` with `replace = true` now clears permissions the configuration does not name.
* `betterado_build_definition_permissions` no longer reports success when the service does not report the written permissions within the timeout; it fails with the permissions that did not appear.
* `betterado_build_definition_permissions` leaves state on refresh, and destroys cleanly, when its build definition was deleted outside Terraform.
* `betterado_build_definition_permissions` keeps the permission value case from the configuration in state, and recomputes its id when the definition moves to another folder.
* `betterado_build_folder_permissions` no longer diffs forever when permission values are not lower case.
* `betterado_build_folder_permissions` with `replace = true` now clears permissions the configuration does not name; `replace = false` keeps them.
* `betterado_build_folder_permissions` no longer succeeds silently when the service never reports the written permissions; it fails after the timeout naming them.
* `betterado_build_folder_permissions` is removed from state, instead of failing Read and Delete, when its build folder was deleted outside Terraform.
* `betterado_iteration_permissions` with `replace = true` now clears permissions the configuration does not name instead of preserving them.
* `betterado_iteration_permissions` no longer reports success when the service never reflects the written permissions; it fails after the timeout with the permissions that did not converge.
* `betterado_iteration_permissions` is removed from state on refresh (and deleted cleanly) when its iteration was deleted outside Terraform.
* `betterado_release_definition_permissions` with `replace = true` (the default) now clears permissions the configuration does not list, as `betterado_security_acl` does.
* `betterado_release_definition_permissions` fails with a clear error when the service does not reflect a write within the timeout instead of waiting up to an hour and reporting success.
* `betterado_release_definition_permissions` no longer shows a permanent diff when a value is written as Allow, Deny or NotSet.
* `betterado_servicehook_permissions`: permission values are validated as allow, deny or notset in any letter case and no longer diff forever when configured in mixed case
* `betterado_servicehook_permissions`: Create and Update fail with a clear error when the service does not report the written permissions within the timeout instead of succeeding silently
* `betterado_servicehook_permissions`: `replace = true` now clears permissions the principal holds that `permissions` does not name
* `betterado_tagging_permissions` no longer shows a permanent diff when permission values are written as Allow, Deny or NotSet.
* `betterado_tagging_permissions` with `replace = true` (the default) now clears permissions the configuration does not name.
* `betterado_tagging_permissions` fails with a clear error when the service does not reflect a write within the timeout instead of waiting up to an hour and reporting success.
* `betterado_workitemquery_permissions` accepts `allow`, `deny` and `notset` in any letter case (other values are rejected at plan time) and no longer shows a permanent diff for mixed-case values.
* `betterado_workitemquery_permissions` fails with a clear error instead of reporting success when the service never shows the written permissions.
* `betterado_workitemquery_permissions` with `replace = true` now clears permissions the configuration does not name.
* `betterado_workitemquery_permissions` is removed from state, and destroyed without error, when its query folder was deleted outside Terraform.
* `betterado_library_permissions` with `replace = true` (the default) now clears permissions the configuration does not name; before, they were preserved.
* `betterado_library_permissions` now fails with a clear error when the service does not report the written permissions in time, instead of silently succeeding after a 60 minute wait.
* resource/betterado_project_permissions: values with capital letters (`Allow`, `NotSet`) no longer produce a perpetual diff
* resource/betterado_project_permissions: `replace = true` now clears the permission bits of the principal that `permissions` does not name, as the other permissions resources describe
* resource/betterado_project_permissions: a permission write that does not read back within the timeout now fails with an error instead of reporting success
* `betterado_variable_group_permissions` fails with an error naming the unsynced permissions when the service does not report the written permissions in time, instead of reporting success.
* `betterado_variable_group_permissions` with `replace = true` now clears permissions the configuration does not name, as `replace = true` does in `betterado_security_permissions`.
* The shared permissions helper no longer panics when the service returns an ACL without an ACE dictionary or an ACE without allow or deny bits; such entries read as no permissions.
* the vendored work SDK now carries `FieldSetting` members (field identifier, display format) and `Rule.Settings` style properties
* betterado_release_definition: the cd_artifact_trigger tag_filter, use_build_definition_branch and create_release_on_build_tagging are applied to every branch filter, not only the first one.
* betterado_release_definition: definition tags are written and read through the release definition tag route; the service ignores tags sent with the definition, so they were never stored and out-of-band changes were never detected.
* betterado_release_definition: a definition deleted outside Terraform is removed from state on refresh instead of failing the run.
* betterado_release_definition: stages[].environment_options.publish_deployment_status_to_devops_project_settings is deprecated and rejects true: the service has no such option, so true never took effect.
* betterado_release_definition parallel_execution type documents none instead of noPar; the service turns noPar into none, so noPar could never read back.
* `data.betterado_release_definition`: a lookup by name asks the service for an exact match and reads every page of the answer instead of only the first, so a name that is a prefix of other names or that exists in several folders is resolved correctly.
* data source `betterado_release_definitions` no longer drops release definitions beyond the first page the service returns.
* betterado_release_folder reads the folder at its exact path (a parent path no longer returns a child folder first); only a missing folder removes it from state, other read errors are reported; a folder already deleted no longer fails destroy.

INTERNAL:

* Internals consolidated with no change to the schema: one wait helper, one not-found rule, one base each for policies, permissions and service endpoints, one organisation URL parser, and the large files split.
* the betterado_release_folder data source returns the folder at the exact requested path.
* `betterado_serviceendpoint_openshift` `auth_token.token` and `auth_none.kube_config`, and the provider argument `oidc_request_token`, are now marked sensitive; Terraform printed them in plan output. Nothing changes in state.
* Releases now carry the registry manifest, so the Terraform Registry lists the provider with protocol 6.0; earlier versions were listed as 5.0.

## 2.0.1 (2026-07-11)

ENHANCEMENTS:

* provider: all 19 credential methods (PAT, Azure CLI, MSI, client-secret, client-certificate, OIDC token / token-file / token-request) now wired in the framework `Configure()` path; non-PAT auth no longer silently no-ops.
* provider: `terraform-registry-manifest.json` updated to declare protocol version 6.0 for Terraform 1.x handshake compatibility.
* provider: `ARM_AUXILIARY_TENANT_IDS` env-var fallback for `auxiliary_tenant_ids` is now active and trims whitespace from each comma-separated element (e.g. `"tenant-a, tenant-b"` → `["tenant-a", "tenant-b"]`). The legacy SDKv2 provider silently discarded this env var (EnvDefaultFunc on TypeList is a no-op); this is intentional new behavior in the framework port.
* provider: explicit `use_cli = false` in HCL is now correctly honoured when `ARM_USE_CLI` is unset — CLI auth is not re-enabled by the env-var default path. Previously the null/false distinction was collapsed, making `use_cli = false` ineffective without also setting `ARM_USE_CLI=false` in the environment (security fix).
* provider: malformed boolean env vars (e.g. `ARM_USE_CLI=flase`) now produce a provider warning diagnostic naming the variable and the bad value, instead of silently treating it as unset.

## [2.0.2] - 2026-09-25

### Added

- `docs/gap-registry.md` — consolidated registry of all 31 ADO API surface areas ranked by provider implementation priority (tiers 1–8).
- Normalised gap-matrix vocabulary across all long-tail tier-8 area matrices (`docs/*-gap-matrix.md`): canonical `implemented`/`read-only`/`gap`/`out-of-scope` status labels applied consistently.
- `docs/profile-corrections.md` — corrections patch for net-new table and stat line in the accounts/profile coverage analysis.
- Updated `docs/api-coverage-roadmap.md` with verified FEAT-1/2/3/4 statuses.

## [2.0.0] - 2026-07-10

_This section was headed "3.0.0" when it was written; the release it describes was tagged v2.0.0._

### BREAKING CHANGES

- **Mux scaffold removed.** The provider no longer uses `tf6muxserver` +
  `tf5to6server`. All `betterado_*` resources and data sources are now served
  exclusively by terraform-plugin-framework. Requires **Terraform >= 1.x**
  (plugin protocol 6). Users running Terraform 0.12–0.14 must upgrade.

### INTERNAL

- `azuredevops/framework.go` re-export shim deleted.
- `azuredevops/provider.go` SDKv2 `Provider()` factory no longer used from
  `main.go`; `ResourcesMap` and `DataSourcesMap` are empty.
- `main.go` now calls `tf6server.Serve` directly with
  `providerserver.NewProtocol6WithError`.

### FEATURES

- **`betterado_task_group` data source migrated to terraform-plugin-framework.**
  `data.betterado_task_group` now uses the framework implementation served through
  the mux provider; SDKv2 files (`data_task_group.go`, `data_task_group_test.go`)
  deleted. Schema is unchanged (`project_id`, `id`, `name`, `friendly_name`,
  `description`, `category`, `version`, `input`, `task`, `runs_on`, `author`,
  `icon_url`). Acceptance tests use `ProtoV6ProviderFactories` (mux) with
  `ExpectNonEmptyPlan: false` and `CaptureLiveEvidence("acceptance-resource-task-group-datasource", ...)`.

- **`betterado_variable_group_variable` resource migrated to
  terraform-plugin-framework.** `betterado_variable_group_variable` now uses
  the framework implementation served through the mux provider; the SDKv2 file
  (`resource_variable_group_variable.go`) is deleted. Schema is unchanged
  (`project_id`, `variable_group_id`, `name`, `value`, `secret_value`). Secret
  variables use `UseStateForUnknown` plan modifier to preserve the sensitive
  value on read-back. Acceptance tests use `ProtoV6ProviderFactories` (mux)
  with `ExpectNonEmptyPlan: false`, import verify, and
  `CaptureLiveEvidence("acceptance-resource-variable-group-variable", ...)`.

- **`betterado_variable_group` resource and data source migrated to
  terraform-plugin-framework.** Both `betterado_variable_group` (resource) and
  `data.betterado_variable_group` (data source) now use the framework
  implementation served through the mux provider; SDKv2 files
  (`resource_variable_group.go`, `data_variable_group.go`, and their unit-test
  companions) removed. Schema is unchanged (including `key_vault` nested block
  for KeyVault-backed groups and sensitive `is_secret` flag on variable entries).
  Acceptance tests use `ProtoV6ProviderFactories` (mux) with
  `ExpectNonEmptyPlan: false`, import verify, and
  `CaptureLiveEvidence("acceptance-resource-variable-group", ...)`.
  Note: post-destroy race on the ADO side was observed during final live gate;
  fix committed (WI-9 iter 7); gate rerun pending review.

- **`betterado_agent_queue` resource and data source migrated to
  terraform-plugin-framework.** Both `betterado_agent_queue` (resource) and
  `data.betterado_agent_queue` (data source) now use the framework
  implementation served through the mux provider; SDKv2 files
  (`resource_agent_queue.go`, `data_agent_queue.go`, and their unit-test
  companions) removed. Schema is unchanged (`project_id`, `name`,
  `agent_pool_id`). Acceptance tests use the standing fixture project with
  `ProtoV6ProviderFactories` (mux), `ExpectNonEmptyPlan: false`, import verify,
  and `CaptureLiveEvidence("acceptance-resource-agent-queue", ...)`.

- **`betterado_elastic_pool` resource migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux
  provider; SDKv2 file (`resource_elastic_pool.go`) removed. Schema is
  unchanged (`name`, `azure_resource_id`, `service_endpoint_id`,
  `service_endpoint_scope`, `desired_idle`, `max_capacity`,
  `recycle_after_each_use`, `agent_interactive_ui`, `time_to_live_minutes`,
  `auto_provision`, `auto_update`, `project_id`). Acceptance tests updated to
  use `ProtoV6ProviderFactories` (mux) with `ExpectNonEmptyPlan: false`, import
  verify, and `CaptureLiveEvidence("acceptance-resource-elastic-pool", ...)`.

- **`betterado_deployment_group` resource migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux
  provider; SDKv2 file (`resource_deployment_group.go`) removed. Schema is
  unchanged (`project_id`, `name`, `description`, `pool_id`, `machine_count`);
  the SDKv2 `timeouts` block is no longer exposed (framework handles timeouts
  internally). Acceptance tests updated to use the standing fixture project to
  avoid the 1000-project ADO org limit. Verified by live acceptance tests
  `TestAccDeploymentGroup_basic`, `TestAccDeploymentGroup_update`,
  `TestAccDeploymentGroup_withPoolId` with idempotency re-plan, import, and
  `CaptureLiveEvidence`.

- **`betterado_agent_pool` resource migrated to terraform-plugin-framework.** The
  resource now uses the terraform-plugin-framework implementation served through
  the mux provider; SDKv2 files removed. Schema is unchanged (`name`, `pool_type`,
  `auto_provision`, `auto_update`). Verified by live acceptance test
  `TestAccAgentPool_basic` with idempotency re-plan and import.

- **`betterado_agent_pool` and `betterado_agent_pools` data sources migrated to
  terraform-plugin-framework.** Both data sources now use the framework
  implementation served through the mux provider; SDKv2 files removed. Verified
  by live acceptance tests `TestAccAgentPoolDataSource_basic` and
  `TestAccAgentPoolsDataSource_Basic`.

- **`betterado_environment` resource and data source migrated to
  terraform-plugin-framework.** Both `betterado_environment` (resource) and
  `data.betterado_environment` (data source) now use the framework implementation
  served through the mux provider; SDKv2 files (`resource_environment.go`,
  `data_environment.go`, and their unit-test companions) removed. Schema is
  unchanged (`project_id`, `name`, `description`); the data source additionally
  accepts `environment_id` for lookup by numeric ID. Acceptance tests use the
  standing fixture project with `ProtoV6ProviderFactories` (mux),
  `ExpectNonEmptyPlan: false`, import verify, and
  `CaptureLiveEvidence("acceptance-resource-environment", ...)`.

- **`betterado_environment_resource_kubernetes` resource migrated to
  terraform-plugin-framework.** The resource now uses the framework implementation
  served through the mux provider; SDKv2 source files removed. Schema is unchanged
  (`project_id`, `environment_id`, `service_endpoint_id`, `name`, `namespace`,
  `cluster_name`, `tags`). Verified by live acceptance test
  `TestAccEnvironmentResourceKubernetes_createUpdate` with idempotency re-plan
  and clean destroy.

### Changed

- Migrated `betterado_agent_pool`, `betterado_agent_queue`, `betterado_deployment_group`,
  `betterado_elastic_pool`, `betterado_environment`, `betterado_environment_resource_kubernetes`,
  `betterado_variable_group`, `betterado_variable_group_variable` resources and
  `betterado_agent_pool`, `betterado_agent_pools`, `betterado_agent_queue`,
  `betterado_environment`, `betterado_variable_group`, `betterado_task_group` data sources
  to terraform-plugin-framework (plugin-framework v1.0.5+, muxed with SDKv2).

### ENHANCEMENTS

- **`betterado_workitemtrackingprocess_*` resources and data sources migrated to terraform-plugin-framework (13 resources, 4 data sources).** All `workitemtrackingprocess` resources and data sources now use the terraform-plugin-framework implementation served through the mux provider. No behavioural changes; the public HCL surface is identical. Resources migrated: `betterado_workitemtrackingprocess_process`, `betterado_workitemtrackingprocess_workitemtype`, `betterado_workitemtrackingprocess_state`, `betterado_workitemtrackingprocess_inherited_state`, `betterado_workitemtrackingprocess_page`, `betterado_workitemtrackingprocess_inherited_page`, `betterado_workitemtrackingprocess_list`, `betterado_workitemtrackingprocess_field`, `betterado_workitemtrackingprocess_rule`, `betterado_workitemtrackingprocess_control`, `betterado_workitemtrackingprocess_group`, `betterado_workitemtrackingprocess_inherited_control`, `betterado_workitemtrackingprocess_system_control`. Data sources migrated: `betterado_workitemtrackingprocess_process`, `betterado_workitemtrackingprocess_processes`, `betterado_workitemtrackingprocess_workitemtype`, `betterado_workitemtrackingprocess_workitemtypes`.

### BREAKING CHANGES

- **`betterado_project.features` attribute removed in framework migration.** The `features` inline TypeMap that was present in the SDKv2 `betterado_project` schema has been **deliberately removed** from the terraform-plugin-framework implementation (`resource_project_framework.go`). Feature management is now the exclusive responsibility of the separate `betterado_project_features` resource, which provides cleaner state management and avoids the "provider produced inconsistent result" errors observed with the inline implementation.

  **Migration required:** Terraform configurations that set `features = { ... }` on `betterado_project` must be updated to use a separate `betterado_project_features` resource:

  ```hcl
  # Before (SDKv2, no longer supported)
  resource "betterado_project" "example" {
    name    = "my-project"
    features = {
      boards    = "enabled"
      artifacts = "disabled"
    }
  }

  # After (framework migration)
  resource "betterado_project" "example" {
    name = "my-project"
  }

  resource "betterado_project_features" "example" {
    project_id = betterado_project.example.id
    features = {
      boards    = "enabled"
      artifacts = "disabled"
    }
  }
  ```

  See `docs/core-gap-matrix.md` for full documentation of this change.

### FEATURES

- **Core gap matrix added.** `docs/core-gap-matrix.md` documents every ADO Projects/Teams/Features/PipelineSettings/Tags REST API v7.1 field for all 7 core resources (`betterado_project`, `betterado_project_features`, `betterado_project_pipeline_settings`, `betterado_project_tags`, `betterado_team`, `betterado_team_administrators`, `betterado_team_members`) with implemented/read-only/gap/out-of-scope/breaking-deferral status.

- **`betterado_project` resource migrated to terraform-plugin-framework.** Served through the mux provider alongside remaining SDKv2 resources. Import-by-name and import-by-UUID both supported. 404 in Read → `resp.State.RemoveResource`. `process_template_id` is computed. Acceptance test `TestAccProject_importByName` verifies import round-trip. `name` validated non-whitespace; `visibility` validated as `private`/`public`; `version_control` validated as `Git`/`Tfvc` using `terraform-plugin-framework-validators`.

- **`data.betterado_project` and `data.betterado_projects` data sources migrated to terraform-plugin-framework.** Lookup by name or ID. Acceptance tests updated to use `GetMuxedProviderFactories()`.

- **`betterado_project_features` resource migrated to terraform-plugin-framework.** Enable/disable per-project features (boards, pipelines, artifacts, repositories) with idempotent apply and clean destroy. `project_id` validated as UUID; feature map keys validated as known feature names; feature map values validated as `enabled`/`disabled` using `terraform-plugin-framework-validators`.

- **`betterado_project_pipeline_settings` resource migrated to terraform-plugin-framework** (`resource_project_pipeline_settings_framework.go`). All 6 pipeline general settings fields mapped; `project_id` validated as UUID. Removed from SDKv2 `ResourcesMap`.

- **`betterado_project_tags` resource migrated to terraform-plugin-framework** (`resource_project_tags_framework.go`). Tag add/remove via JSON Patch operations against the Project Properties API. `project_id` validated as UUID. Removed from SDKv2 `ResourcesMap`.

- **`betterado_team` resource migrated to terraform-plugin-framework** (`resource_team_framework.go`). Manages team name, description, administrators (via Identity security namespace ACL), and members (via Identity API). `project_id` validated as UUID. Removed from SDKv2 `ResourcesMap`.

- **`betterado_team_administrators` resource migrated to terraform-plugin-framework** (`resource_team_administrators_framework.go`). `add`/`overwrite` mode; `project_id` and `team_id` validated as UUIDs. Removed from SDKv2 `ResourcesMap`.

- **`betterado_team_members` resource migrated to terraform-plugin-framework** (`resource_team_members_framework.go`). `add`/`overwrite` mode; `project_id` and `team_id` validated as UUIDs. Removed from SDKv2 `ResourcesMap`.

- **`data.betterado_team` data source migrated to terraform-plugin-framework** (`data_team_framework.go`). Reads team by name within a project, including members, administrators, and descriptor. Removed from SDKv2 `DataSourcesMap`.

- **`data.betterado_teams` data source migrated to terraform-plugin-framework** (`data_teams_framework.go`). Lists all teams across projects or within a specific project. Removed from SDKv2 `DataSourcesMap`.

- **`data.betterado_client_config` data source migrated to terraform-plugin-framework** (`data_client_config_framework.go`). Returns organization metadata. Removed from SDKv2 `DataSourcesMap`.

### BUG FIXES

- **`betterado_project_features` silent feature-state failure surfaced.** `applyFeatureStates` now checks the `ContributedFeatureState` returned by `SetFeatureStateForScope` and returns a clear error when the API returns HTTP 200 but did not apply the requested state (e.g. testplans requires a paid license). Previously, the provider would silently accept the response and trigger an "inconsistent result after apply" panic on the next plan.

- **Fixture safety hardened in acceptance tests.** `SharedReleaseFixture`/`smokeResolveProject` now fail loudly when `betterado-standing-demo` is not found, preventing silent project creation that would exhaust the org's 1000-project soft-delete cap.

- **`betterado_team_administrators` and `betterado_team_members` framework resources: "provider produced inconsistent result after apply" fixed.** `Create` now sets Terraform state from the plan values directly rather than re-reading from the Azure DevOps Identity API immediately after the write — the ACL propagation is eventual-consistency and the read-back was returning a stale empty list. A nil-slice bug in `readIntoModel` was also fixed: `var result []string` (produces a null Set in state) replaced with `make([]string, 0)` (produces an empty Set, preventing plan diff on subsequent applies).

### FEATURES

- **`betterado_extension_install` resource (new, framework-native).** Installs and uninstalls Azure DevOps Marketplace extensions at the organisation level via the ExtensionManagement API. Manages `publisher_id` + `extension_id`; supports `version` (optional, defaults to latest); idempotent apply and destroy. Registered in the framework provider only — no SDKv2 registration.

### FEATURES

- **New resource `betterado_pipeline_approval`** — manages a Pipelines Approval
  decision in Azure DevOps via terraform-plugin-framework. Supports reading and
  updating (approve/reject with optional comment) an existing pipeline approval
  request using the ADO Pipelines Approvals API (`_apis/pipelines/approvals`).
  Schema: `project_id` (required), `approval_id` (required), `status` (required,
  `approved`/`rejected`), `comment` (optional). Approval IDs are ephemeral
  (bound to a specific pipeline run) and not importable.
- **New data source `betterado_pipeline_approvals`** — lists pending pipeline
  approval requests for a given pipeline run in Azure DevOps. Required attributes:
  `project_id` and `pipeline_run_id`. Returns a computed `approvals` list; each
  item exposes `id`, `status`, `comment`, `instructions`, and `approved_by_id`.

- **7 branch policy resources migrated to terraform-plugin-framework** (`betterado_branch_policy_auto_reviewers`, `betterado_branch_policy_build_validation`, `betterado_branch_policy_comment_resolution`, `betterado_branch_policy_merge_types`, `betterado_branch_policy_min_reviewers`, `betterado_branch_policy_status_check`, `betterado_branch_policy_work_item_linking`). All resources now use the framework implementation served through the mux provider. Schema and CRUD semantics are unchanged; `settings` and `scope` continue to use block syntax. Verified by live acceptance tests `TestAccBranchPolicy*`.

- **7 repository policy resources migrated to terraform-plugin-framework** (`betterado_repository_policy_author_email_pattern`, `betterado_repository_policy_case_enforcement`, `betterado_repository_policy_check_credentials`, `betterado_repository_policy_file_path_pattern`, `betterado_repository_policy_max_file_size`, `betterado_repository_policy_max_path_length`, `betterado_repository_policy_reserved_names`). All resources now use the framework implementation served through the mux provider. Schema is unchanged; `repository_ids` is a flat list attribute. Verified by live acceptance tests `TestAccRepositoryPolicy*`.

- **6 approvalsandchecks resources migrated to terraform-plugin-framework** (`betterado_check_approval`, `betterado_check_branch_control`, `betterado_check_business_hours`, `betterado_check_exclusive_lock`, `betterado_check_required_template`, `betterado_check_rest_api`). All resources now use the framework implementation served through the mux provider. Schema and CRUD semantics are unchanged; resources target pipeline environments and other resource types via `target_resource_id`/`target_resource_type`. Verified by live acceptance tests `TestAccCheck*`.

- Added `docs/policy-gap-matrix.md` and `docs/approvalsandchecks-gap-matrix.md` documenting parity between the betterado provider and the upstream microsoft/azuredevops provider for policy and checks resources.

### FEATURES

- **New resource `betterado_pipeline`** — manages a Pipelines v2 pipeline
  (`_apis/pipelines`) in Azure DevOps via terraform-plugin-framework. Supports
  Create, Read, Update (name/folder via PATCH), and Delete. Schema: `project_id`
  (required, ForceNew), `name` (required), `folder` (optional/computed, default `\`),
  `configuration_type` (optional/computed, ForceNew, default `yaml`, allowed values:
  `yaml`/`designerJson`/`justInTime`, validated at plan time via `stringvalidator.OneOf`),
  `id` (computed), `revision` (computed), `url` (computed). Coexists with
  `betterado_build_definition` — see `docs/pipelines-v2-gap-matrix.md` for the full
  overlap analysis.
- **New data source `betterado_pipeline`** — reads an existing Azure Pipelines v2
  pipeline definition by `pipeline_id`. Returns `name`, `folder`,
  `configuration_type`, `revision`, and `url`.
- **New data source `betterado_pipeline_run`** — reads a pipeline run's status
  and result by `pipeline_id` and `run_id`. Returns `state`, `result`,
  `created_date`, `finished_date`, and `url`.

### FEATURES

- **`betterado_notification_subscription` resource and data source.** Manages
  Azure DevOps notification subscriptions via the ADO Notification API v7.1.
  The resource supports creating, reading, updating, and deleting subscriptions
  with `subscription_type` (event type ID), `subscriber_id` (identity), `channel_type`,
  `channel_address`, `filter_type`, and `filter_criteria` attributes scoped to a
  `project_id`. A companion data source reads an existing subscription by ID
  and exposes all schema attributes as computed outputs. Registered in the
  framework provider only (not SDKv2 `provider.go`). Verified by live acceptance
  test `TestAccNotificationSubscription_basic`.

### FEATURES

- **`betterado_area` and `betterado_iteration` data sources migrated to terraform-plugin-framework.** Both data sources are now served through the mux provider using framework implementations (`data_area_framework.go`, `data_iteration_framework.go`). The SDKv2 implementations (`data_area.go`, `data_iteration.go`) have been removed. Schema is unchanged: `project_id`, `path`, `fetch_children`, `name`, `has_children`, `children`. Verified by live acceptance tests `TestAccAreaDataSource_Read` and `TestAccIterationDataSource_Read`.
- **`betterado_workitemquery` and `betterado_workitemquery_folder` migrated to terraform-plugin-framework.** Both resources are now served through the mux provider using framework implementations (`resource_workitemquery_framework.go`, `resource_workitemquery_folder_framework.go`). The SDKv2 implementations have been removed. All schema attributes are preserved including the `ExactlyOneOf(parent_id, area)` constraint and `ForceNew` fields. Verified by live acceptance tests `TestAccWorkItemQuery_UnderArea` and `TestAccWorkItemQueryFolder_UnderArea`.
- **`betterado_workitem` migrated to terraform-plugin-framework with full validator parity.** The resource
  is now served through the mux provider using the terraform-plugin-framework
  implementation (`resource_workitem_framework.go`). The SDKv2 implementation
  (`resource_workitem.go`) has been removed. CRUD operations target the Work
  Item Tracking REST API; the schema is unchanged. Validators restored to SDKv2
  parity: UUID pattern on `project_id`, non-whitespace on `title`/`type`/`state`/
  `area_path`/`iteration_path`, `ConflictsWith` between `custom_fields` and
  `additional_fields_json`, size floor on `tags`, and `AtLeast(1)` on `parent_id`.
  Orphaned SDKv2 helper (`utils/classification.go`) deleted. All 8 acceptance
  tests converted to use `SharedFixtureProjectName` (no ad-hoc project creation).
  Verified by live acceptance test `TestAccWorkItem_basic`.
- **`betterado_workitemtracking_field` migrated to terraform-plugin-framework.**
  The resource is now served through the mux provider using the framework
  implementation (`resource_field_framework.go`). The SDKv2 implementation
  (`resource_field.go`) has been removed. All schema attributes are preserved
  including computed attributes (`can_sort_by`, `is_queryable`, `is_identity`,
  `is_picklist`, `supported_operations`) and the `restore`/`WriteOnly` field.
  Verified by live acceptance test `TestAccWorkItemTrackingField_Basic`.

### Changed (Framework Migration)

- `betterado_group` resource: migrated to terraform-plugin-framework; schema unchanged (`scope`, `display_name`, `description`, `mail`, `members`, `origin_id` optional; `descriptor`, `domain`, `group_id`, `origin`, `principal_name`, `subject_kind`, `url` computed).
- `betterado_group_membership` resource: migrated to terraform-plugin-framework; schema unchanged (`group` required, `members` required set of strings, `mode` optional).
- `betterado_descriptor` data source: migrated to terraform-plugin-framework; schema unchanged (`storage_key` required; `descriptor`, `id` computed).
- `betterado_storage_key` data source: migrated to terraform-plugin-framework; schema unchanged (`descriptor` required; `storage_key`, `id` computed).
- `betterado_group` data source: migrated to terraform-plugin-framework; schema unchanged (`name` required, `project_id` optional; `descriptor`, `group_id`, `id`, `origin`, `origin_id` computed).
- `betterado_group_membership` data source: migrated to terraform-plugin-framework; schema unchanged (`group_descriptor` required; `members` list of string, `id` computed).
- `betterado_groups` data source: migrated to terraform-plugin-framework; schema unchanged (`project_id` optional; `groups` set with `id`, `descriptor`, `display_name`, `origin`, `origin_id`, `domain`, `mail_address`, `principal_name` computed).
- `betterado_user` data source: migrated to terraform-plugin-framework; schema unchanged (`descriptor` required; `display_name`, `domain`, `mail_address`, `origin`, `origin_id`, `principal_name`, `subject_kind` computed).
- `betterado_users` data source: migrated to terraform-plugin-framework; schema unchanged (`principal_name`, `origin`, `origin_id`, `subject_types` optional; `users` set computed).
- `betterado_service_principal` data source: migrated to terraform-plugin-framework; schema unchanged (`display_name` required; `descriptor`, `origin`, `origin_id` computed).
- `betterado_identity_group` data source: migrated to terraform-plugin-framework; schema unchanged (`name`, `project_id` required; `descriptor`, `id`, `subject_descriptor` computed).
- `betterado_identity_groups` data source: migrated to terraform-plugin-framework; schema unchanged (`project_id` optional; `groups` set with `id`, `name`, `descriptor`, `subject_descriptor` computed).
- `betterado_identity_user` data source: migrated to terraform-plugin-framework; schema unchanged (`name` required, `search_filter` optional; `descriptor`, `id`, `subject_descriptor` computed).

### FEATURES

- **`betterado_identity_group` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`name` required, `project_id` required; `descriptor`,
  `subject_descriptor` computed).
  Verified by live acceptance test `TestAccIdentityDataSources_Framework/IdentityGroup`.

- **`betterado_identity_groups` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`project_id` optional; `groups` set computed with `id`, `name`,
  `descriptor`, `subject_descriptor`).
  Verified by live acceptance test `TestAccIdentityDataSources_Framework/IdentityGroups`.

- **`betterado_identity_user` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`name` required; `search_filter` optional/computed defaulting to
  `General`; `descriptor`, `subject_descriptor` computed).
  Verified by live acceptance test `TestAccIdentityDataSources_Framework/IdentityUser`.

- **`betterado_user` data source migrated to terraform-plugin-framework.** The
  data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`descriptor` required; `display_name`, `domain`, `mail_address`,
  `origin`, `origin_id`, `principal_name`, `subject_kind` computed).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/User`.

- **`betterado_users` data source migrated to terraform-plugin-framework.** The
  data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`principal_name`, `origin`, `origin_id`, `subject_types` optional
  filters; `users` set computed with `id`, `descriptor`, `principal_name`, `origin`,
  `origin_id`, `display_name`, `mail_address`).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/Users`.

- **`betterado_groups` data source migrated to terraform-plugin-framework.** The
  data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`project_id` optional; `groups` set computed with `id`,
  `descriptor`, `display_name`, `origin`, `origin_id`, `domain`, `mail_address`,
  `principal_name`).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/Groups`.

- **`betterado_service_principal` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`display_name` required; `descriptor`, `origin_id`, `origin`
  computed).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/ServicePrincipal`.

### Changed

- Migrated `betterado_feed`, `betterado_feed_permission`, `betterado_feed_retention_policy`, and `data.betterado_feed` from terraform-plugin-sdk/v2 to terraform-plugin-framework (mux provider).

### FEATURES

- **`betterado_feed` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served
  through the mux provider. CRUD operations target the ADO Packaging Feeds API
  (`_apis/packaging/feeds`). Schema is unchanged (`name`, `project_id`, `id`,
  `features`). Soft-deleted feeds are treated as destroyed and re-created on
  next apply. Verified by live acceptance tests
  `TestAccFeedFramework_basic` and
  `TestAccFeedFramework_withProject`.

- **`betterado_feed_permission` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served
  through the mux provider. Manages a single permission entry per resource
  instance; `display_name`, `identity_id`, `identity_descriptor`, `role`,
  `feed_id`, and `project_id` are all exposed. Verified by live acceptance tests
  `TestAccFeedPermissionFramework_basic`.

- **`data.betterado_feed` migrated to terraform-plugin-framework.**
  The data source now uses the terraform-plugin-framework implementation served
  through the mux provider. Lookup by `name` (org-scoped) or `feed_id` (UUID,
  project-scoped) is supported; `name`, `feed_id`, `project_id`, and `id` are
  all exposed. Verified by live acceptance tests
  `TestAccFeedDataSourceFramework_byName` and
  `TestAccFeedDataSourceFramework_byId`.

- **`betterado_feed_retention_policy` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served
  through the mux provider alongside the existing SDKv2 path. CRUD operations
  target the ADO Packaging Feeds retention-policy API
  (`_apis/packaging/feeds/{feedId}/retentionpolicies`). Schema is unchanged
  (`feed_id`, `project_id`, `count_limit`,
  `days_to_keep_recently_downloaded_packages`). Verified by live acceptance
  tests `TestAccFeedRetentionPolicyFramework_projectBasic` and
  `TestAccFeedRetentionPolicyFramework_update`.

### ENHANCEMENTS

- **Migrated `betterado_serviceendpoint_*` (24 resources + 8 data sources) from terraform-plugin-sdk/v2 to terraform-plugin-framework** via the mux provider.
  All service endpoint resources and data sources now use the framework implementation; SDKv2 registrations
  have been removed. The following types are included:
  - Resources: `betterado_serviceendpoint_generic`, `betterado_serviceendpoint_generic_v2`,
    `betterado_serviceendpoint_generic_git`, `betterado_serviceendpoint_azurerm`, `betterado_serviceendpoint_aws`,
    `betterado_serviceendpoint_azure_service_bus`, `betterado_serviceendpoint_gcp_terraform`,
    `betterado_serviceendpoint_dockerregistry`, `betterado_serviceendpoint_azurecr`,
    `betterado_serviceendpoint_github`, `betterado_serviceendpoint_github_enterprise`,
    `betterado_serviceendpoint_gitlab`, `betterado_serviceendpoint_bitbucket`,
    `betterado_serviceendpoint_jenkins`, `betterado_serviceendpoint_argocd`,
    `betterado_serviceendpoint_incomingwebhook`, `betterado_serviceendpoint_externaltfs`,
    `betterado_serviceendpoint_azuredevops`, `betterado_serviceendpoint_black_duck`,
    `betterado_serviceendpoint_checkmarx_one`, `betterado_serviceendpoint_checkmarx_sca`,
    `betterado_serviceendpoint_checkmarx_sast`, `betterado_serviceendpoint_artifactory`,
    `betterado_serviceendpoint_dynamics_lifecycle_services`
  - Data sources: `betterado_serviceendpoint_generic_v2`, `betterado_serviceendpoint_azurerm`,
    `betterado_serviceendpoint_dockerregistry`, `betterado_serviceendpoint_azurecr`,
    `betterado_serviceendpoint_github`, `betterado_serviceendpoint_bitbucket`,
    `betterado_serviceendpoint_npm`, `betterado_serviceendpoint_sonarcloud`

### FEATURES

- **`betterado_serviceendpoint_generic` resource migrated to terraform-plugin-framework.**
  Supports `url`, `username`, `password`, and optional `description` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_generic_v2` resource and data source migrated to terraform-plugin-framework.**
  Supports arbitrary endpoint types, authorization schemes, authorization parameters, and data parameters.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_generic_git` resource migrated to terraform-plugin-framework.**
  Supports `repository_url`, `username`, `password`, and `enable_pipelines_access` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azurerm` resource and data source migrated to terraform-plugin-framework.**
  Supports Service Principal (manual and automatic) and Managed Identity authentication modes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_aws` resource migrated to terraform-plugin-framework.**
  Supports `access_key_id`, `secret_access_key`, and optional `session_token` and `role_to_assume` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azure_service_bus` resource migrated to terraform-plugin-framework.**
  Supports `connection_string` for Service Bus endpoint authentication.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_gcp_terraform` resource migrated to terraform-plugin-framework.**
  Supports GCP service account JSON credentials for Terraform operations.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_dockerregistry` resource and data source migrated to terraform-plugin-framework.**
  Supports Docker Hub and custom registry types with username + password authentication.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azurecr` resource and data source migrated to terraform-plugin-framework.**
  Supports service principal and managed identity authentication for Azure Container Registry.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_github` resource and data source migrated to terraform-plugin-framework.**
  Supports PAT (`personal_access_token`) and OAuth (`oauth_configuration_id`) authentication schemes.
  Deregistered from the SDKv2 provider; served through the mux provider. Verified by live acceptance
  test `TestAccServiceEndpointGitHub_basic` (apply → read-back → idempotency re-plan → destroy).

- **`betterado_serviceendpoint_github_enterprise` resource migrated to terraform-plugin-framework.**
  Supports PAT and OAuth authentication; schema unchanged (`project_id`, `service_endpoint_name`,
  `github_enterprise_url`, `personal_access_token`, `oauth_configuration_id`, `description`).
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_gitlab` resource migrated to terraform-plugin-framework.**
  Username + password basic authentication. Deregistered from the SDKv2 provider; served through
  the mux provider.

- **`betterado_serviceendpoint_bitbucket` resource and data source migrated to terraform-plugin-framework.**
  Username + password basic authentication. Deregistered from the SDKv2 provider; served through
  the mux provider.

- **`betterado_serviceendpoint_jenkins` resource migrated to terraform-plugin-framework.**
  Supports username + password authentication with optional `accept_untrusted_certs` flag.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_argocd` resource migrated to terraform-plugin-framework.**
  Supports both token (`authentication_token`) and basic (`authentication_basic`) authentication modes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_incomingwebhook` resource migrated to terraform-plugin-framework.**
  Supports `webhook_name`, optional `secret`, and optional `http_header` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_externaltfs` resource migrated to terraform-plugin-framework.**
  Uses `auth_personal` block with `personal_access_token` for Token authentication.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azuredevops` resource migrated to terraform-plugin-framework.**
  Supports `org_url`, `release_api_url`, and `personal_access_token` attributes.
  Deprecated: use `betterado_serviceendpoint_runpipeline` instead.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_black_duck` resource migrated to terraform-plugin-framework.**
  Supports `server_url` and `api_token` attributes for Black Duck security scanning.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_checkmarx_one` resource migrated to terraform-plugin-framework.**
  Supports `server_url`, `authentication_url`, `tenant`, `client_id`, and `client_secret` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_checkmarx_sca` resource migrated to terraform-plugin-framework.**
  Supports `server_url`, `access_control_url`, `tenant`, `username`, and `password` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_checkmarx_sast` resource migrated to terraform-plugin-framework.**
  Supports `server_url`, `username`, and `password` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_artifactory` resource migrated to terraform-plugin-framework.**
  Supports both token (`authentication_token`) and basic (`authentication_basic`) authentication modes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_dynamics_lifecycle_services` resource migrated to terraform-plugin-framework.**
  Uses `authorization_endpoint`, `lifecycle_services_api_endpoint`, `client_id`, `username`, and `password`
  attributes with `UsernamePassword` authentication scheme.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_npm` data source migrated to terraform-plugin-framework.**
  Reads an npm service endpoint by `project_id` + `service_endpoint_name`; returns connection details.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_sonarcloud` data source migrated to terraform-plugin-framework.**
  Reads a SonarCloud service endpoint by `project_id` + `service_endpoint_name`.
  Deregistered from the SDKv2 provider; served through the mux provider.
### FEATURES

- **`betterado_wiki` migrated to terraform-plugin-framework.** The resource now
  uses the terraform-plugin-framework implementation served through the mux
  provider. CRUD operations target the Azure DevOps Wiki API; the schema is
  unchanged (`project_id`, `name`, `type`, `repository_id`, `version`,
  `mapped_path`, `remote_url`, `url`). Project wikis and code wikis are both
  supported. Delete for project wikis now uses the `DeleteWiki` API directly
  (previously attempted to delete the underlying git repository, which was
  unreliable). Verified by live acceptance tests `TestAccWikiResource_projectWiki`
  and `TestAccWikiResource_codeWiki`.

- **`betterado_wiki_page` migrated to terraform-plugin-framework.** The resource
  now uses the terraform-plugin-framework implementation served through the mux
  provider. Schema is unchanged (`project_id`, `wiki_id`, `path`, `content`,
  `etag`). Concurrent page operations are serialised with a mutex to avoid
  ADO's "page already updated by another client" conflict. Verified by live
  acceptance tests `TestAccWikiPageResource_basic` and
  `TestAccWikiPageResource_update`.
### Changed

- Migrated `betterado_servicehook_storage_queue_pipelines` to terraform-plugin-framework (schema and behaviour unchanged).
- Migrated `betterado_servicehook_webhook_tfs` to terraform-plugin-framework (schema and behaviour unchanged).
### ENHANCEMENTS

- **`betterado_git_repository` resource migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served through
  the mux provider. Schema is unchanged (`project_id`, `name`, `default_branch`,
  `disabled`, `parent_repository_id`, `initialization`). Read-only attributes
  `is_fork`, `remote_url`, `size`, `ssh_url`, `url`, `web_url` remain available.
  Verified by live acceptance test `TestAccGitRepositoryFramework`.

- **`betterado_git_repository` data source migrated to terraform-plugin-framework.**
  Reads a single Git repository by `project_id` + `name`; exposes all repository
  attributes. Served through the mux provider. Verified by live acceptance test
  `TestAccDataGitRepositoryFramework`.

- **`betterado_git_repositories` data source migrated to terraform-plugin-framework.**
  Lists Git repositories in an Azure DevOps project; exposes a `repositories` list
  with full repository details per entry. Served through the mux provider.
  Verified by live acceptance test `TestAccDataGitRepositoriesFramework`.

- **`betterado_git_repository_branch` resource migrated to terraform-plugin-framework.**
  Manages a Git branch in an Azure DevOps repository. Schema is unchanged
  (`repository_id`, `name`, `ref_branch`, `is_default`). Served through the mux
  provider. Verified by live acceptance test `TestAccGitRepositoryBranchFramework`.

- **`betterado_git_repository_file` resource migrated to terraform-plugin-framework.**
  Manages a file in an Azure DevOps Git repository. Schema is unchanged
  (`repository_id`, `file`, `content`, `branch`, `commit_message`,
  `overwrite_on_create`). Served through the mux provider. Verified by live
  acceptance test `TestAccGitRepositoryFileFramework`.

- **`betterado_git_repository_file` data source migrated to terraform-plugin-framework.**
  Reads a file from an Azure DevOps Git repository by `repository_id`, `file`, and
  optional `branch`. Served through the mux provider. Verified by live acceptance
  test `TestAccDataGitRepositoryFileFramework`.

### FEATURES

- **New resource `betterado_test_plan`** — manage ADO test plans (framework-native). Supports `project_id`, `name`, `area_path`, `iteration_path`, `start_date`, `end_date`, and computed `root_suite_id`.
- **New resource `betterado_test_suite`** — manage ADO test suites (static, requirement-based, query-based). Supports `project_id`, `plan_id`, `parent_suite_id`, `name`, `suite_type`, and `query_string`.
- **New resource `betterado_test_configuration`** — manage ADO test configurations. Supports `project_id`, `name`, `description`, `is_default`, and `values` (key-value map).
- **New resource `betterado_test_variable`** — manage ADO test configuration variables. Supports `project_id`, `name`, `description`, and `allowed_values`.
- **New data source `betterado_test_run`** — read ADO test run details (read-only). Requires `project_id` and `run_id`.
- **New data source `betterado_test_result`** — read ADO test result details (read-only). Requires `project_id`, `run_id`, and `result_id`.

### Added

- New data source `betterado_accounts` — list ADO accounts accessible to the authenticated user.
- New data source `betterado_profile` — look up a user's ADO profile (display name, email, avatar URL).

### FEATURES

- **`betterado_security_permissions` migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux
  provider. Schema is unchanged (`namespace_id`, `token`, `principal`,
  `permissions`, `replace`). Supports full ACL management via the Azure DevOps
  Security REST API with idempotent apply. Verified by live acceptance test
  `TestAccSecurityPermissionsFramework`.

- **`betterado_security_namespace` data source migrated to terraform-plugin-framework.**
  Reads a security namespace by `id` or `name`; returns `display_name` and an
  `actions` list with `name`, `display_name`, and `bit` per permission action.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataSecurityNamespaceFramework`.

- **`betterado_security_namespace_token` data source migrated to terraform-plugin-framework.**
  Generates a scoped security token for a given namespace and set of resource
  identifiers (`project_id`, `repository_id`, etc.); also supports
  `return_identifier_info` mode to discover required and optional identifiers.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataSecurityNamespaceFramework`.

- **`betterado_security_namespaces` data source migrated to terraform-plugin-framework.**
  Lists all available security namespaces in the Azure DevOps organisation;
  exposes a `namespaces` set with full namespace metadata per entry.
  Served through the mux provider.

- **`betterado_securityrole_assignment` migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux
  provider. Schema is unchanged (`scope`, `resource_id`, `identity_id`,
  `role_name`). Handles ADO inherited-access after delete. Verified by live
  acceptance test `TestAccSecurityroleAssignmentFramework`.

- **`betterado_securityrole_definitions` data source migrated to terraform-plugin-framework.**
  Reads all security role definitions for a given `scope`; exposes a
  `definitions` set with `name`, `display_name`, `description`, `identifier`,
  `scope`, `allow_permissions`, and `deny_permissions` per entry.
  Served through the mux provider. Verified by live acceptance test
  `TestAccDataSecurityroleDefinitionsFramework`.

- **`betterado_project_permissions` migrated to terraform-plugin-framework.**
  The resource now uses the framework implementation served through the mux
  provider. Schema is unchanged (`project_id`, `principal`, `permissions`,
  `replace`). Verified by live acceptance test
  `TestAccProjectPermissionsFramework`.

- **`betterado_area_permissions` migrated to terraform-plugin-framework.**
  Manages area (classification node) ACL permissions. Schema is unchanged
  (`project_id`, `token`, `principal`, `permissions`, `replace`). Served through
  the mux provider. Verified by live acceptance test
  `TestAccAreaPermissionsFramework`.

- **`betterado_build_definition_permissions` migrated to terraform-plugin-framework.**
  Manages build definition ACL permissions. Schema is unchanged
  (`project_id`, `build_definition_id`, `principal`, `permissions`, `replace`).
  Served through the mux provider. Verified by live acceptance test
  `TestAccBuildDefinitionPermissionsFramework`.

- **`betterado_build_folder_permissions` migrated to terraform-plugin-framework.**
  Manages build folder ACL permissions. Schema is unchanged
  (`project_id`, `path`, `principal`, `permissions`, `replace`). Served through
  the mux provider. Verified by live acceptance test
  `TestAccBuildFolderPermissionsFramework`.

- **`betterado_git_permissions` migrated to terraform-plugin-framework.**
  Manages Git repository ACL permissions. Schema is unchanged
  (`project_id`, `repository_id`, `branch_name`, `principal`, `permissions`,
  `replace`). Served through the mux provider. Verified by live acceptance test
  `TestAccGitPermissionsFramework`.

- **`betterado_iteration_permissions` migrated to terraform-plugin-framework.**
  Manages iteration (classification node) ACL permissions. Schema is unchanged
  (`project_id`, `token`, `principal`, `permissions`, `replace`). Served through
  the mux provider. Verified by live acceptance test
  `TestAccIterationPermissionsFramework`.

- **`betterado_library_permissions` migrated to terraform-plugin-framework.**
  Manages library ACL permissions. Schema is unchanged
  (`project_id`, `principal`, `permissions`, `replace`). Served through the mux
  provider. Verified by live acceptance test `TestAccLibraryPermissionsFramework`.

- **`betterado_serviceendpoint_permissions` migrated to terraform-plugin-framework.**
  Manages service endpoint ACL permissions. Schema is unchanged
  (`project_id`, `service_endpoint_id`, `principal`, `permissions`, `replace`).
  Served through the mux provider. Verified by live acceptance test
  `TestAccServiceEndpointPermissionsFramework`.

- **`betterado_servicehook_permissions` migrated to terraform-plugin-framework.**
  Manages service hook ACL permissions. Schema is unchanged
  (`project_id`, `principal`, `permissions`, `replace`). Served through the mux
  provider. Verified by live acceptance test `TestAccServiceHookPermissionsFramework`.

- **`betterado_tagging_permissions` migrated to terraform-plugin-framework.**
  Manages tagging ACL permissions. Schema is unchanged
  (`project_id`, `principal`, `permissions`, `replace`). Served through the mux
  provider. Verified by live acceptance test `TestAccTaggingPermissionsFramework`.

- **`betterado_variable_group_permissions` migrated to terraform-plugin-framework.**
  Manages variable group ACL permissions. Schema is unchanged
  (`project_id`, `variable_group_id`, `principal`, `permissions`, `replace`).
  Served through the mux provider. Verified by live acceptance test
  `TestAccVariableGroupPermissionsFramework`.

- **`betterado_workitemquery_permissions` migrated to terraform-plugin-framework.**
  Manages work item query ACL permissions. Schema is unchanged
  (`project_id`, `path`, `principal`, `permissions`, `replace`). Served through
  the mux provider. Verified by live acceptance test
  `TestAccWorkItemQueryPermissionsFramework`.

- **`betterado_workitemtrackingprocess_process_permissions` migrated to terraform-plugin-framework.**
  Manages work item tracking process ACL permissions. Schema is unchanged
  (`principal`, `permissions`, `replace`). Served through the mux provider.
  Verified by live acceptance test
  `TestAccWorkItemTrackingProcessPermissionsFramework`.

### FEATURES

- **7 branch policy resources migrated to terraform-plugin-framework** (`betterado_branch_policy_auto_reviewers`, `betterado_branch_policy_build_validation`, `betterado_branch_policy_comment_resolution`, `betterado_branch_policy_merge_types`, `betterado_branch_policy_min_reviewers`, `betterado_branch_policy_status_check`, `betterado_branch_policy_work_item_linking`). All resources now use the framework implementation served through the mux provider. Schema and CRUD semantics are unchanged; `settings` and `scope` continue to use block syntax. Verified by live acceptance tests `TestAccBranchPolicy*`.

- **7 repository policy resources migrated to terraform-plugin-framework** (`betterado_repository_policy_author_email_pattern`, `betterado_repository_policy_case_enforcement`, `betterado_repository_policy_check_credentials`, `betterado_repository_policy_file_path_pattern`, `betterado_repository_policy_max_file_size`, `betterado_repository_policy_max_path_length`, `betterado_repository_policy_reserved_names`). All resources now use the framework implementation served through the mux provider. Schema is unchanged; `repository_ids` is a flat list attribute. Verified by live acceptance tests `TestAccRepositoryPolicy*`.

- **6 approvalsandchecks resources migrated to terraform-plugin-framework** (`betterado_check_approval`, `betterado_check_branch_control`, `betterado_check_business_hours`, `betterado_check_exclusive_lock`, `betterado_check_required_template`, `betterado_check_rest_api`). All resources now use the framework implementation served through the mux provider. Schema and CRUD semantics are unchanged; resources target pipeline environments and other resource types via `target_resource_id`/`target_resource_type`. Verified by live acceptance tests `TestAccCheck*`.

- Added `docs/policy-gap-matrix.md` and `docs/approvalsandchecks-gap-matrix.md` documenting parity between the betterado provider and the upstream microsoft/azuredevops provider for policy and checks resources.

### FEATURES

- **New resource `betterado_pipeline`** — manages a Pipelines v2 pipeline
  (`_apis/pipelines`) in Azure DevOps via terraform-plugin-framework. Supports
  Create, Read, Update (name/folder via PATCH), and Delete. Schema: `project_id`
  (required, ForceNew), `name` (required), `folder` (optional/computed, default `\`),
  `configuration_type` (optional/computed, ForceNew, default `yaml`, allowed values:
  `yaml`/`designerJson`/`justInTime`, validated at plan time via `stringvalidator.OneOf`),
  `id` (computed), `revision` (computed), `url` (computed). Coexists with
  `betterado_build_definition` — see `docs/pipelines-v2-gap-matrix.md` for the full
  overlap analysis.
- **New data source `betterado_pipeline`** — reads an existing Azure Pipelines v2
  pipeline definition by `pipeline_id`. Returns `name`, `folder`,
  `configuration_type`, `revision`, and `url`.
- **New data source `betterado_pipeline_run`** — reads a pipeline run's status
  and result by `pipeline_id` and `run_id`. Returns `state`, `result`,
  `created_date`, `finished_date`, and `url`.

### FEATURES

- **`betterado_notification_subscription` resource and data source.** Manages
  Azure DevOps notification subscriptions via the ADO Notification API v7.1.
  The resource supports creating, reading, updating, and deleting subscriptions
  with `subscription_type` (event type ID), `subscriber_id` (identity), `channel_type`,
  `channel_address`, `filter_type`, and `filter_criteria` attributes scoped to a
  `project_id`. A companion data source reads an existing subscription by ID
  and exposes all schema attributes as computed outputs. Registered in the
  framework provider only (not SDKv2 `provider.go`). Verified by live acceptance
  test `TestAccNotificationSubscription_basic`.

### FEATURES

- **`betterado_area` and `betterado_iteration` data sources migrated to terraform-plugin-framework.** Both data sources are now served through the mux provider using framework implementations (`data_area_framework.go`, `data_iteration_framework.go`). The SDKv2 implementations (`data_area.go`, `data_iteration.go`) have been removed. Schema is unchanged: `project_id`, `path`, `fetch_children`, `name`, `has_children`, `children`. Verified by live acceptance tests `TestAccAreaDataSource_Read` and `TestAccIterationDataSource_Read`.
- **`betterado_workitemquery` and `betterado_workitemquery_folder` migrated to terraform-plugin-framework.** Both resources are now served through the mux provider using framework implementations (`resource_workitemquery_framework.go`, `resource_workitemquery_folder_framework.go`). The SDKv2 implementations have been removed. All schema attributes are preserved including the `ExactlyOneOf(parent_id, area)` constraint and `ForceNew` fields. Verified by live acceptance tests `TestAccWorkItemQuery_UnderArea` and `TestAccWorkItemQueryFolder_UnderArea`.
- **`betterado_workitem` migrated to terraform-plugin-framework with full validator parity.** The resource
  is now served through the mux provider using the terraform-plugin-framework
  implementation (`resource_workitem_framework.go`). The SDKv2 implementation
  (`resource_workitem.go`) has been removed. CRUD operations target the Work
  Item Tracking REST API; the schema is unchanged. Validators restored to SDKv2
  parity: UUID pattern on `project_id`, non-whitespace on `title`/`type`/`state`/
  `area_path`/`iteration_path`, `ConflictsWith` between `custom_fields` and
  `additional_fields_json`, size floor on `tags`, and `AtLeast(1)` on `parent_id`.
  Orphaned SDKv2 helper (`utils/classification.go`) deleted. All 8 acceptance
  tests converted to use `SharedFixtureProjectName` (no ad-hoc project creation).
  Verified by live acceptance test `TestAccWorkItem_basic`.
- **`betterado_workitemtracking_field` migrated to terraform-plugin-framework.**
  The resource is now served through the mux provider using the framework
  implementation (`resource_field_framework.go`). The SDKv2 implementation
  (`resource_field.go`) has been removed. All schema attributes are preserved
  including computed attributes (`can_sort_by`, `is_queryable`, `is_identity`,
  `is_picklist`, `supported_operations`) and the `restore`/`WriteOnly` field.
  Verified by live acceptance test `TestAccWorkItemTrackingField_Basic`.

### Changed (Framework Migration)

- `betterado_group` resource: migrated to terraform-plugin-framework; schema unchanged (`scope`, `display_name`, `description`, `mail`, `members`, `origin_id` optional; `descriptor`, `domain`, `group_id`, `origin`, `principal_name`, `subject_kind`, `url` computed).
- `betterado_group_membership` resource: migrated to terraform-plugin-framework; schema unchanged (`group` required, `members` required set of strings, `mode` optional).
- `betterado_descriptor` data source: migrated to terraform-plugin-framework; schema unchanged (`storage_key` required; `descriptor`, `id` computed).
- `betterado_storage_key` data source: migrated to terraform-plugin-framework; schema unchanged (`descriptor` required; `storage_key`, `id` computed).
- `betterado_group` data source: migrated to terraform-plugin-framework; schema unchanged (`name` required, `project_id` optional; `descriptor`, `group_id`, `id`, `origin`, `origin_id` computed).
- `betterado_group_membership` data source: migrated to terraform-plugin-framework; schema unchanged (`group_descriptor` required; `members` list of string, `id` computed).
- `betterado_groups` data source: migrated to terraform-plugin-framework; schema unchanged (`project_id` optional; `groups` set with `id`, `descriptor`, `display_name`, `origin`, `origin_id`, `domain`, `mail_address`, `principal_name` computed).
- `betterado_user` data source: migrated to terraform-plugin-framework; schema unchanged (`descriptor` required; `display_name`, `domain`, `mail_address`, `origin`, `origin_id`, `principal_name`, `subject_kind` computed).
- `betterado_users` data source: migrated to terraform-plugin-framework; schema unchanged (`principal_name`, `origin`, `origin_id`, `subject_types` optional; `users` set computed).
- `betterado_service_principal` data source: migrated to terraform-plugin-framework; schema unchanged (`display_name` required; `descriptor`, `origin`, `origin_id` computed).
- `betterado_identity_group` data source: migrated to terraform-plugin-framework; schema unchanged (`name`, `project_id` required; `descriptor`, `id`, `subject_descriptor` computed).
- `betterado_identity_groups` data source: migrated to terraform-plugin-framework; schema unchanged (`project_id` optional; `groups` set with `id`, `name`, `descriptor`, `subject_descriptor` computed).
- `betterado_identity_user` data source: migrated to terraform-plugin-framework; schema unchanged (`name` required, `search_filter` optional; `descriptor`, `id`, `subject_descriptor` computed).

### FEATURES

- **`betterado_identity_group` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`name` required, `project_id` required; `descriptor`,
  `subject_descriptor` computed).
  Verified by live acceptance test `TestAccIdentityDataSources_Framework/IdentityGroup`.

- **`betterado_identity_groups` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`project_id` optional; `groups` set computed with `id`, `name`,
  `descriptor`, `subject_descriptor`).
  Verified by live acceptance test `TestAccIdentityDataSources_Framework/IdentityGroups`.

- **`betterado_identity_user` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`name` required; `search_filter` optional/computed defaulting to
  `General`; `descriptor`, `subject_descriptor` computed).
  Verified by live acceptance test `TestAccIdentityDataSources_Framework/IdentityUser`.

- **`betterado_user` data source migrated to terraform-plugin-framework.** The
  data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`descriptor` required; `display_name`, `domain`, `mail_address`,
  `origin`, `origin_id`, `principal_name`, `subject_kind` computed).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/User`.

- **`betterado_users` data source migrated to terraform-plugin-framework.** The
  data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`principal_name`, `origin`, `origin_id`, `subject_types` optional
  filters; `users` set computed with `id`, `descriptor`, `principal_name`, `origin`,
  `origin_id`, `display_name`, `mail_address`).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/Users`.

- **`betterado_groups` data source migrated to terraform-plugin-framework.** The
  data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`project_id` optional; `groups` set computed with `id`,
  `descriptor`, `display_name`, `origin`, `origin_id`, `domain`, `mail_address`,
  `principal_name`).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/Groups`.

- **`betterado_service_principal` data source migrated to terraform-plugin-framework.**
  The data source now uses the framework implementation served through the mux provider.
  Schema is unchanged (`display_name` required; `descriptor`, `origin_id`, `origin`
  computed).
  Verified by live acceptance test `TestAccGraphComplexDataSources_Framework/ServicePrincipal`.

### Changed

- Migrated `betterado_feed`, `betterado_feed_permission`, `betterado_feed_retention_policy`, and `data.betterado_feed` from terraform-plugin-sdk/v2 to terraform-plugin-framework (mux provider).

### FEATURES

- **`betterado_feed` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served
  through the mux provider. CRUD operations target the ADO Packaging Feeds API
  (`_apis/packaging/feeds`). Schema is unchanged (`name`, `project_id`, `id`,
  `features`). Soft-deleted feeds are treated as destroyed and re-created on
  next apply. Verified by live acceptance tests
  `TestAccFeedFramework_basic` and
  `TestAccFeedFramework_withProject`.

- **`betterado_feed_permission` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served
  through the mux provider. Manages a single permission entry per resource
  instance; `display_name`, `identity_id`, `identity_descriptor`, `role`,
  `feed_id`, and `project_id` are all exposed. Verified by live acceptance tests
  `TestAccFeedPermissionFramework_basic`.

- **`data.betterado_feed` migrated to terraform-plugin-framework.**
  The data source now uses the terraform-plugin-framework implementation served
  through the mux provider. Lookup by `name` (org-scoped) or `feed_id` (UUID,
  project-scoped) is supported; `name`, `feed_id`, `project_id`, and `id` are
  all exposed. Verified by live acceptance tests
  `TestAccFeedDataSourceFramework_byName` and
  `TestAccFeedDataSourceFramework_byId`.

- **`betterado_feed_retention_policy` migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served
  through the mux provider alongside the existing SDKv2 path. CRUD operations
  target the ADO Packaging Feeds retention-policy API
  (`_apis/packaging/feeds/{feedId}/retentionpolicies`). Schema is unchanged
  (`feed_id`, `project_id`, `count_limit`,
  `days_to_keep_recently_downloaded_packages`). Verified by live acceptance
  tests `TestAccFeedRetentionPolicyFramework_projectBasic` and
  `TestAccFeedRetentionPolicyFramework_update`.

### ENHANCEMENTS

- **Migrated `betterado_serviceendpoint_*` (24 resources + 8 data sources) from terraform-plugin-sdk/v2 to terraform-plugin-framework** via the mux provider.
  All service endpoint resources and data sources now use the framework implementation; SDKv2 registrations
  have been removed. The following types are included:
  - Resources: `betterado_serviceendpoint_generic`, `betterado_serviceendpoint_generic_v2`,
    `betterado_serviceendpoint_generic_git`, `betterado_serviceendpoint_azurerm`, `betterado_serviceendpoint_aws`,
    `betterado_serviceendpoint_azure_service_bus`, `betterado_serviceendpoint_gcp_terraform`,
    `betterado_serviceendpoint_dockerregistry`, `betterado_serviceendpoint_azurecr`,
    `betterado_serviceendpoint_github`, `betterado_serviceendpoint_github_enterprise`,
    `betterado_serviceendpoint_gitlab`, `betterado_serviceendpoint_bitbucket`,
    `betterado_serviceendpoint_jenkins`, `betterado_serviceendpoint_argocd`,
    `betterado_serviceendpoint_incomingwebhook`, `betterado_serviceendpoint_externaltfs`,
    `betterado_serviceendpoint_azuredevops`, `betterado_serviceendpoint_black_duck`,
    `betterado_serviceendpoint_checkmarx_one`, `betterado_serviceendpoint_checkmarx_sca`,
    `betterado_serviceendpoint_checkmarx_sast`, `betterado_serviceendpoint_artifactory`,
    `betterado_serviceendpoint_dynamics_lifecycle_services`
  - Data sources: `betterado_serviceendpoint_generic_v2`, `betterado_serviceendpoint_azurerm`,
    `betterado_serviceendpoint_dockerregistry`, `betterado_serviceendpoint_azurecr`,
    `betterado_serviceendpoint_github`, `betterado_serviceendpoint_bitbucket`,
    `betterado_serviceendpoint_npm`, `betterado_serviceendpoint_sonarcloud`

### FEATURES

- **`betterado_serviceendpoint_generic` resource migrated to terraform-plugin-framework.**
  Supports `url`, `username`, `password`, and optional `description` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_generic_v2` resource and data source migrated to terraform-plugin-framework.**
  Supports arbitrary endpoint types, authorization schemes, authorization parameters, and data parameters.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_generic_git` resource migrated to terraform-plugin-framework.**
  Supports `repository_url`, `username`, `password`, and `enable_pipelines_access` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azurerm` resource and data source migrated to terraform-plugin-framework.**
  Supports Service Principal (manual and automatic) and Managed Identity authentication modes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_aws` resource migrated to terraform-plugin-framework.**
  Supports `access_key_id`, `secret_access_key`, and optional `session_token` and `role_to_assume` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azure_service_bus` resource migrated to terraform-plugin-framework.**
  Supports `connection_string` for Service Bus endpoint authentication.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_gcp_terraform` resource migrated to terraform-plugin-framework.**
  Supports GCP service account JSON credentials for Terraform operations.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_dockerregistry` resource and data source migrated to terraform-plugin-framework.**
  Supports Docker Hub and custom registry types with username + password authentication.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azurecr` resource and data source migrated to terraform-plugin-framework.**
  Supports service principal and managed identity authentication for Azure Container Registry.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_github` resource and data source migrated to terraform-plugin-framework.**
  Supports PAT (`personal_access_token`) and OAuth (`oauth_configuration_id`) authentication schemes.
  Deregistered from the SDKv2 provider; served through the mux provider. Verified by live acceptance
  test `TestAccServiceEndpointGitHub_basic` (apply → read-back → idempotency re-plan → destroy).

- **`betterado_serviceendpoint_github_enterprise` resource migrated to terraform-plugin-framework.**
  Supports PAT and OAuth authentication; schema unchanged (`project_id`, `service_endpoint_name`,
  `github_enterprise_url`, `personal_access_token`, `oauth_configuration_id`, `description`).
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_gitlab` resource migrated to terraform-plugin-framework.**
  Username + password basic authentication. Deregistered from the SDKv2 provider; served through
  the mux provider.

- **`betterado_serviceendpoint_bitbucket` resource and data source migrated to terraform-plugin-framework.**
  Username + password basic authentication. Deregistered from the SDKv2 provider; served through
  the mux provider.

- **`betterado_serviceendpoint_jenkins` resource migrated to terraform-plugin-framework.**
  Supports username + password authentication with optional `accept_untrusted_certs` flag.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_argocd` resource migrated to terraform-plugin-framework.**
  Supports both token (`authentication_token`) and basic (`authentication_basic`) authentication modes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_incomingwebhook` resource migrated to terraform-plugin-framework.**
  Supports `webhook_name`, optional `secret`, and optional `http_header` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_externaltfs` resource migrated to terraform-plugin-framework.**
  Uses `auth_personal` block with `personal_access_token` for Token authentication.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_azuredevops` resource migrated to terraform-plugin-framework.**
  Supports `org_url`, `release_api_url`, and `personal_access_token` attributes.
  Deprecated: use `betterado_serviceendpoint_runpipeline` instead.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_black_duck` resource migrated to terraform-plugin-framework.**
  Supports `server_url` and `api_token` attributes for Black Duck security scanning.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_checkmarx_one` resource migrated to terraform-plugin-framework.**
  Supports `server_url`, `authentication_url`, `tenant`, `client_id`, and `client_secret` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_checkmarx_sca` resource migrated to terraform-plugin-framework.**
  Supports `server_url`, `access_control_url`, `tenant`, `username`, and `password` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_checkmarx_sast` resource migrated to terraform-plugin-framework.**
  Supports `server_url`, `username`, and `password` attributes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_artifactory` resource migrated to terraform-plugin-framework.**
  Supports both token (`authentication_token`) and basic (`authentication_basic`) authentication modes.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_dynamics_lifecycle_services` resource migrated to terraform-plugin-framework.**
  Uses `authorization_endpoint`, `lifecycle_services_api_endpoint`, `client_id`, `username`, and `password`
  attributes with `UsernamePassword` authentication scheme.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_npm` data source migrated to terraform-plugin-framework.**
  Reads an npm service endpoint by `project_id` + `service_endpoint_name`; returns connection details.
  Deregistered from the SDKv2 provider; served through the mux provider.

- **`betterado_serviceendpoint_sonarcloud` data source migrated to terraform-plugin-framework.**
  Reads a SonarCloud service endpoint by `project_id` + `service_endpoint_name`.
  Deregistered from the SDKv2 provider; served through the mux provider.
### FEATURES

- **`betterado_wiki` migrated to terraform-plugin-framework.** The resource now
  uses the terraform-plugin-framework implementation served through the mux
  provider. CRUD operations target the Azure DevOps Wiki API; the schema is
  unchanged (`project_id`, `name`, `type`, `repository_id`, `version`,
  `mapped_path`, `remote_url`, `url`). Project wikis and code wikis are both
  supported. Delete for project wikis now uses the `DeleteWiki` API directly
  (previously attempted to delete the underlying git repository, which was
  unreliable). Verified by live acceptance tests `TestAccWikiResource_projectWiki`
  and `TestAccWikiResource_codeWiki`.

- **`betterado_wiki_page` migrated to terraform-plugin-framework.** The resource
  now uses the terraform-plugin-framework implementation served through the mux
  provider. Schema is unchanged (`project_id`, `wiki_id`, `path`, `content`,
  `etag`). Concurrent page operations are serialised with a mutex to avoid
  ADO's "page already updated by another client" conflict. Verified by live
  acceptance tests `TestAccWikiPageResource_basic` and
  `TestAccWikiPageResource_update`.
### Changed

- Migrated `betterado_servicehook_storage_queue_pipelines` to terraform-plugin-framework (schema and behaviour unchanged).
- Migrated `betterado_servicehook_webhook_tfs` to terraform-plugin-framework (schema and behaviour unchanged).
### ENHANCEMENTS

- **`betterado_git_repository` resource migrated to terraform-plugin-framework.**
  The resource now uses the terraform-plugin-framework implementation served through
  the mux provider. Schema is unchanged (`project_id`, `name`, `default_branch`,
  `disabled`, `parent_repository_id`, `initialization`). Read-only attributes
  `is_fork`, `remote_url`, `size`, `ssh_url`, `url`, `web_url` remain available.
  Verified by live acceptance test `TestAccGitRepositoryFramework`.

- **`betterado_git_repository` data source migrated to terraform-plugin-framework.**
  Reads a single Git repository by `project_id` + `name`; exposes all repository
  attributes. Served through the mux provider. Verified by live acceptance test
  `TestAccDataGitRepositoryFramework`.

- **`betterado_git_repositories` data source migrated to terraform-plugin-framework.**
  Lists Git repositories in an Azure DevOps project; exposes a `repositories` list
  with full repository details per entry. Served through the mux provider.
  Verified by live acceptance test `TestAccDataGitRepositoriesFramework`.

- **`betterado_git_repository_branch` resource migrated to terraform-plugin-framework.**
  Manages a Git branch in an Azure DevOps repository. Schema is unchanged
  (`repository_id`, `name`, `ref_branch`, `is_default`). Served through the mux
  provider. Verified by live acceptance test `TestAccGitRepositoryBranchFramework`.

- **`betterado_git_repository_file` resource migrated to terraform-plugin-framework.**
  Manages a file in an Azure DevOps Git repository. Schema is unchanged
  (`repository_id`, `file`, `content`, `branch`, `commit_message`,
  `overwrite_on_create`). Served through the mux provider. Verified by live
  acceptance test `TestAccGitRepositoryFileFramework`.

- **`betterado_git_repository_file` data source migrated to terraform-plugin-framework.**
  Reads a file from an Azure DevOps Git repository by `repository_id`, `file`, and
  optional `branch`. Served through the mux provider. Verified by live acceptance
  test `TestAccDataGitRepositoryFileFramework`.
## [1.3.0] - 2026-07-01

### Added

- `betterado_feature_flag` resource and data source — manage ADO Feature Management API state at project or host scope.
### Changed

- `betterado_dashboard`: migrated to terraform-plugin-framework (parity with existing SDKv2 behaviour; no schema changes)
- `betterado_extension`: migrated to terraform-plugin-framework (parity with existing SDKv2 behaviour; no schema changes)

### Added

- `docs/dashboard-gap-matrix.md`: field-by-field coverage analysis of the ADO Dashboard API v7.1
- `docs/extension-gap-matrix.md`: field-by-field coverage analysis of the ADO Extension Management API v7.1

### FEATURES

- **`betterado_extension` migrated to terraform-plugin-framework.** The resource
  now uses the terraform-plugin-framework implementation served through the mux
  provider. Schema is unchanged (`extension_id`, `publisher_id`, `disabled`,
  `version`, `extension_name`, `publisher_name`, `scope`); ForceNew behaviour on
  `extension_id`/`publisher_id` is preserved. Verified by live acceptance tests
  `TestAccExtension_basic`, `TestAccExtension_complete`, `TestAccExtension_update`.

- **`betterado_dashboard` migrated to terraform-plugin-framework.** The resource
  now uses the terraform-plugin-framework implementation served through the mux
  provider. Schema is unchanged (`project_id`, `team_id`, `name`, `description`,
  `refresh_interval`, `owner_id`); supports both project-scoped and team-scoped
  dashboards. Live acceptance tests `TestAccDashboard_project_basic`,
  `TestAccDashboard_project_update`, `TestAccDashboard_team_basic`,
  `TestAccDashboard_team_update` verified against ADO with the betterado-standing-demo
  fixture project; live read-back evidence captured under `dashboard-acceptance-resource`
  label in `.forge/live-evidence/`.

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
  `agent_pool_name`, `agent_specification` (schema-present, not wired to API — see
  `docs/build-gap-matrix.md`), `job_authorization_scope`, `queue_status`, `skip_first_run`.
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
  **Deliberately NOT migrated this iteration** (documented in `docs/build-gap-matrix.md`):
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
  **Deliberately NOT migrated this iteration** (documented in `docs/build-gap-matrix.md`):
  `variable_groups`, `schedules`, `jobs`, `build_completion_trigger`.
  Verified by live acceptance test `TestAccBuildDefinition_Framework_DataSource`.


## [1.2.0] - 2026-07-01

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

- **Framework provider client wiring (completes WI-5).** `betterado_release_definition`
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
  `framework-migration-guard` skill (`forge/skills/framework-migration-guard/`)
  whose `check.sh` fails when any resource constructor is registered in neither
  provider — guarding future migration steps against dead code.
- The restored deprecated `environment_options` fields are superseded by their
  `deployment_input` equivalents; prefer the latter.
- Every `betterado_release_definition` change in this release is proven by a live
  `TF_ACC` acceptance test against a real Azure DevOps org (apply → API
  read-back → idempotency re-plan → destroy).

## 0.2.0

`betterado_release_definition` schema coverage push — full release-pipeline
surface against the ADO Release API, proven by live TF_ACC acceptance tests with
REST evidence capture.

FEATURES:

- **New Resource:** `betterado_release_folder` — organise release definitions
  into ADO release folders, with a live-acceptance test and a gap-matrix audit.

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
  re-plan → destroy), with the live REST evidence captured into the cycle demo.

## 0.1.0 (2026-06-14)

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

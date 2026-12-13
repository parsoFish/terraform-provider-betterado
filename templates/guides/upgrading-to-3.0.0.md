---
page_title: "Guide: Upgrading to 3.0.0 - betterado"
description: |-
  What is new in betterado 3.0.0 for each resource and data source: new types, new attributes and import formats, and bug fixes.
---

# betterado Provider: Upgrading to 3.0.0

This page is the per-type reference for the 3.0.0 release. What a person upgrading from 2.0.2 must read before applying (configuration that is now rejected, plans that differ, behaviour on apply, values in state) is in the [3.0.0 section of the changelog](https://github.com/parsoFish/terraform-provider-betterado/blob/main/CHANGELOG.md#300). Most of it is additive, but this page also records plan-time checks added to some types (for example `betterado_pipeline_approval`, `betterado_test_suite` and `betterado_test_variable`) that reject a configuration 2.0.2 accepted; read the entries for the resources you use. Each resource and data source has its own page with its arguments, attributes and an example.

## New resources and data sources

The provider goes from 141 resources and 60 data sources in 2.0.2 to 296 resources and 520 data sources. The types below are new in 3.0.0 and are listed by the first word of their name. Their arguments, attributes and import formats are on their generated pages; the ones with something to know beyond that are described in the next section.

### Resources

* advanced (3): `betterado_advanced_security_organization_enablement`, `betterado_advanced_security_project_enablement`, `betterado_advanced_security_repository_enablement`
* agent (2): `betterado_agent_pool_maintenance_definition`, `betterado_agent_pool_permissions`
* board (3): `betterado_board_card_settings`, `betterado_board_chart`, `betterado_board_options`
* build (3): `betterado_build_definition_template`, `betterado_build_retention_lease`, `betterado_build_retention_settings`
* collection (2): `betterado_collection_avatar`, `betterado_collection_properties`
* environment (3): `betterado_environment_permissions`, `betterado_environment_resource_virtual_machine`, `betterado_environment_virtual_machine_group`
* feed (7): `betterado_feed_cargo_package_version_yank`, `betterado_feed_global_permission`, `betterado_feed_npm_package_dist_tag`, `betterado_feed_package_upstreaming_behavior`, `betterado_feed_package_version_deprecation`, `betterado_feed_package_version_listing`, `betterado_feed_view`
* git (3): `betterado_git_pull_request_status`, `betterado_git_repository_limited_ref_criteria`, `betterado_git_repository_tag`
* notification (3): `betterado_notification_settings`, `betterado_notification_subscription_diagnostics`, `betterado_notification_subscription_user_settings`
* project (2): `betterado_project_avatar`, `betterado_project_properties`
* servicehook (27): `betterado_servicehook_appveyor_trigger_build`, `betterado_servicehook_azuqua_post_event_to_flo`, `betterado_servicehook_azure_app_service_deploy_web_app`, `betterado_servicehook_azure_service_bus_service_bus_notification_hub_send`, `betterado_servicehook_azure_service_bus_service_bus_queue_send`, `betterado_servicehook_datadog_post_event_in_datadog`, `betterado_servicehook_grafana_add_annotation`, `betterado_servicehook_jenkins_trigger_generic_build`, `betterado_servicehook_jenkins_trigger_git_build`, `betterado_servicehook_mobile_center_send_notification`, `betterado_servicehook_myget_publish_package`, `betterado_servicehook_myget_trigger_build`, `betterado_servicehook_office365_post_message_to_group`, `betterado_servicehook_slack_post_message_to_channel`, `betterado_servicehook_teams_post_message_to_team`, `betterado_servicehook_trello_create_card`, `betterado_servicehook_trello_create_list`, `betterado_servicehook_uservoice_send_linked_work_item_event`, `betterado_servicehook_vso_simulate_acr_push`, `betterado_servicehook_vso_simulate_build_completion`, `betterado_servicehook_vso_simulate_code_push`, `betterado_servicehook_vso_simulate_comment`, `betterado_servicehook_vso_simulate_docker_push`, `betterado_servicehook_vso_simulate_pull_request`, `betterado_servicehook_workplace_messaging_apps_http_request`, `betterado_servicehook_zapier_send_notification`, `betterado_servicehook_zendesk_create_private_comment`
* task (2): `betterado_task_definition`, `betterado_task_hub_license`
* team (3): `betterado_team_field_values`, `betterado_team_iteration`, `betterado_team_iteration_days_off`
* test (4): `betterado_test_extension_field`, `betterado_test_failure_type`, `betterado_test_point_tester`, `betterado_test_suite_entry_order`
* tfvc (2): `betterado_tfvc_branch`, `betterado_tfvc_file`
* workitem (2): `betterado_workitem_tag`, `betterado_workitem_template`
* workitemtrackingprocess (2): `betterado_workitemtrackingprocess_inherited_workitemtype`, `betterado_workitemtrackingprocess_workitemtype_behavior`
* other (21): `betterado_boards_github_connection_repos`, `betterado_branch_policy_copilot_code_review`, `betterado_dashboard_widget`, `betterado_delivery_plan`, `betterado_deployment_target`, `betterado_extension_data_document`, `betterado_graph_avatar`, `betterado_identity_scope`, `betterado_location_service_definition`, `betterado_profile_avatar`, `betterado_proxy`, `betterado_release_folder_permissions`, `betterado_reporting_chart_configuration`, `betterado_repository_policy_secrets_scanning`, `betterado_secure_file`, `betterado_security_acl`, `betterado_serviceendpoint_sonarcloud`, `betterado_tag_definition`, `betterado_taskboard_columns`, `betterado_variable_group_project_share`, `betterado_wiki_attachment`

### Data sources

* advanced (3): `betterado_advanced_security_organization_enablement`, `betterado_advanced_security_project_enablement`, `betterado_advanced_security_repository_enablement`
* agent (7): `betterado_agent`, `betterado_agent_cloud`, `betterado_agent_cloud_types`, `betterado_agent_clouds`, `betterado_agent_pool_maintenance_definition`, `betterado_agent_pool_maintenance_definitions`, `betterado_agent_queues`
* audit (2): `betterado_audit_stream`, `betterado_audit_streams`
* board (7): `betterado_board_card_rules`, `betterado_board_card_settings`, `betterado_board_chart`, `betterado_board_charts`, `betterado_board_column_suggested_values`, `betterado_board_columns`, `betterado_board_row_suggested_values`
* boards (3): `betterado_boards`, `betterado_boards_github_connection_repos`, `betterado_boards_github_connections`
* branch (4): `betterado_branch_policy_build_validation`, `betterado_branch_policy_comment_resolution`, `betterado_branch_policy_merge_types`, `betterado_branch_policy_work_item_linking`
* build (27): `betterado_build`, `betterado_build_artifacts`, `betterado_build_attachments`, `betterado_build_changes`, `betterado_build_definition_revisions`, `betterado_build_definition_template`, `betterado_build_definitions`, `betterado_build_folder`, `betterado_build_folder_permissions`, `betterado_build_folders`, `betterado_build_information_nodes`, `betterado_build_logs`, `betterado_build_option_definitions`, `betterado_build_pipeline_analysis`, `betterado_build_retention_lease`, `betterado_build_retention_settings`, `betterado_build_run_properties`, `betterado_build_run_tags`, `betterado_build_settings`, `betterado_build_source_branches`, `betterado_build_source_providers`, `betterado_build_source_pull_request`, `betterado_build_source_repositories`, `betterado_build_source_webhooks`, `betterado_build_tags`, `betterado_build_timeline`, `betterado_build_work_items`
* check (9): `betterado_check_approval`, `betterado_check_branch_control`, `betterado_check_business_hours`, `betterado_check_configuration`, `betterado_check_configurations`, `betterado_check_configurations_query`, `betterado_check_exclusive_lock`, `betterado_check_required_template`, `betterado_check_rest_api`
* dashboard (4): `betterado_dashboard`, `betterado_dashboard_widget`, `betterado_dashboard_widget_type`, `betterado_dashboard_widgets`
* delivery (2): `betterado_delivery_plan`, `betterado_delivery_plans`
* deployment (3): `betterado_deployment_group`, `betterado_deployment_groups`, `betterado_deployment_target`
* elastic (3): `betterado_elastic_nodes`, `betterado_elastic_pool`, `betterado_elastic_pools`
* environment (3): `betterado_environment_resource_kubernetes`, `betterado_environment_resource_virtual_machine`, `betterado_environment_virtual_machine_group`
* extension (8): `betterado_extension`, `betterado_extension_audit_log`, `betterado_extension_authorization`, `betterado_extension_data_collection`, `betterado_extension_data_document`, `betterado_extension_policy`, `betterado_extension_requests`, `betterado_extension_states`
* feature (2): `betterado_feature_availability_flag`, `betterado_feature_availability_flags`
* feed (16): `betterado_feed_global_permissions`, `betterado_feed_ids`, `betterado_feed_package`, `betterado_feed_package_upstreaming_behavior`, `betterado_feed_package_version`, `betterado_feed_package_version_provenance`, `betterado_feed_package_versions`, `betterado_feed_packages`, `betterado_feed_permissions`, `betterado_feed_pypi_package_version`, `betterado_feed_recycle_bin_packages`, `betterado_feed_retention_policy`, `betterado_feed_universal_package_metadata`, `betterado_feed_universal_package_version`, `betterado_feed_view`, `betterado_feed_views`
* file (2): `betterado_file_container_items`, `betterado_file_containers`
* git (22): `betterado_git_commit`, `betterado_git_commit_changes`, `betterado_git_commit_statuses`, `betterado_git_commits`, `betterado_git_deleted_repositories`, `betterado_git_merge_bases`, `betterado_git_permissions`, `betterado_git_pull_request_iterations`, `betterado_git_pull_request_reviewers`, `betterado_git_pull_request_statuses`, `betterado_git_pull_requests`, `betterado_git_pushes`, `betterado_git_repository_blob`, `betterado_git_repository_branch`, `betterado_git_repository_branches`, `betterado_git_repository_forks`, `betterado_git_repository_items`, `betterado_git_repository_limited_ref_criteria`, `betterado_git_repository_refs`, `betterado_git_repository_tag`, `betterado_git_repository_tree`, `betterado_git_templates`
* graph (2): `betterado_graph_avatar`, `betterado_graph_subjects`
* group (5): `betterado_group_entitlement`, `betterado_group_entitlement_members`, `betterado_group_entitlements`, `betterado_group_licensing_rule`, `betterado_group_licensing_rules`
* identity (6): `betterado_identity_group_members`, `betterado_identity_member_of`, `betterado_identity_scope`, `betterado_identity_scope_identities`, `betterado_identity_snapshot`, `betterado_identity_users`
* licensing (6): `betterado_licensing_account_assigned_extensions`, `betterado_licensing_account_entitlement`, `betterado_licensing_account_entitlements`, `betterado_licensing_account_usage`, `betterado_licensing_extension_status`, `betterado_licensing_user_extension_entitlements`
* notification (5): `betterado_notification_event_types`, `betterado_notification_settings`, `betterado_notification_subscriber`, `betterado_notification_subscription_diagnostics`, `betterado_notification_subscription_user_settings`
* oauth (5): `betterado_oauth_app_registration`, `betterado_oauth_app_registrations`, `betterado_oauth_authorizations`, `betterado_oauth_host_authorization`, `betterado_oauth_whitelist_entries`
* organization (3): `betterado_organization_policies`, `betterado_organization_policy`, `betterado_organization_policy_information`
* pipeline (7): `betterado_pipeline_authorization`, `betterado_pipeline_detected_build_frameworks`, `betterado_pipeline_repository_configurations`, `betterado_pipeline_run_artifact`, `betterado_pipeline_run_log`, `betterado_pipeline_run_logs`, `betterado_pipeline_runs`
* policy (3): `betterado_policy_configuration`, `betterado_policy_type`, `betterado_policy_types`
* project (9): `betterado_project_collection`, `betterado_project_collections`, `betterado_project_features`, `betterado_project_history`, `betterado_project_permissions`, `betterado_project_pipeline_settings`, `betterado_project_properties`, `betterado_project_settings`, `betterado_project_tags`
* release (26): `betterado_release`, `betterado_release_agent_artifacts`, `betterado_release_approval_history`, `betterado_release_approvals`, `betterado_release_artifact_types`, `betterado_release_changes`, `betterado_release_definition_environment_template`, `betterado_release_definition_environment_templates`, `betterado_release_definition_environments`, `betterado_release_definition_permissions`, `betterado_release_definition_source_branches`, `betterado_release_definition_tags`, `betterado_release_deployment_resource`, `betterado_release_deployments`, `betterado_release_environment`, `betterado_release_environment_tasks`, `betterado_release_folders`, `betterado_release_history`, `betterado_release_issues`, `betterado_release_manual_intervention`, `betterado_release_manual_interventions`, `betterado_release_organization_pipeline_settings`, `betterado_release_settings`, `betterado_release_tags`, `betterado_release_task_attachments`, `betterado_release_work_items`
* repository (7): `betterado_repository_policy_author_email_pattern`, `betterado_repository_policy_case_enforcement`, `betterado_repository_policy_file_path_pattern`, `betterado_repository_policy_max_file_size`, `betterado_repository_policy_max_path_length`, `betterado_repository_policy_reserved_names`, `betterado_repository_policy_secrets_scanning`
* resource (3): `betterado_resource_area`, `betterado_resource_limits`, `betterado_resource_usage`
* secure (2): `betterado_secure_file`, `betterado_secure_files`
* service (2): `betterado_service_principal_entitlement`, `betterado_service_principals`
* serviceendpoint (21): `betterado_serviceendpoint_artifactory`, `betterado_serviceendpoint_azure_service_bus`, `betterado_serviceendpoint_checkmarx_sca`, `betterado_serviceendpoint_dynamics_lifecycle_services`, `betterado_serviceendpoint_externaltfs`, `betterado_serviceendpoint_gcp_terraform`, `betterado_serviceendpoint_generic`, `betterado_serviceendpoint_generic_git`, `betterado_serviceendpoint_github_enterprise`, `betterado_serviceendpoint_kubernetes`, `betterado_serviceendpoint_maven`, `betterado_serviceendpoint_nexus`, `betterado_serviceendpoint_nuget`, `betterado_serviceendpoint_oauth_configurations`, `betterado_serviceendpoint_octopusdeploy`, `betterado_serviceendpoint_permissions`, `betterado_serviceendpoint_servicefabric`, `betterado_serviceendpoint_snyk`, `betterado_serviceendpoint_sonarqube`, `betterado_serviceendpoint_ssh`, `betterado_serviceendpoint_visualstudiomarketplace`
* servicehook (13): `betterado_servicehook_consumer`, `betterado_servicehook_consumer_action`, `betterado_servicehook_consumers`, `betterado_servicehook_event_type`, `betterado_servicehook_event_types`, `betterado_servicehook_notification`, `betterado_servicehook_notifications`, `betterado_servicehook_notifications_summary`, `betterado_servicehook_permissions`, `betterado_servicehook_publisher`, `betterado_servicehook_subscription`, `betterado_servicehook_subscription_diagnostics`, `betterado_servicehook_subscriptions`
* task (4): `betterado_task_definition`, `betterado_task_definitions`, `betterado_task_group_revisions`, `betterado_task_groups`
* team (8): `betterado_team_backlogs`, `betterado_team_field_values`, `betterado_team_iteration`, `betterado_team_iteration_days_off`, `betterado_team_iterations`, `betterado_team_member_capacity`, `betterado_team_members`, `betterado_team_settings`
* test (20): `betterado_test_case_suites`, `betterado_test_cases`, `betterado_test_configurations`, `betterado_test_failure_types`, `betterado_test_plans`, `betterado_test_plans_recycle_bin`, `betterado_test_points`, `betterado_test_resolution_states`, `betterado_test_results`, `betterado_test_run_log_attachments`, `betterado_test_runs`, `betterado_test_sessions`, `betterado_test_settings_list`, `betterado_test_sub_result_attachments`, `betterado_test_suite`, `betterado_test_suite_entries`, `betterado_test_suites`, `betterado_test_suites_recycle_bin`, `betterado_test_variable`, `betterado_test_variables`
* tfvc (6): `betterado_tfvc_branches`, `betterado_tfvc_changeset`, `betterado_tfvc_changesets`, `betterado_tfvc_item`, `betterado_tfvc_labels`, `betterado_tfvc_shelvesets`
* variable (2): `betterado_variable_group_permissions`, `betterado_variable_groups`
* wiki (3): `betterado_wiki`, `betterado_wiki_page`, `betterado_wiki_pages`
* workitem (12): `betterado_workitem_artifact_link_types`, `betterado_workitem_icons`, `betterado_workitem_recyclebin`, `betterado_workitem_relation_types`, `betterado_workitem_tag`, `betterado_workitem_tags`, `betterado_workitem_template`, `betterado_workitem_templates`, `betterado_workitem_type`, `betterado_workitem_type_colors_icons`, `betterado_workitem_type_states`, `betterado_workitem_types`
* workitemtracking (3): `betterado_workitemtracking_field`, `betterado_workitemtracking_field_allowed_values`, `betterado_workitemtracking_fields`
* workitemtrackingprocess (15): `betterado_workitemtrackingprocess_behavior`, `betterado_workitemtrackingprocess_field`, `betterado_workitemtrackingprocess_fields`, `betterado_workitemtrackingprocess_list`, `betterado_workitemtrackingprocess_lists`, `betterado_workitemtrackingprocess_process_field`, `betterado_workitemtrackingprocess_process_fields`, `betterado_workitemtrackingprocess_process_permissions`, `betterado_workitemtrackingprocess_rule`, `betterado_workitemtrackingprocess_rules`, `betterado_workitemtrackingprocess_state`, `betterado_workitemtrackingprocess_states`, `betterado_workitemtrackingprocess_system_controls`, `betterado_workitemtrackingprocess_workitemtype_behavior`, `betterado_workitemtrackingprocess_workitemtype_behaviors`
* other (33): `betterado_area_permissions`, `betterado_classification_nodes`, `betterado_collection_avatar`, `betterado_commerce_package`, `betterado_connected_services`, `betterado_dashboards`, `betterado_deleted_feeds`, `betterado_environments`, `betterado_feeds`, `betterado_hub_license`, `betterado_library_permissions`, `betterado_location_service_definitions`, `betterado_member_entitlements`, `betterado_membership_state`, `betterado_permissions_reports`, `betterado_pipelines`, `betterado_profile_avatar`, `betterado_projects_properties`, `betterado_proxies`, `betterado_releases`, `betterado_security_permission`, `betterado_securityrole_assignments`, `betterado_serviceendpoints`, `betterado_settings_entries`, `betterado_tag_definitions`, `betterado_tenant_policy`, `betterado_token_revocation_rules`, `betterado_user_entitlements`, `betterado_users_summary`, `betterado_wikis`, `betterado_workitemqueries`, `betterado_workitemquery_folder`, `betterado_workitems`

## New types with notes

* **New Data Source:** `betterado_policy_configurations` lists a project's policy configurations, optionally filtered by policy type or scope, including those created outside Terraform
* **New Resource:** `betterado_connected_service` manages a project's legacy connected service (Azure DevOps has no delete route: destroy removes it from state only, with a warning).
* **New Resource:** `betterado_workitemtrackingprocess_behavior` manages a custom backlog-level behavior of an inherited process (name, colour, parent behavior, reference name; import by `<process_id>/<reference_name>`).
* New data source `betterado_workitemtrackingprocess_behaviors` lists the behaviors of a process, system behaviors included, with `abstract`, `overridden`, `custom`, `icon` and `fields` from the process admin route.
* **New Data Source:** `betterado_workitemtrackingprocess_layout` reads the form layout (pages, sections, groups, controls, system controls, extensions) of a work item type, system types included
* **New Resource:** `betterado_git_pull_request` manages a pull request: source and target branch, title, description, draft state, status (active, abandoned, completed), auto-complete, completion options, labels; destroying it abandons the pull request; computed artifact_id, created_by, creation_date, closed_by, closed_date, commit_ids, has_multiple_merge_bases, last_merge_commit_id.
* **New Data Source:** `betterado_git_pull_request` reads a pull request by repository and ID, or by ID alone, with its labels, work items, properties, merge fields and reviewers.
* New resource `betterado_feed_package_version_promotion` promotes an npm, NuGet, Maven, PyPI or Universal package version into an Artifacts feed view; the service cannot remove a version from a view, so destroying the resource leaves the version in the view.
* **New Resource:** `betterado_area` manages an area (classification node): create, rename and move in place, delete (work items are reclassified to the root area), import by `<project_id>/<area path>`.
* **New Resource:** `betterado_iteration` manages an iteration (sprint path) with optional `start_date` and `finish_date`; rename and move keep the same node; import by `<project_id>/<path>`.
* New data source `betterado_workitem_type_fields` reads the fields of a work item type with required flag, help text, default value, allowed values and dependent fields.
* New data source `betterado_notification_event_type` reads one notification event type (category, publisher, roles, supported scopes, fields with their operators and values).
* **New Data Source:** `betterado_notification_subscription_templates` reads the subscription templates Azure DevOps defines: filter, event type, criteria and the embedded event type details.
* **New Data Source:** `betterado_notification_subscriptions` lists notification subscriptions by subscriber (`target_id`), ids, query flags, or `condition` blocks (event type, filter type, flags, scope, subscriber, subscription id), returning every subscription with its channel, filter, criteria and status
* **New Resource:** `betterado_notification_subscriber` manages the default notification delivery preference and preferred email address of a user or group; destroying it restores the settings found when Terraform first managed it.
* **New Data Source:** `betterado_extensions` lists the extensions installed in the organisation, with filters for disabled extensions, errors, installation issues and asset types
* **New Data Source:** `betterado_extension_scopes` reads the scopes (value, title, description) an extension requests, by extension id or by publisher, extension name and version
* New data source `betterado_feature` reads the definition of a contributed feature: name, description, default state, scopes, tags, order, rules, listeners and properties.
* New resource `betterado_feature_availability_flag` sets the explicit state (On, Off or Undefined) of a service feature flag, optionally for one user or also at application level; import by flag name.
* **New Data Source:** `betterado_feature_states` reads the effective state of several Feature Management features in one query (plain, default-scope and named-scope routes).
* New data source `betterado_features` lists the contributed feature definitions, optionally only those that target one contribution (`target_contribution_id`).
* **New Resource:** `betterado_servicehook_subscription` manages a service hooks subscription for any publisher, event type, consumer and consumer action, with `publisher_inputs`, `consumer_inputs`, write-only `sensitive_consumer_inputs`, `status` and `resource_version`; subscriptions of the `rm`, `azurecontainerregistry` and `dockerhub` publishers are served through the release host automatically.
* New resource `betterado_servicehook_subscription_diagnostics` manages the delivery tracing and evaluation tracing diagnostic settings of a service hook subscription (delivery results are reported read-only: the service rejects writes to them); destroying it switches both tracing settings off.
* New resource `betterado_serviceendpoint_share` shares an existing service connection into another project; destroying it removes the connection from that project only.
* New data source `betterado_serviceendpoint_types` lists the service connection types the organisation serves with their authentication schemes and inputs, filterable by type and scheme.
* **New Resource:** `betterado_git_pull_request_reviewer` manages a reviewer of a pull request: `is_required`, `is_flagged`, `has_declined`, with the read-only `vote`, `voted_for`, `display_name`, `descriptor` and `is_deleted_in_origin`.
* New resource `betterado_branch_policy_proof_of_presence` and data source of the same name manage and read the Proof Of Presence branch policy (needs an organization connected to an Entra tenant).
* **New Data Source:** `betterado_servicehook_publishers` lists the service hooks publishers with their event types and input descriptors, optionally filtered by `publisher_ids` and `publisher_inputs`
* **New Resource:** `betterado_servicehook_azure_service_bus_service_bus_topic_send` manages a service hooks subscription that sends a message to an Azure Service Bus topic, with typed `connection_string` (sensitive), `topic_name`, `bypass_serializer`, `resource_details_to_send`, `messages_to_send` and `detailed_messages_to_send`.
* **New Resource:** `betterado_servicehook_bamboo_queue_build` manages a service hooks subscription that queues a Bamboo plan build on `git.push`, `build.complete` or `tfvc.checkin`, with typed `server_base_url`, `username`, `password` (sensitive) and `plan_name`.
* **New Data Source:** `betterado_servicehook_consumer_actions` lists the actions of a service hooks consumer with their supported event types, resource versions and input descriptors.
* New resource `betterado_service_principal` adds a Microsoft Entra service principal to the organization (`origin_id`, optional `service_principal_id` and `member_of`), imports by descriptor and disables it on destroy.
* **New Resource:** `betterado_user` adds an existing Entra ID or Microsoft account identity to the organisation by `mail_address`, `principal_name` or `origin_id`, with `member_of` groups, an optional `user_id` storage key, `update_mapping` to map the user to another identity, and import by descriptor.
* New data source `betterado_graph_members` reads graph members (descriptor, display name, origin, origin id, subject kind, domain, mail address, principal name, legacy descriptor and, for Entra-backed members, directory alias, deleted-in-origin flag and meta type) by descriptor, or lists them by scope and subject type.
* **New Data Source:** `betterado_graph_subject` resolves a set of graph descriptors to their subjects (users, groups, scopes, system subjects) in one batch, exposing descriptor, display_name, origin, origin_id, subject_kind and legacy_descriptor.
* New resource `betterado_build_settings` manages the build retention settings of a project: the default and maximum retention policy day counts and minimums, and how long deleted builds are kept. Destroying it restores the previous values.
* **New Data Source:** `betterado_builds` lists a project's builds with filters (definitions, queues, build numbers, times, requester, reason, status, result, tags, branch, repository, top) and returns build number, status, result, source branch and version, queue, start and finish times, definition, requester, repository and tags.
* **New Data Source:** `betterado_identity` reads one identity by id, descriptor, subject descriptor or social descriptor, with membership (`query_membership`), a property filter and the full identity record (`custom_display_name`, `is_active`, `is_container`, `member_ids`, `member_of`, `members`, `meta_type_id`, `properties`, `resource_version` and more).
* **New Resource:** `betterado_identity` manages the custom display name and properties of an existing identity, through the single or the batch (`allow_metadata_update`) identity update; destroying it clears them; import by identity id.
* **New Data Source:** `betterado_identities` looks up identities by identity id, descriptor, subject descriptor or social descriptor (Identity batch API), with optional `property_names`, `query_membership` and `include_restricted_visibility`.
* **New Resource:** `betterado_identity_service` creates a framework identity (service, aggregate or imported identity). The service offers no delete route: destroying the resource removes it from state only and the identity stays in the organization.
* **New Resource:** `betterado_identity_claims` creates or binds an organization identity from a claims source identity (destroy removes it from state only; the API has no delete)
* **New Data Source:** `betterado_pipeline_approval` reads one pipeline approval by project and ID, with its steps, history, permissions and the pipeline run it belongs to.
* New data source `betterado_user_entitlement` reads a user entitlement by id, principal name or descriptor: licence, dates, identity fields, group assignments, project entitlements and the licensing account entitlement.
* New data source `betterado_commerce_offer_meters` reads the quantities and state of the named Commerce meters (`resource_names`, required, at least one); for every meter of the organisation use `betterado_commerce_package` (`offer_meters`).
* **New Data Source:** `betterado_dashboard_widget_types` lists the dashboard widget catalogue (allowed sizes, scopes, tags, configuration and lightbox options) for a scope and optional project.
* New resource `betterado_dashboard_group` sets the name and position of the dashboards in a team's dashboard group, and exposes the team's dashboard permission (read-only: the service does not accept a change to it).
* New data source `betterado_dashboard_group` reads a team's dashboard group: its dashboards with name, position, description and refresh interval, and the team's dashboard permission.
* New data source `betterado_test_configuration` reads a test configuration by `configuration_id` or by `name` (for example the project's default "Windows 10" configuration).
* New resource `betterado_test_suite_test_case`: puts a test case in a test suite with the test configurations it is assigned (`point_assignment_configuration_ids`); import by `<project id>/<plan id>/<suite id>/<test case id>`.
* **New Resource:** `betterado_agent` registers and manages an agent in an agent pool: enabled, max_parallelism, version, os_description, user and system capabilities, the RSA public key, with the service-reported authorization, status, timestamps, pending update and properties as computed attributes; import by `<pool_id>/<agent_id>`.
* **New Resource:** `betterado_agent_cloud` manages an Azure DevOps agent cloud (name, type, endpoints, acquisition timeout, max parallelism, shared secret); import by agent_cloud_id or UUID
* **New Data Source:** `betterado_agent_packages` lists the downloadable pipeline agent packages (version, platform, download URL, hash, file name, info URL, creation time), optionally for one platform or one exact version.
* **New Data Source:** `betterado_deployment_targets` lists the deployment targets of a deployment group, with filters `tags`, `name`, `partial_name_match`, `agent_status`, `agent_job_result`, `enabled`, `expand` and `property_filters`
* **New Data Source:** `betterado_agents` lists the agents of an agent pool, with filters `agent_name`, `demands`, `include_capabilities`, `include_assigned_request`, `include_last_completed_request` and `property_filters`.
* New resource `betterado_secure_file_permissions` manages the ACL permissions of a principal on a secure file; values written with capital letters (`Allow`) keep their spelling and do not plan a change on every run.
* **New Resource:** `betterado_task_group_permissions` manages the permissions of a principal on a task group; values written with capital letters (`Allow`) keep their spelling and do not plan a change on every run
* **New Data Source:** `betterado_connection_data` reads the organization connection data (instance and deployment ids, deployment type, authenticated and authorized identity, location service access mappings, last user access) with optional `connect_options` and `last_change_id64` inputs.
* New resource `betterado_profile` manages settings of the signed-in identity's Azure DevOps profile (display name, e-mail address, country, contact preference, language, phone number, profile state); import with `me` or the profile GUID. Destroying it stops managing the profile and does not revert it.
* **New Data Source:** `betterado_organization` reads the account-level organization record (Organizations/Me): id, name, type, status, preferred_region, preferred_geography, collections, date_created, last_updated, properties.
* **New Resource:** `betterado_organization` adopts the account-level organization record (importable by id); it never creates, renames or deletes an organization and destroying it only removes it from state.
* New data source `betterado_resource_areas` lists the resource areas of the Azure DevOps location service (id, name, location_url), from the organisation host or another service host (`host`), with the `organization_name`, `enterprise_name` and `host_id` filters.
* **New Resource:** `betterado_organization_properties` manages custom properties of the Azure DevOps organization (scope `collection`) or of the parent organization record (scope `organization`), read back by name, with import by `<record id>/<name>,...`
* **New Data Source:** `betterado_personal_access_tokens` lists the metadata (name, scope, validity, expiry) of the personal access tokens or SSH keys of a user, never a token value.
* **New Resource:** `betterado_settings_entry` manages one entry of the organisation's settings store (organisation-wide or in a project scope) as a JSON value at a slash-separated key, with import by `<user_scope>/<scope_name>/<scope_value>/<key>`.
* **New Data Source:** `betterado_security_access_control_lists` lists the access control lists of a security namespace (token, inherit_permissions, and per-identity allow/deny/effective/inherited bit masks), with optional token, descriptors, include_extended_info and recurse arguments.
* **New Data Source:** `betterado_tagging_permissions` reads the explicit, effective and inherited tagging permissions a principal holds on a project (or the organisation root).
* New resource `betterado_tfvc_permissions` manages the permissions of a principal on a path of a project's TFVC repository (VersionControlItems namespace), with import; values written with capital letters (`Allow`) keep their spelling and do not plan a change on every run.
* **New Data Source:** `betterado_team_backlog` reads one backlog level of a team (id, name, rank, type, color, is_hidden, work_item_count_limit, default_work_item_type, work_item_types, add_panel_fields, column_fields).
* **New Data Source:** `betterado_work_process_configuration` reads a project's process configuration (bug, requirement, task and portfolio backlog categories with their work item types, and the type fields such as Effort, Order, RemainingWork and Team).
* New data source `betterado_board` reads one Kanban board of a team by id or name, exposing revision, can_edit, is_valid, allowed_mappings, field reference names, columns and rows.
* **New Resource:** `betterado_board_card_rules` sets the card styling rules (`fill`) and tag colour rules (`tagStyle`) of a team's Kanban board, with import by `project_id/team_id/board`
* **New Resource:** `betterado_team_member_capacity` manages one team member's capacity (activities with hours per day, and days off) in one iteration of a team; destroying it resets the capacity.
* New resource `betterado_team_settings` manages a team's backlog iteration, default iteration (id or macro), bugs behaviour, working days and backlog level visibilities; destroying it restores the settings the team had when the resource first managed them.
* **New Data Source:** `betterado_team_backlog_configuration` reads the effective backlog configuration of a team (backlog levels, mapped work item states, bugs behavior, hidden backlogs and backlog field mapping).
* **New Data Source:** `betterado_taskboard_columns` reads the taskboard columns of a team, with their work item type state mappings, `is_customized`, `is_valid` and `validation_message`
* New resource `betterado_board_columns` manages the columns of a team's board (type, work-in-progress limit, split, definition of done and state mappings per column).
* **New Data Source:** `betterado_iteration_capacities` reads the capacity of one iteration rolled up across every team that uses it (total capacity per day, total days off and each team's share).
* **New Resource:** `betterado_team_iteration_capacity` writes the whole capacity of one iteration of a team in one authoritative replace (every member's activities with hours per day, and days off); destroying it resets every member. Do not combine it with `betterado_team_member_capacity` on the same iteration.
* **New Data Source:** `betterado_team_iteration_capacity` reads the capacity of every member of a team in one iteration with the totals the service computes (total capacity per day, total days off).
* **New Resource:** `betterado_taskboard_card_settings` sets the fields shown on a team's taskboard cards (write-only: the service offers no read, so there is no drift detection or import).
* **New Resource:** `betterado_taskboard_card_rules` sets the card styling and tag colour rules of a team's taskboard (write-only: the service offers no read, so there is no drift detection or import).
* **New Resource:** `betterado_release_definition_environment_template` manages a reusable release stage template; the release service cannot change a template in place, so changing any argument replaces it
* **New Resource:** `betterado_release_settings` manages retain_build of the default release retention policy of a project (the one release retention or compliance setting the service lets a project change); the other values are exposed read-only
* **New Resource:** `betterado_release_organization_pipeline_settings` (organization-wide release pipeline settings: `org_enforce_job_auth_scope`, computed `has_manage_pipeline_policies_permission`)

## Other features

* `betterado_wiki_page` supports import using `<project_id>/<wiki_id>/<page_id>`
* `betterado_project` accepts `abbreviation` and exports `state`, `revision`, `last_update_time`, `default_team_id`, `default_team_name`, `web_url` and `default_team_image_url`.
* `data.betterado_project` exports `abbreviation`, `state`, `revision`, `last_update_time`, `default_team_id`, `default_team_name`, `web_url` and `default_team_image_url`.
* `betterado_securityrole_assignment` can now be imported using `<scope>/<resource_id>/<identity_id>`.
* `betterado_build_definition` gains the `build_completion_trigger` block (`definition_id`, `requires_successful_build`, `branch_filter`) and the `gated_check_in_trigger` block (`path_filter`, `run_continuous_integration`, `use_workspace_mappings`) for TFVC repositories; `repository.repo_type` accepts `TfsVersionControl`.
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
* Add the `betterado_branch_policy_auto_reviewers` data source, which reads one Required reviewers policy configuration by project and ID.
* `betterado_workitemtrackingprocess_page` accepts `is_contribution` and `contribution` for extension-contributed pages.
* `betterado_git_repository_file` resource: new `content_base64` (binary files) and `content_template` (create from a gitignore/readme server template); `content` is now optional (exactly one of the three).
* `betterado_git_repository_file` data source: new `commit_id` input to read a file at a commit; `commit_id` is also the resolved commit when branch or tag is used.
* `betterado_git_repository_branch` gains `is_locked` (lock or unlock a branch in place; a locked branch is unlocked before it is deleted) and the computed `locked_by`, `creator`, `statuses`, `last_commit_comment`, `last_commit_author` and `last_commit_committer`.
* New data sources `betterado_feed_npm_package_version`, `betterado_feed_nuget_package_version` and `betterado_feed_maven_package_version` reading protocol-specific package version state (deprecation, listing, deletion dates, upstream source chain).
* New data sources `betterado_feed_recycle_bin_package`, `betterado_feed_recycle_bin_package_version` and `betterado_feed_recycle_bin_package_versions` read deleted packages and versions from a feed's recycle bin, including their scheduled permanent deletion date.
* data source betterado_workitem reads an existing work item by id.
* betterado_workitem gains assigned_to, a relation set (related, child, successor, hyperlink and artifact links), an attachment set (file uploads), destroy_on_delete, bypass_rules and suppress_notifications.
* **New Data Source**: `betterado_workitemquery` reads a work item query by id or path.
* New data sources `betterado_workitem_type_categories` and `betterado_workitem_type_category` read the work item type categories of a project.
* `betterado_notification_subscription` can be imported by subscription id.
* resource betterado_feature_flag can now manage a feature at the organization scope: omit scope_name and scope_value.
* data source betterado_feature_flag can now read a feature's organization-wide state: omit scope_name and scope_value.
* resource betterado_feature_flag supports import, by <feature_id>/project/<project_id> or <feature_id> for the organization scope, and exposes a computed id.
* `betterado_servicehook_webhook_tfs`: new `business_justification` argument and computed `action_description`, `event_description`, `created_date` and `created_by` attributes.
* `betterado_servicehook_webhook_tfs`: new `status` argument (`enabled` or `disabledByUser`; a subscription the service put on probation or disabled shows as a change back to the configured value), new `team_id` and `subscriber_id` arguments, and new computed `tfs_subscription_id`, `modified_date`, `modified_by`, `subscriber`, `probation_retries` and `last_probation_retry_date` attributes.
* `betterado_servicehook_storage_queue_pipelines` supports the `job_state_changed_event`, `approval_pending_event`, `approval_completed_event` and `check_updated_event` blocks.
* resource/betterado_serviceendpoint_azurerm: support `terraform import` by `<project_id>/<service_endpoint_id>`.
* resource/betterado_serviceendpoint_azurerm: add the `PublishProfile` authentication scheme with `publish_profile` and `resource_id`.
* resource/betterado_serviceendpoint_azurerm: add the Azure Machine Learning workspace scope (`azurerm_ml_workspace_name`, `azurerm_ml_workspace_location`).
* `betterado_serviceendpoint_generic_v2` supports `terraform import` (`<project id or name>/<service endpoint id>`).
* `betterado_serviceendpoint_generic_v2` adds `shared_project_ids` to share the service connection with other projects.
* `betterado_serviceendpoint_kubernetes` supports `terraform import` (`<project id or name>/<service endpoint id>`); secrets are not returned by the API.
* betterado_serviceendpoint_bitbucket supports the Token scheme (`email` and write-only `api_token`) and the OAuth2 scheme (`oauth_configuration_id`).
* betterado_serviceendpoint_bitbucket can be imported by `<project id or name>/<service endpoint id>`.
* `betterado_serviceendpoint_github` can be imported with `terraform import betterado_serviceendpoint_github.<name> <project id or name>/<endpoint id>`.
* betterado_serviceendpoint_servicefabric supports terraform import (<project id or name>/<service endpoint id>); certificates and passwords are write-only and are not read back.
* Added the betterado_serviceendpoint_npm resource (it was lost in the framework port): url plus an access_token, or a username and password, with import.
* `betterado_serviceendpoint_argocd` and `betterado_serviceendpoint_aws` data sources, reading an endpoint by `service_endpoint_id` or `service_endpoint_name`.
* `betterado_serviceendpoint_argocd` and `betterado_serviceendpoint_aws` can be imported with `<project id or name>/<service endpoint id>`.
* New data sources betterado_serviceendpoint_jfrog_artifactory_v2 and betterado_serviceendpoint_jfrog_distribution_v2 read an existing JFrog service connection by ID or name.
* new data sources betterado_serviceendpoint_jfrog_platform_v2 and betterado_serviceendpoint_jfrog_xray_v2 read an existing JFrog Platform or Xray service connection by id or name.
* New data sources `betterado_serviceendpoint_openshift` and `betterado_serviceendpoint_runpipeline` read an existing endpoint by ID or name.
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
* New data sources `betterado_policy_configuration_revision` and `betterado_policy_configuration_revisions` read one revision, or the revision history, of a policy configuration.
* betterado_workitemtrackingprocess_group: new optional `contribution`, `is_contribution` and `height` arguments for extension (contribution) groups, and computed `inherited` and `overridden` attributes.
* resource/betterado_group_membership: support import by group descriptor.
* New resource and data source `betterado_check_azure_function`: the Invoke Azure Function check.
* New resource and data source `betterado_check_azure_monitor`: the Query Azure Monitor alerts check.
* New resource and data source `betterado_check_evaluate_artifact`: the Evaluate artifact check (Rego policy over container image artifacts).
* New resource and data source `betterado_pipeline_permissions`: the authoritative set of pipelines authorised to use a resource (all pipelines flag plus pipeline ids). A plan that would remove authorisation warns, naming the pipeline ids that lose it, including when ids are not yet known and on a replace. Do not manage the same resource with this and with `betterado_pipeline_authorization`.
* `betterado_pipeline`: import by `<project_id>/<pipeline_id>`.
* `betterado_pipeline`: new `repo_type`, `repo_name` and `repo_service_connection_id` arguments (GitHub, GitHub Enterprise and Bitbucket repositories) and a computed `web_url`.
* `betterado_pipeline` data source: look a pipeline up by `name` (and `folder`), read a past revision with `pipeline_version`, and read `configuration_path`, `repository_id`, `repository_type` and `web_url`.
* betterado_service_principal_entitlement gains project_entitlements (project_id, group_type, team_ids, with read-only project_name, group_display_name, team_names, assignment_source, project_permission_inherited) and msdn_license_type.
* `betterado_test_plan` can be imported with `<project_id>/<plan_id>`.
* `betterado_test_suite` can be imported by `<project_id>/<plan_id>/<suite_id>`.
* betterado_test_variable: supports import by <project_id>/<variable_id>.
* New resource and data source `betterado_test_result_retention_settings`: a project's automated and manual test result retention; destroying the resource restores the settings the project had.
* New resource and data source `betterado_test_flaky_settings`: a project's flaky test detection and reporting settings; destroying the resource restores the settings the project had.
* New resource and data source `betterado_test_settings`: test settings definitions (.testsettings content) of a project; the service cannot update them, so any change replaces the resource, and it cannot delete a private one.
* New data sources `betterado_test_run_attachments` and `betterado_test_result_attachments` list the attachment metadata of a test run or test result.
* betterado_task_group can be imported by <project id or name>/<task group id>.
* betterado_task_group gains comment (revision comment), delete_comment (audit comment sent on delete) and input[].validation { expression, message }.
* betterado_task_group and its data source expose created_by, created_on, modified_by, modified_on, deleted, deprecated, disabled, contents_uploaded, contribution_identifier, contribution_version, help_markdown, help_url, host_type, minimum_agent_version, and agent_execution, execution, demands, groups, data_source_bindings as JSON documents; the data source also exposes comment.
* betterado_task_group parent_definition_id creates a task group as a draft of another one.
* betterado_task_group preview and disable_prior_versions: set preview to false to publish a preview version of a task group.
* the betterado_task_group data source finds a task group by name as an alternative to its id.
* **New Data Source**: `betterado_audit_actions` lists the actions the organisation's audit log records, optionally narrowed to one area.
* `data.betterado_security_namespaces` accepts `local_only` to list only the organization's local security namespaces.
* `betterado_security_permissions` can now be imported using `<namespace_id>/<token>/<principal>`; every permission the principal has allowed or denied on the token is adopted.
* `betterado_serviceendpoint_permissions` can be imported with `<acl token>/<principal descriptor>`.
* `betterado_area_permissions` can be imported with `<project id>/<principal>` or `<project id>/<area path>/<principal>`.
* Added the `betterado_build_definition_permissions` data source, reading a principal's explicit, inherited and effective permissions on a build definition.
* `betterado_build_definition_permissions` can now be imported (`<acl token>/<principal descriptor>`).
* `betterado_build_folder_permissions` can be imported (`<acl token>/<principal descriptor>`), adopting every permission the ACE sets.
* **New Data Source** `betterado_iteration_permissions`: reads the explicit, inherited and effective permissions of a principal on an iteration.
* `betterado_iteration_permissions` supports `terraform import` by `<project id>[/<iteration path>]/<principal descriptor>`.
* `betterado_release_definition_permissions` can be imported with `<project id>[/<release definition id>]/<principal descriptor>`.
* `betterado_tagging_permissions` can be imported with `<token>/<principal descriptor>` (for example `/<project id>/<descriptor>`).
* **New Data Source**: `betterado_workitemquery_permissions` reads a principal's explicit, inherited and effective permissions on a work item query folder or the query root.
* `betterado_workitemquery_permissions` supports `terraform import` (`<project id>[/<path>]/<principal>` or the resource ID).
* `betterado_library_permissions` can be imported with `Library/<project id>/<principal descriptor>`.
* `betterado_delivery_plan` gains `tag_style_settings` (tag colour rules: `name`, `is_enabled`, `settings`) and, on the data source, the same attribute.
* Add the `betterado_board_rows` resource and data source to manage and read the swimlanes (rows) of a team's board.
* Wire the Azure DevOps work SDK client into the provider's aggregated client.
* betterado_release_definition: new triggers[].package_trigger block (alias) for package feed release triggers.
* betterado_release_definition: new triggers[].cd_artifact_trigger[].trigger_conditions for tag filters and flags that differ per branch (mutually exclusive with branch_filters, tag_filter, use_build_definition_branch and create_release_on_build_tagging).
* betterado_release_definition: new attributes comment, is_disabled, force_delete and properties.
* betterado_release_definition: new computed attributes created_by, created_on, modified_by, modified_on, is_deleted, last_release_id, source and stages[].badge_url.
* betterado_release_definition: workflow tasks and gate tasks gain ref_name, environment and override_inputs; gate tasks also gain continue_on_error and a computed check_config.
* betterado_release_definition stages[].process_parameters[].data_source_binding manages the data source bindings of a stage's process parameters (data_source_name, endpoint_id, endpoint_url, headers, parameters and the callback and initial context templates).
* betterado_release_definition: stages[].process_parameters[].source_definition[] (auth_key, endpoint, key_selector, selector, target) manages the source definitions of a stage's process parameters.

## New attributes, import formats and other enhancements

* resource `betterado_wiki`: new computed attributes `is_disabled` and `properties`, and `versions` (optional, computed) to publish several branches of a code wiki; a changed `version` is now sent on update
* resource `betterado_wiki`: import also accepts `<project>/<wiki name>`; `project_id`, `repository_id` and `name` are validated at plan time; a codeWiki must set `repository_id`, `mapped_path` and `version` (or `versions`) and a projectWiki may not
* `betterado_wiki_page` gains `order` to position a page among its siblings and `comment` to set the commit message of each page operation
* `betterado_wiki_page` gains the computed attributes `git_item_path`, `is_parent_page`, `is_non_conformant` and `remote_url`
* `betterado_project` has a `timeouts` block (`create`, `read`, `update`, `delete`).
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
* data source `betterado_release_definitions` lists revision, description, release_name_format, created_by, created_on, modified_by, modified_on, is_deleted, is_disabled, source, tags, last_release_id, environments, artifacts, triggers and variables for each definition.
* data source `betterado_release_definitions` accepts top, continuation_token (with the computed next_continuation_token), query_order, expand, artifact_type, artifact_source_id, is_exact_name_match, tag_filter, property_filters, definition_id_filter, is_deleted and search_text_contains_folder_name.
* betterado_release_folder resource and data source expose the computed created_by, created_on, last_changed_by and last_changed_date.
* `betterado_release_definition_history` exposes `api_version`, `changed_by_id` and `changed_by_unique_name` on each revision.
* `betterado_release_definition_revision` now exposes the revision's name, path, description, release name format, source, created/modified metadata, tags, variable groups, stages, artifacts, variables and triggers as typed attributes next to `json_content`.
* `terraform import` of a `betterado_*_permissions` resource reads through the same settle as refresh, so it no longer adopts a lagging effective-permissions result.
* `betterado_organization_properties` settles on two agreeing reads on apply, refresh and destroy, so a refresh straight after an apply plans no change that was already made.
* The `azurecr`, `azurerm`, `bitbucket`, `dockerregistry` and `sonarcloud` service endpoint data sources have a read-only `authorization` attribute that holds the scheme only, never credentials.
* `betterado_serviceendpoint_runpipeline` reads the organisation from the legacy `https://<org>.visualstudio.com` address as well. `https://<org>.visualstudio.com` now works wherever the service accepts it, on the vssps, vsrm, vsaex and other service hosts.
* `betterado_pipeline_authorization`: the documented import id is one the provider accepts; the page shows the accepted forms.
* Every resource and data source page has an example, and every example is validated on its own in CI.
* The pages of `betterado_extension`, `betterado_pipeline_authorization` and `betterado_serviceendpoint_runpipeline` show the `moved` block that carries state from the removed type they replace.

## Bug fixes

* resource `betterado_git_repository`: a repository with an `initialization` block and no `parent_repository_id` is no longer rejected at plan time ("must be configured together"); only the reverse is required
* resource `betterado_wiki`: rename and version changes wait until the API serves them, so the state read back after update is no longer stale
* `betterado_wiki_page` now moves a page in place (keeping its id) when `path` changes, instead of failing the update
* `betterado_wiki_page` reads, edits and deletes a page by path on the branch given in `version`, and replaces the page when `version` changes
* `betterado_wiki_page` decides a page is gone from the HTTP status, not from the error text, and refreshes `path` when the page was moved outside Terraform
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
* `betterado_team`, `betterado_team_members`, `betterado_team_administrators` and `betterado_project_tags` reject a null element (an unset variable) in `members`, `administrators` and `tags` at plan time; it made the whole set read as empty, which could remove every member, administrator or tag.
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
* `betterado_project_tags` manages the whole set of tags: creating it on a project that has tags the configuration does not name fails with their names and writes nothing. Name them in `tags`, or import the resource by project id so that the plan shows their removal.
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
* `betterado_feed` waits after an update or a restore, up to a minute, until reads show what was written, so the next plan no longer shows the change again; if the service is still behind it warns, and state holds what the service accepted.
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
* betterado_release_definition: definition tags are written and read through the release definition tag route; the service ignores tags sent with the definition, so they were never stored and out-of-band changes were never detected.
* betterado_release_definition: a definition deleted outside Terraform is removed from state on refresh instead of failing the run.
* betterado_release_definition: stages[].environment_options.publish_deployment_status_to_devops_project_settings is deprecated and rejects true: the service has no such option, so true never took effect.
* betterado_release_definition parallel_execution type documents none instead of noPar; the service turns noPar into none, so noPar could never read back.
* data source `betterado_release_definitions` no longer drops release definitions beyond the first page the service returns.
* betterado_release_folder reads the folder at its exact path (a parent path no longer returns a child folder first); only a missing folder removes it from state, other read errors are reported; a folder already deleted no longer fails destroy.
* the betterado_release_folder data source returns the folder at the exact requested path.

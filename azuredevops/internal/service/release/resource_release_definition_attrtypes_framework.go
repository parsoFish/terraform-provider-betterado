package release

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// -------------------------------------------------------------------------
// attr.Type helpers
// -------------------------------------------------------------------------

var conditionAttrTypes = map[string]attr.Type{
	"condition_type": types.StringType,
	"name":           types.StringType,
	"value":          types.StringType,
	"result":         types.BoolType,
}

var environmentOptionsAttrTypes = map[string]attr.Type{
	"email_notification_type":                              types.StringType,
	"email_recipients":                                     types.StringType,
	"skip_artifacts_download":                              types.BoolType,
	"timeout_in_minutes":                                   types.Int64Type,
	"enable_access_token":                                  types.BoolType,
	"publish_deployment_status":                            types.BoolType,
	"badge_enabled":                                        types.BoolType,
	"auto_link_workitems":                                  types.BoolType,
	"pull_request_deployment_enabled":                      types.BoolType,
	"publish_deployment_status_to_devops_project_settings": types.BoolType,
}

var retentionPolicyAttrTypes = map[string]attr.Type{
	"days_to_keep":     types.Int64Type,
	"releases_to_keep": types.Int64Type,
	"retain_build":     types.BoolType,
}

var approverAttrTypes = map[string]attr.Type{
	"id":                 types.StringType,
	"is_automated":       types.BoolType,
	"is_notification_on": types.BoolType,
	"rank":               types.Int64Type,
	"display_name":       types.StringType,
	"unique_name":        types.StringType,
	"step_id":            types.Int64Type,
}

var approvalOptionsAttrTypes = map[string]attr.Type{
	"required_approver_count":         types.Int64Type,
	"release_creator_can_be_approver": types.BoolType,
	"enforce_identity_revalidation":   types.BoolType,
	"timeout_in_minutes":              types.Int64Type,
	"execution_order":                 types.StringType,
	"auto_triggered_and_previous_environment_approved_can_be_skipped": types.BoolType,
}

var approvalAttrTypes = map[string]attr.Type{
	"approver":         types.ListType{ElemType: types.ObjectType{AttrTypes: approverAttrTypes}},
	"approval_options": types.ListType{ElemType: types.ObjectType{AttrTypes: approvalOptionsAttrTypes}},
}

var gatesOptionsAttrTypes = map[string]attr.Type{
	"is_enabled":               types.BoolType,
	"timeout":                  types.Int64Type,
	"sampling_interval":        types.Int64Type,
	"stabilization_time":       types.Int64Type,
	"minimum_success_duration": types.Int64Type,
}

// Deploy-phase attr type maps.
var parallelExecutionAttrTypes = map[string]attr.Type{
	"type":                 types.StringType,
	"max_number_of_agents": types.Int64Type,
	"multipliers":          types.ListType{ElemType: types.StringType},
	"continue_on_error":    types.BoolType,
}

var deploymentInputAttrTypes = map[string]attr.Type{
	"queue_id":                      types.Int64Type,
	"condition":                     types.StringType,
	"timeout_in_minutes":            types.Int64Type,
	"job_cancel_timeout_in_minutes": types.Int64Type,
	"skip_artifacts_download":       types.BoolType,
	"enable_access_token":           types.BoolType,
	"agent_specification":           types.StringType,
	"override_inputs":               types.MapType{ElemType: types.StringType},
	"demands":                       types.ListType{ElemType: types.StringType},
	"parallel_execution":            types.ListType{ElemType: types.ObjectType{AttrTypes: parallelExecutionAttrTypes}},
	"image_id":                      types.Int64Type,
	"artifacts_download_input":      types.ObjectType{AttrTypes: releaseDefinitionArtifactsDownloadInputAttrTypes},
	"deployment_health_option":      types.StringType,
	"health_percent":                types.Int64Type,
	"tags":                          types.ListType{ElemType: types.StringType},
}

var workflowTaskAttrTypes = map[string]attr.Type{
	"task_id":                     types.StringType,
	"display_name":                types.StringType,
	"version_spec":                types.StringType,
	"enabled":                     types.BoolType,
	"always_run":                  types.BoolType,
	"condition":                   types.StringType,
	"timeout_in_minutes":          types.Int64Type,
	"retry_count_on_task_failure": types.Int64Type,
	"inputs":                      types.MapType{ElemType: types.StringType},
	"definition_type":             types.StringType,
	"continue_on_error":           types.BoolType,
	"check_config":                types.ObjectType{AttrTypes: releaseDefinitionCheckConfigAttrTypes},
	"ref_name":                    types.StringType,
	"environment":                 releaseDefinitionTaskStringMapType,
	"override_inputs":             releaseDefinitionTaskStringMapType,
}

// gateTaskAttrTypes mirrors workflowTaskAttrTypes — gate tasks share the same API shape.
var gateTaskAttrTypes = map[string]attr.Type{
	"task_id":                     types.StringType,
	"display_name":                types.StringType,
	"version_spec":                types.StringType,
	"enabled":                     types.BoolType,
	"always_run":                  types.BoolType,
	"condition":                   types.StringType,
	"timeout_in_minutes":          types.Int64Type,
	"retry_count_on_task_failure": types.Int64Type,
	"inputs":                      types.MapType{ElemType: types.StringType},
	"definition_type":             types.StringType,
	"continue_on_error":           types.BoolType,
	"check_config":                types.ObjectType{AttrTypes: releaseDefinitionCheckConfigAttrTypes},
	"ref_name":                    types.StringType,
	"environment":                 releaseDefinitionTaskStringMapType,
	"override_inputs":             releaseDefinitionTaskStringMapType,
}

var gateAttrTypes = map[string]attr.Type{
	"task":         types.ListType{ElemType: types.ObjectType{AttrTypes: gateTaskAttrTypes}},
	"is_generated": types.BoolType,
}

var deploymentGatesAttrTypes = map[string]attr.Type{
	"id":            types.Int64Type,
	"gates_options": types.ListType{ElemType: types.ObjectType{AttrTypes: gatesOptionsAttrTypes}},
	"gate":          types.ListType{ElemType: types.ObjectType{AttrTypes: gateAttrTypes}},
}

var deployPhaseAttrTypes = map[string]attr.Type{
	"name":             types.StringType,
	"rank":             types.Int64Type,
	"phase_type":       types.StringType,
	"deployment_input": types.ListType{ElemType: types.ObjectType{AttrTypes: deploymentInputAttrTypes}},
	"workflow_task":    types.ListType{ElemType: types.ObjectType{AttrTypes: workflowTaskAttrTypes}},
	"ref_name":         types.StringType,
}

// variableValueAttrTypes is the attr.Type map for the nested object inside a variables MapNestedAttribute.
var variableValueAttrTypes = map[string]attr.Type{
	"value":          types.StringType,
	"is_secret":      types.BoolType,
	"allow_override": types.BoolType,
}

var executionPolicyAttrTypes = map[string]attr.Type{
	"concurrency_count": types.Int64Type,
	"queue_depth_count": types.Int64Type,
}

var environmentTriggerAttrTypes = map[string]attr.Type{
	"definition_environment_id": types.Int64Type,
	"release_definition_id":     types.Int64Type,
	"trigger_type":              types.StringType,
	"trigger_content":           types.StringType,
}

var stageScheduleAttrTypes = map[string]attr.Type{
	"days_to_release": types.Int64Type,
	"start_hours":     types.Int64Type,
	"start_minutes":   types.Int64Type,
	"time_zone_id":    types.StringType,
	"job_id":          types.StringType,
}

var processParameterInputAttrTypes = releaseDefinitionProcessInputAttrTypes()

var processParametersAttrTypes = map[string]attr.Type{
	"input":               types.ListType{ElemType: types.ObjectType{AttrTypes: processParameterInputAttrTypes}},
	"data_source_binding": types.ListType{ElemType: types.ObjectType{AttrTypes: releaseDefinitionDataSourceBindingAttrTypes}},
	"source_definition":   types.ListType{ElemType: types.ObjectType{AttrTypes: releaseDefinitionSourceDefinitionAttrTypes}},
}

// artifactAttrTypes is the attr.Type map for a single artifact list element.
var artifactAttrTypes = map[string]attr.Type{
	"alias":                      types.StringType,
	"type":                       types.StringType,
	"is_primary":                 types.BoolType,
	"definition_reference":       types.MapType{ElemType: types.StringType},
	"is_retained":                types.BoolType,
	"definition_reference_names": types.MapType{ElemType: types.StringType},
}

// tagFilterAttrTypes is the attr.Type map for a tag_filter element.
var tagFilterAttrTypes = map[string]attr.Type{
	"tags": types.ListType{ElemType: types.StringType},
}

// cdArtifactTriggerAttrTypes is the attr.Type map for a cd_artifact_trigger element.
var cdArtifactTriggerAttrTypes = map[string]attr.Type{
	"artifact_alias":                  types.StringType,
	"branch_filters":                  types.ListType{ElemType: types.StringType},
	"tag_filter":                      types.ListType{ElemType: types.ObjectType{AttrTypes: tagFilterAttrTypes}},
	"use_build_definition_branch":     types.BoolType,
	"create_release_on_build_tagging": types.BoolType,
	"trigger_conditions":              types.ListType{ElemType: types.ObjectType{AttrTypes: releaseDefinitionCdTriggerConditionAttrTypes}},
}

// scheduleTriggerAttrTypes is the attr.Type map for a schedule_trigger element.
var scheduleTriggerAttrTypes = map[string]attr.Type{
	"schedule_only_with_changes": types.BoolType,
	"start_hours":                types.Int64Type,
	"start_minutes":              types.Int64Type,
	"time_zone_id":               types.StringType,
	"days_to_release":            types.Int64Type,
	"job_id":                     types.StringType,
}

// sourceRepoTriggerAttrTypes is the attr.Type map for a source_repo_trigger element.
var sourceRepoTriggerAttrTypes = map[string]attr.Type{
	"alias":          types.StringType,
	"branch_filters": types.ListType{ElemType: types.StringType},
}

// containerImageTriggerAttrTypes is the attr.Type map for a container_image_trigger element.
var containerImageTriggerAttrTypes = map[string]attr.Type{
	"artifact_alias": types.StringType,
	"label":          types.StringType,
}

// pullRequestTriggerAttrTypes is the attr.Type map for a pull_request_trigger element.
var pullRequestTriggerAttrTypes = map[string]attr.Type{
	"artifact_alias":            types.StringType,
	"target_branches":           types.ListType{ElemType: types.StringType},
	"tags":                      types.ListType{ElemType: types.StringType},
	"use_artifact_reference":    types.BoolType,
	"status_policy_name":        types.StringType,
	"code_repository_reference": types.ObjectType{AttrTypes: releaseDefinitionCodeRepositoryReferenceAttrTypes},
}

// triggerAttrTypes is the attr.Type map for a single triggers list element.
var triggerAttrTypes = map[string]attr.Type{
	"cd_artifact_trigger":     types.ListType{ElemType: types.ObjectType{AttrTypes: cdArtifactTriggerAttrTypes}},
	"schedule_trigger":        types.ListType{ElemType: types.ObjectType{AttrTypes: scheduleTriggerAttrTypes}},
	"source_repo_trigger":     types.ListType{ElemType: types.ObjectType{AttrTypes: sourceRepoTriggerAttrTypes}},
	"container_image_trigger": types.ListType{ElemType: types.ObjectType{AttrTypes: containerImageTriggerAttrTypes}},
	"pull_request_trigger":    types.ListType{ElemType: types.ObjectType{AttrTypes: pullRequestTriggerAttrTypes}},
	"package_trigger":         types.ListType{ElemType: types.ObjectType{AttrTypes: releaseDefinitionPackageTriggerAttrTypes}},
}

var stageAttrTypes = map[string]attr.Type{
	"name":                  types.StringType,
	"rank":                  types.Int64Type,
	"condition":             types.ListType{ElemType: types.ObjectType{AttrTypes: conditionAttrTypes}},
	"environment_options":   types.ListType{ElemType: types.ObjectType{AttrTypes: environmentOptionsAttrTypes}},
	"retention_policy":      types.ListType{ElemType: types.ObjectType{AttrTypes: retentionPolicyAttrTypes}},
	"pre_deploy_approval":   types.ListType{ElemType: types.ObjectType{AttrTypes: approvalAttrTypes}},
	"post_deploy_approval":  types.ListType{ElemType: types.ObjectType{AttrTypes: approvalAttrTypes}},
	"pre_deployment_gates":  types.ListType{ElemType: types.ObjectType{AttrTypes: deploymentGatesAttrTypes}},
	"post_deployment_gates": types.ListType{ElemType: types.ObjectType{AttrTypes: deploymentGatesAttrTypes}},
	"deploy_phase":          types.ListType{ElemType: types.ObjectType{AttrTypes: deployPhaseAttrTypes}},
	"variables":             types.MapType{ElemType: types.ObjectType{AttrTypes: variableValueAttrTypes}},
	"variable_groups":       types.ListType{ElemType: types.Int64Type},
	"execution_policy":      types.ListType{ElemType: types.ObjectType{AttrTypes: executionPolicyAttrTypes}},
	"environment_trigger":   types.ListType{ElemType: types.ObjectType{AttrTypes: environmentTriggerAttrTypes}},
	"schedule":              types.ListType{ElemType: types.ObjectType{AttrTypes: stageScheduleAttrTypes}},
	"process_parameters":    types.ListType{ElemType: types.ObjectType{AttrTypes: processParametersAttrTypes}},
	"properties":            types.MapType{ElemType: types.StringType},
	"owner":                 types.StringType,
	"id":                    types.Int64Type,
	"badge_url":             types.StringType,
	"current_release_id":    types.Int64Type,
	"deploy_step_id":        types.Int64Type,
}

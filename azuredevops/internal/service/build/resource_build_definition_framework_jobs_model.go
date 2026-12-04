package build

// resource_build_definition_framework_jobs_model.go — Terraform-side models and attribute types of
// the `jobs` block of betterado_build_definition.

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type buildDefinitionJobModel struct {
	Name                      types.String `tfsdk:"name"`
	RefName                   types.String `tfsdk:"ref_name"`
	Condition                 types.String `tfsdk:"condition"`
	JobTimeoutInMinutes       types.Int64  `tfsdk:"job_timeout_in_minutes"`
	JobCancelTimeoutInMinutes types.Int64  `tfsdk:"job_cancel_timeout_in_minutes"`
	JobAuthorizationScope     types.String `tfsdk:"job_authorization_scope"`
	Variables                 types.Map    `tfsdk:"variables"`
	Dependencies              types.List   `tfsdk:"dependencies"`
	Target                    types.List   `tfsdk:"target"`
	Steps                     types.List   `tfsdk:"steps"`
}

type buildDefinitionJobVariableModel struct {
	Value         types.String `tfsdk:"value"`
	SecretValue   types.String `tfsdk:"secret_value"`
	IsSecret      types.Bool   `tfsdk:"is_secret"`
	AllowOverride types.Bool   `tfsdk:"allow_override"`
}

type buildDefinitionJobDependencyModel struct {
	Scope types.String `tfsdk:"scope"`
	Event types.String `tfsdk:"event"`
}

type buildDefinitionJobTargetModel struct {
	Type                         types.String `tfsdk:"type"`
	AgentSpecification           types.String `tfsdk:"agent_specification"`
	AllowScriptsAuthAccessOption types.Bool   `tfsdk:"allow_scripts_auth_access_option"`
	Demands                      types.List   `tfsdk:"demands"`
	ServerExecutionOptionsType   types.String `tfsdk:"server_execution_options_type"`
	ExecutionOptions             types.List   `tfsdk:"execution_options"`
	Queue                        types.List   `tfsdk:"queue"`
}

type buildDefinitionJobExecutionOptionsModel struct {
	Type            types.String `tfsdk:"type"`
	MaxConcurrency  types.Int64  `tfsdk:"max_concurrency"`
	Multipliers     types.String `tfsdk:"multipliers"`
	ContinueOnError types.Bool   `tfsdk:"continue_on_error"`
}

type buildDefinitionJobQueueModel struct {
	ID     types.Int64  `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	PoolID types.Int64  `tfsdk:"pool_id"`
}

type buildDefinitionJobStepModel struct {
	DisplayName             types.String `tfsdk:"display_name"`
	TaskID                  types.String `tfsdk:"task_id"`
	TaskVersionSpec         types.String `tfsdk:"task_version_spec"`
	TaskDefinitionType      types.String `tfsdk:"task_definition_type"`
	RefName                 types.String `tfsdk:"ref_name"`
	Condition               types.String `tfsdk:"condition"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	AlwaysRun               types.Bool   `tfsdk:"always_run"`
	ContinueOnError         types.Bool   `tfsdk:"continue_on_error"`
	TimeoutInMinutes        types.Int64  `tfsdk:"timeout_in_minutes"`
	RetryCountOnTaskFailure types.Int64  `tfsdk:"retry_count_on_task_failure"`
	Environment             types.Map    `tfsdk:"environment"`
	Inputs                  types.Map    `tfsdk:"inputs"`
}

var (
	bdFwJobVariableObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"value":          types.StringType,
		"secret_value":   types.StringType,
		"is_secret":      types.BoolType,
		"allow_override": types.BoolType,
	}}
	bdFwJobDependencyObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"scope": types.StringType,
		"event": types.StringType,
	}}
	bdFwJobExecutionOptionsObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"type":              types.StringType,
		"max_concurrency":   types.Int64Type,
		"multipliers":       types.StringType,
		"continue_on_error": types.BoolType,
	}}
	bdFwJobQueueObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":      types.Int64Type,
		"name":    types.StringType,
		"pool_id": types.Int64Type,
	}}
	bdFwJobTargetObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"type":                             types.StringType,
		"agent_specification":              types.StringType,
		"allow_scripts_auth_access_option": types.BoolType,
		"demands":                          types.ListType{ElemType: types.StringType},
		"server_execution_options_type":    types.StringType,
		"execution_options":                types.ListType{ElemType: bdFwJobExecutionOptionsObjType},
		"queue":                            types.ListType{ElemType: bdFwJobQueueObjType},
	}}
	bdFwJobStepObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"display_name":                types.StringType,
		"task_id":                     types.StringType,
		"task_version_spec":           types.StringType,
		"task_definition_type":        types.StringType,
		"ref_name":                    types.StringType,
		"condition":                   types.StringType,
		"enabled":                     types.BoolType,
		"always_run":                  types.BoolType,
		"continue_on_error":           types.BoolType,
		"timeout_in_minutes":          types.Int64Type,
		"retry_count_on_task_failure": types.Int64Type,
		"environment":                 types.MapType{ElemType: types.StringType},
		"inputs":                      types.MapType{ElemType: types.StringType},
	}}
	bdFwJobObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":                          types.StringType,
		"ref_name":                      types.StringType,
		"condition":                     types.StringType,
		"job_timeout_in_minutes":        types.Int64Type,
		"job_cancel_timeout_in_minutes": types.Int64Type,
		"job_authorization_scope":       types.StringType,
		"variables":                     types.MapType{ElemType: bdFwJobVariableObjType},
		"dependencies":                  types.ListType{ElemType: bdFwJobDependencyObjType},
		"target":                        types.ListType{ElemType: bdFwJobTargetObjType},
		"steps":                         types.ListType{ElemType: bdFwJobStepObjType},
	}}
)

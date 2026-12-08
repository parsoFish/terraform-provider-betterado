package release

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// -------------------------------------------------------------------------
// Model types
// -------------------------------------------------------------------------

// releaseDefinitionModel is the top-level Terraform state model.
type releaseDefinitionModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	ProjectID         types.String `tfsdk:"project_id"`
	Path              types.String `tfsdk:"path"`
	Description       types.String `tfsdk:"description"`
	ReleaseNameFormat types.String `tfsdk:"release_name_format"`
	Tags              types.Set    `tfsdk:"tags"`
	Revision          types.Int64  `tfsdk:"revision"`
	Stages            types.List   `tfsdk:"stages"`
	Variables         types.Map    `tfsdk:"variables"`
	VariableGroups    types.List   `tfsdk:"variable_groups"`
	Artifact          types.List   `tfsdk:"artifact"`
	Triggers          types.List   `tfsdk:"triggers"`
	Comment           types.String `tfsdk:"comment"`
	IsDisabled        types.Bool   `tfsdk:"is_disabled"`
	ForceDelete       types.Bool   `tfsdk:"force_delete"`
	Properties        types.Map    `tfsdk:"properties"`
	CreatedBy         types.Object `tfsdk:"created_by"`
	CreatedOn         types.String `tfsdk:"created_on"`
	ModifiedBy        types.Object `tfsdk:"modified_by"`
	ModifiedOn        types.String `tfsdk:"modified_on"`
	IsDeleted         types.Bool   `tfsdk:"is_deleted"`
	LastReleaseID     types.Int64  `tfsdk:"last_release_id"`
	Source            types.String `tfsdk:"source"`
}

// stageModel maps to a single ReleaseDefinitionEnvironment.
type stageModel struct {
	Name                types.String `tfsdk:"name"`
	Rank                types.Int64  `tfsdk:"rank"`
	Condition           types.List   `tfsdk:"condition"`
	EnvironmentOptions  types.List   `tfsdk:"environment_options"`
	RetentionPolicy     types.List   `tfsdk:"retention_policy"`
	PreDeployApproval   types.List   `tfsdk:"pre_deploy_approval"`
	PostDeployApproval  types.List   `tfsdk:"post_deploy_approval"`
	PreDeploymentGates  types.List   `tfsdk:"pre_deployment_gates"`
	PostDeploymentGates types.List   `tfsdk:"post_deployment_gates"`
	DeployPhase         types.List   `tfsdk:"deploy_phase"`
	Variables           types.Map    `tfsdk:"variables"`
	VariableGroups      types.List   `tfsdk:"variable_groups"`
	ExecutionPolicy     types.List   `tfsdk:"execution_policy"`
	EnvironmentTrigger  types.List   `tfsdk:"environment_trigger"`
	Schedule            types.List   `tfsdk:"schedule"`
	ProcessParameters   types.List   `tfsdk:"process_parameters"`
	Properties          types.Map    `tfsdk:"properties"`
	Owner               types.String `tfsdk:"owner"`
	StageID             types.Int64  `tfsdk:"id"`
	BadgeURL            types.String `tfsdk:"badge_url"`
	CurrentReleaseID    types.Int64  `tfsdk:"current_release_id"`
	DeployStepID        types.Int64  `tfsdk:"deploy_step_id"`
}

// variableValueModel is the nested-attribute value object for a single variable entry.
type variableValueModel struct {
	Value         types.String `tfsdk:"value"`
	IsSecret      types.Bool   `tfsdk:"is_secret"`
	AllowOverride types.Bool   `tfsdk:"allow_override"`
}

// artifactModel maps to a single ADO artifact source.
type artifactModel struct {
	Alias                    types.String `tfsdk:"alias"`
	Type                     types.String `tfsdk:"type"`
	IsPrimary                types.Bool   `tfsdk:"is_primary"`
	DefinitionReference      types.Map    `tfsdk:"definition_reference"`
	IsRetained               types.Bool   `tfsdk:"is_retained"`
	DefinitionReferenceNames types.Map    `tfsdk:"definition_reference_names"`
}

// triggerModel is the list-element for the heterogeneous triggers list.
type triggerModel struct {
	CdArtifactTrigger     types.List `tfsdk:"cd_artifact_trigger"`
	ScheduleTrigger       types.List `tfsdk:"schedule_trigger"`
	SourceRepoTrigger     types.List `tfsdk:"source_repo_trigger"`
	ContainerImageTrigger types.List `tfsdk:"container_image_trigger"`
	PullRequestTrigger    types.List `tfsdk:"pull_request_trigger"`
	PackageTrigger        types.List `tfsdk:"package_trigger"`
}

// cdArtifactTriggerModel maps to the ADO "artifactSource" trigger.
type cdArtifactTriggerModel struct {
	ArtifactAlias               types.String `tfsdk:"artifact_alias"`
	BranchFilters               types.List   `tfsdk:"branch_filters"`
	TagFilter                   types.List   `tfsdk:"tag_filter"`
	UseBuildDefinitionBranch    types.Bool   `tfsdk:"use_build_definition_branch"`
	CreateReleaseOnBuildTagging types.Bool   `tfsdk:"create_release_on_build_tagging"`
	TriggerConditions           types.List   `tfsdk:"trigger_conditions"`
}

// tagFilterModel maps to the tag_filter nested block inside cd_artifact_trigger.
type tagFilterModel struct {
	Tags types.List `tfsdk:"tags"`
}

// sourceRepoTriggerModel maps to the ADO "sourceRepo" trigger.
type sourceRepoTriggerModel struct {
	Alias         types.String `tfsdk:"alias"`
	BranchFilters types.List   `tfsdk:"branch_filters"`
}

// containerImageTriggerModel maps to the ADO "containerImage" trigger.
type containerImageTriggerModel struct {
	ArtifactAlias types.String `tfsdk:"artifact_alias"`
	Label         types.String `tfsdk:"label"`
}

// pullRequestTriggerModel maps to the ADO "pullRequest" trigger.
type pullRequestTriggerModel struct {
	ArtifactAlias           types.String `tfsdk:"artifact_alias"`
	TargetBranches          types.List   `tfsdk:"target_branches"`
	Tags                    types.List   `tfsdk:"tags"`
	UseArtifactReference    types.Bool   `tfsdk:"use_artifact_reference"`
	StatusPolicyName        types.String `tfsdk:"status_policy_name"`
	CodeRepositoryReference types.Object `tfsdk:"code_repository_reference"`
}

// scheduleTriggerModel maps to the ADO "schedule" trigger.
type scheduleTriggerModel struct {
	ScheduleOnlyWithChanges types.Bool   `tfsdk:"schedule_only_with_changes"`
	StartHours              types.Int64  `tfsdk:"start_hours"`
	StartMinutes            types.Int64  `tfsdk:"start_minutes"`
	TimeZoneID              types.String `tfsdk:"time_zone_id"`
	DaysToRelease           types.Int64  `tfsdk:"days_to_release"`
	JobID                   types.String `tfsdk:"job_id"`
}

// deployPhaseModel maps to a single deploy phase (stored as generic map by ADO API).
type deployPhaseModel struct {
	Name            types.String `tfsdk:"name"`
	Rank            types.Int64  `tfsdk:"rank"`
	PhaseType       types.String `tfsdk:"phase_type"`
	DeploymentInput types.List   `tfsdk:"deployment_input"`
	WorkflowTask    types.List   `tfsdk:"workflow_task"`
	RefName         types.String `tfsdk:"ref_name"`
}

// deploymentInputModel maps to the deploymentInput object inside a deploy phase.
type deploymentInputModel struct {
	QueueID                   types.Int64  `tfsdk:"queue_id"`
	Condition                 types.String `tfsdk:"condition"`
	TimeoutInMinutes          types.Int64  `tfsdk:"timeout_in_minutes"`
	JobCancelTimeoutInMinutes types.Int64  `tfsdk:"job_cancel_timeout_in_minutes"`
	SkipArtifactsDownload     types.Bool   `tfsdk:"skip_artifacts_download"`
	EnableAccessToken         types.Bool   `tfsdk:"enable_access_token"`
	AgentSpecification        types.String `tfsdk:"agent_specification"`
	OverrideInputs            types.Map    `tfsdk:"override_inputs"`
	Demands                   types.List   `tfsdk:"demands"`
	ParallelExecution         types.List   `tfsdk:"parallel_execution"`
	ImageID                   types.Int64  `tfsdk:"image_id"`
	ArtifactsDownloadInput    types.Object `tfsdk:"artifacts_download_input"`
	DeploymentHealthOption    types.String `tfsdk:"deployment_health_option"`
	HealthPercent             types.Int64  `tfsdk:"health_percent"`
	Tags                      types.List   `tfsdk:"tags"`
}

// parallelExecutionModel maps to the parallelExecution object inside deployment_input.
type parallelExecutionModel struct {
	Type              types.String `tfsdk:"type"`
	MaxNumberOfAgents types.Int64  `tfsdk:"max_number_of_agents"`
	Multipliers       types.List   `tfsdk:"multipliers"`
	ContinueOnError   types.Bool   `tfsdk:"continue_on_error"`
}

// workflowTaskModel maps to a single workflow task inside a deploy phase.
type workflowTaskModel struct {
	TaskID                  types.String `tfsdk:"task_id"`
	DisplayName             types.String `tfsdk:"display_name"`
	VersionSpec             types.String `tfsdk:"version_spec"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	AlwaysRun               types.Bool   `tfsdk:"always_run"`
	Condition               types.String `tfsdk:"condition"`
	TimeoutInMinutes        types.Int64  `tfsdk:"timeout_in_minutes"`
	RetryCountOnTaskFailure types.Int64  `tfsdk:"retry_count_on_task_failure"`
	Inputs                  types.Map    `tfsdk:"inputs"`
	DefinitionType          types.String `tfsdk:"definition_type"`
	ContinueOnError         types.Bool   `tfsdk:"continue_on_error"`
	CheckConfig             types.Object `tfsdk:"check_config"`
	RefName                 types.String `tfsdk:"ref_name"`
	Environment             types.Map    `tfsdk:"environment"`
	OverrideInputs          types.Map    `tfsdk:"override_inputs"`
}

// conditionModel maps to releaseapi.Condition.
type conditionModel struct {
	ConditionType types.String `tfsdk:"condition_type"`
	Name          types.String `tfsdk:"name"`
	Value         types.String `tfsdk:"value"`
	Result        types.Bool   `tfsdk:"result"`
}

// environmentOptionsModel maps to releaseapi.EnvironmentOptions.
type environmentOptionsModel struct {
	EmailNotificationType                          types.String `tfsdk:"email_notification_type"`
	EmailRecipients                                types.String `tfsdk:"email_recipients"`
	SkipArtifactsDownload                          types.Bool   `tfsdk:"skip_artifacts_download"`
	TimeoutInMinutes                               types.Int64  `tfsdk:"timeout_in_minutes"`
	EnableAccessToken                              types.Bool   `tfsdk:"enable_access_token"`
	PublishDeploymentStatus                        types.Bool   `tfsdk:"publish_deployment_status"`
	BadgeEnabled                                   types.Bool   `tfsdk:"badge_enabled"`
	AutoLinkWorkItems                              types.Bool   `tfsdk:"auto_link_workitems"`
	PullRequestDeploymentEnabled                   types.Bool   `tfsdk:"pull_request_deployment_enabled"`
	PublishDeploymentStatusToDevopsProjectSettings types.Bool   `tfsdk:"publish_deployment_status_to_devops_project_settings"`
}

// retentionPolicyModel maps to releaseapi.EnvironmentRetentionPolicy.
type retentionPolicyModel struct {
	DaysToKeep     types.Int64 `tfsdk:"days_to_keep"`
	ReleasesToKeep types.Int64 `tfsdk:"releases_to_keep"`
	RetainBuild    types.Bool  `tfsdk:"retain_build"`
}

// executionPolicyModel maps releaseapi.EnvironmentExecutionPolicy.
type executionPolicyModel struct {
	ConcurrencyCount types.Int64 `tfsdk:"concurrency_count"`
	QueueDepthCount  types.Int64 `tfsdk:"queue_depth_count"`
}

// environmentTriggerModel maps releaseapi.EnvironmentTrigger.
type environmentTriggerModel struct {
	DefinitionEnvironmentID types.Int64  `tfsdk:"definition_environment_id"`
	ReleaseDefinitionID     types.Int64  `tfsdk:"release_definition_id"`
	TriggerType             types.String `tfsdk:"trigger_type"`
	TriggerContent          types.String `tfsdk:"trigger_content"`
}

// stageScheduleModel maps releaseapi.ReleaseSchedule at stage level.
type stageScheduleModel struct {
	DaysToRelease types.Int64  `tfsdk:"days_to_release"`
	StartHours    types.Int64  `tfsdk:"start_hours"`
	StartMinutes  types.Int64  `tfsdk:"start_minutes"`
	TimeZoneID    types.String `tfsdk:"time_zone_id"`
	JobID         types.String `tfsdk:"job_id"`
}

// processParametersModel maps distributedtaskcommon.ProcessParameters.
type processParametersModel struct {
	Input             types.List `tfsdk:"input"`
	DataSourceBinding types.List `tfsdk:"data_source_binding"`
	SourceDefinition  types.List `tfsdk:"source_definition"`
}

// processParameterInputModel maps distributedtaskcommon.TaskInputDefinitionBase.
type processParameterInputModel struct {
	Name                 types.String `tfsdk:"name"`
	DefaultValue         types.String `tfsdk:"default_value"`
	ParameterType        types.String `tfsdk:"parameter_type"`
	Aliases              types.List   `tfsdk:"aliases"`
	GroupName            types.String `tfsdk:"group_name"`
	HelpMarkdown         types.String `tfsdk:"help_markdown"`
	Label                types.String `tfsdk:"label"`
	Options              types.Map    `tfsdk:"options"`
	Properties           types.Map    `tfsdk:"properties"`
	Required             types.Bool   `tfsdk:"required"`
	ValidationExpression types.String `tfsdk:"validation_expression"`
	ValidationMessage    types.String `tfsdk:"validation_message"`
	VisibleRule          types.String `tfsdk:"visible_rule"`
}

// approvalModel maps to releaseapi.ReleaseDefinitionApprovals.
type approvalModel struct {
	Approver        types.List `tfsdk:"approver"`
	ApprovalOptions types.List `tfsdk:"approval_options"`
}

// approverModel maps to releaseapi.ReleaseDefinitionApprovalStep.
type approverModel struct {
	ID               types.String `tfsdk:"id"`
	IsAutomated      types.Bool   `tfsdk:"is_automated"`
	IsNotificationOn types.Bool   `tfsdk:"is_notification_on"`
	Rank             types.Int64  `tfsdk:"rank"`
	DisplayName      types.String `tfsdk:"display_name"`
	UniqueName       types.String `tfsdk:"unique_name"`
	StepID           types.Int64  `tfsdk:"step_id"`
}

// approvalOptionsModel maps to releaseapi.ApprovalOptions.
type approvalOptionsModel struct {
	RequiredApproverCount                                   types.Int64  `tfsdk:"required_approver_count"`
	ReleaseCreatorCanBeApprover                             types.Bool   `tfsdk:"release_creator_can_be_approver"`
	EnforceIdentityRevalidation                             types.Bool   `tfsdk:"enforce_identity_revalidation"`
	TimeoutInMinutes                                        types.Int64  `tfsdk:"timeout_in_minutes"`
	ExecutionOrder                                          types.String `tfsdk:"execution_order"`
	AutoTriggeredAndPreviousEnvironmentApprovedCanBeSkipped types.Bool   `tfsdk:"auto_triggered_and_previous_environment_approved_can_be_skipped"`
}

// deploymentGatesModel maps to releaseapi.ReleaseDefinitionGatesStep.
type deploymentGatesModel struct {
	ID           types.Int64 `tfsdk:"id"`
	GatesOptions types.List  `tfsdk:"gates_options"`
	Gate         types.List  `tfsdk:"gate"`
}

// gatesOptionsModel maps to releaseapi.ReleaseDefinitionGatesOptions.
type gatesOptionsModel struct {
	IsEnabled              types.Bool  `tfsdk:"is_enabled"`
	Timeout                types.Int64 `tfsdk:"timeout"`
	SamplingInterval       types.Int64 `tfsdk:"sampling_interval"`
	StabilizationTime      types.Int64 `tfsdk:"stabilization_time"`
	MinimumSuccessDuration types.Int64 `tfsdk:"minimum_success_duration"`
}

// gateTaskModel maps to a single gate task (releaseapi.WorkflowTask inside a gate).
// Mirrors workflowTaskModel but uses version_spec + display_name to match the
// workflow_task block, plus definition_type from the API.
type gateTaskModel struct {
	TaskID                  types.String `tfsdk:"task_id"`
	DisplayName             types.String `tfsdk:"display_name"`
	VersionSpec             types.String `tfsdk:"version_spec"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	AlwaysRun               types.Bool   `tfsdk:"always_run"`
	Condition               types.String `tfsdk:"condition"`
	TimeoutInMinutes        types.Int64  `tfsdk:"timeout_in_minutes"`
	RetryCountOnTaskFailure types.Int64  `tfsdk:"retry_count_on_task_failure"`
	Inputs                  types.Map    `tfsdk:"inputs"`
	DefinitionType          types.String `tfsdk:"definition_type"`
	ContinueOnError         types.Bool   `tfsdk:"continue_on_error"`
	CheckConfig             types.Object `tfsdk:"check_config"`
	RefName                 types.String `tfsdk:"ref_name"`
	Environment             types.Map    `tfsdk:"environment"`
	OverrideInputs          types.Map    `tfsdk:"override_inputs"`
}

// gateModel maps to releaseapi.ReleaseDefinitionGate.
type gateModel struct {
	Task        types.List `tfsdk:"task"`
	IsGenerated types.Bool `tfsdk:"is_generated"`
}

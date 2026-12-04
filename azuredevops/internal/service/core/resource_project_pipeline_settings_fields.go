package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// projectPipelineSettingsModel is the Terraform state model for
// betterado_project_pipeline_settings.
type projectPipelineSettingsModel struct {
	ID                                                types.String `tfsdk:"id"`
	ProjectID                                         types.String `tfsdk:"project_id"`
	EnforceJobScope                                   types.Bool   `tfsdk:"enforce_job_scope"`
	EnforceReferencedRepoScopedToken                  types.Bool   `tfsdk:"enforce_referenced_repo_scoped_token"`
	EnforceSettableVar                                types.Bool   `tfsdk:"enforce_settable_var"`
	PublishPipelineMetadata                           types.Bool   `tfsdk:"publish_pipeline_metadata"`
	StatusBadgesArePrivate                            types.Bool   `tfsdk:"status_badges_are_private"`
	EnforceJobScopeForRelease                         types.Bool   `tfsdk:"enforce_job_scope_for_release"`
	AllowProjectsToEnablePipelineFailureAnalysis      types.Bool   `tfsdk:"allow_projects_to_enable_pipeline_failure_analysis"`
	AuditEnforceSettableVar                           types.Bool   `tfsdk:"audit_enforce_settable_var"`
	BuildsEnabledForForks                             types.Bool   `tfsdk:"builds_enabled_for_forks"`
	DisableClassicBuildPipelineCreation               types.Bool   `tfsdk:"disable_classic_build_pipeline_creation"`
	DisableClassicPipelineCreation                    types.Bool   `tfsdk:"disable_classic_pipeline_creation"`
	DisableClassicReleasePipelineCreation             types.Bool   `tfsdk:"disable_classic_release_pipeline_creation"`
	DisableImpliedYamlCiTrigger                       types.Bool   `tfsdk:"disable_implied_yaml_ci_trigger"`
	EnableShellTasksArgsSanitizing                    types.Bool   `tfsdk:"enable_shell_tasks_args_sanitizing"`
	EnableShellTasksArgsSanitizingAudit               types.Bool   `tfsdk:"enable_shell_tasks_args_sanitizing_audit"`
	EnforceEvenStricterJobAuthScopeInRunRelatedApis   types.Bool   `tfsdk:"enforce_even_stricter_job_auth_scope_in_run_related_apis"`
	EnforceJobScopeForForks                           types.Bool   `tfsdk:"enforce_job_scope_for_forks"`
	EnforceNoAccessToSecretsFromForks                 types.Bool   `tfsdk:"enforce_no_access_to_secrets_from_forks"`
	EnforceReferencedGitHubRepoScopedToken            types.Bool   `tfsdk:"enforce_referenced_github_repo_scoped_token"`
	ForkProtectionEnabled                             types.Bool   `tfsdk:"fork_protection_enabled"`
	IsCommentRequiredForPullRequest                   types.Bool   `tfsdk:"is_comment_required_for_pull_request"`
	ProjectPipelineFailureAnalysisEnabled             types.Bool   `tfsdk:"project_pipeline_failure_analysis_enabled"`
	RequireCommentsForNonTeamMemberAndNonContributors types.Bool   `tfsdk:"require_comments_for_non_team_member_and_non_contributors"`
	RequireCommentsForNonTeamMembersOnly              types.Bool   `tfsdk:"require_comments_for_non_team_members_only"`
	RestrictEolNodeVersions                           types.Bool   `tfsdk:"restrict_eol_node_versions"`
}

// projectPipelineSettingsField binds one boolean attribute of the resource to the
// matching field of the service's general settings.
type projectPipelineSettingsField struct {
	name        string
	description string
	// readOnly attributes are Computed only: the service reports them but a project
	// cannot change them (they are governed by the organization).
	readOnly bool
	model    func(m *projectPipelineSettingsModel) *types.Bool
	api      func(s *build.PipelineGeneralSettings) **bool
}

// projectPipelineSettingsFields is every boolean setting the resource manages. The
// schema, the PATCH body, the read-back and the restore on destroy all derive from it.
var projectPipelineSettingsFields = []projectPipelineSettingsField{
	{
		name:        "enforce_job_scope",
		description: "Limit job authorization scope to current project for non-release pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceJobScope },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceJobAuthScope },
	},
	{
		name:        "enforce_referenced_repo_scoped_token",
		description: "Protect access to repositories in YAML pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceReferencedRepoScopedToken },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceReferencedRepoScopedToken },
	},
	{
		name:        "enforce_settable_var",
		description: "Limit variables that can be set at queue time.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceSettableVar },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceSettableVar },
	},
	{
		name:        "publish_pipeline_metadata",
		description: "Publish metadata from pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.PublishPipelineMetadata },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.PublishPipelineMetadata },
	},
	{
		name:        "status_badges_are_private",
		description: "Disable anonymous access to badges.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.StatusBadgesArePrivate },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.StatusBadgesArePrivate },
	},
	{
		name:        "enforce_job_scope_for_release",
		description: "Limit job authorization scope to current project for release pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceJobScopeForRelease },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceJobAuthScopeForReleases },
	},
	{
		name:        "allow_projects_to_enable_pipeline_failure_analysis",
		description: "Whether the organization allows projects to enable pipeline failure analysis. Read-only: the organization governs it.",
		readOnly:    true,
		model: func(m *projectPipelineSettingsModel) *types.Bool {
			return &m.AllowProjectsToEnablePipelineFailureAnalysis
		},
		api: func(s *build.PipelineGeneralSettings) **bool { return &s.AllowProjectsToEnablePipelineFailureAnalysis },
	},
	{
		name:        "audit_enforce_settable_var",
		description: "Write an audit log entry whenever a run is queued with variables that are not marked settable at queue time. Null where the service does not report it.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.AuditEnforceSettableVar },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.AuditEnforceSettableVar },
	},
	{
		name:        "builds_enabled_for_forks",
		description: "Allow builds for pull requests from forks.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.BuildsEnabledForForks },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.BuildsEnabledForForks },
	},
	{
		name:        "disable_classic_build_pipeline_creation",
		description: "Disable the creation of classic build pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.DisableClassicBuildPipelineCreation },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.DisableClassicBuildPipelineCreation },
	},
	{
		name:        "disable_classic_pipeline_creation",
		description: "Disable the creation of classic pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.DisableClassicPipelineCreation },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.DisableClassicPipelineCreation },
	},
	{
		name:        "disable_classic_release_pipeline_creation",
		description: "Disable the creation of classic release pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.DisableClassicReleasePipelineCreation },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.DisableClassicReleasePipelineCreation },
	},
	{
		name:        "disable_implied_yaml_ci_trigger",
		description: "Disable the implied CI trigger of YAML pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.DisableImpliedYamlCiTrigger },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.DisableImpliedYAMLCiTrigger },
	},
	{
		name:        "enable_shell_tasks_args_sanitizing",
		description: "Sanitize the arguments passed to shell tasks.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnableShellTasksArgsSanitizing },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnableShellTasksArgsSanitizing },
	},
	{
		name:        "enable_shell_tasks_args_sanitizing_audit",
		description: "Audit-only mode of the shell task argument sanitizing: warn instead of sanitizing.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnableShellTasksArgsSanitizingAudit },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnableShellTasksArgsSanitizingAudit },
	},
	{
		name:        "enforce_even_stricter_job_auth_scope_in_run_related_apis",
		description: "Apply the stricter job authorization scope to the run-related APIs as well.",
		model: func(m *projectPipelineSettingsModel) *types.Bool {
			return &m.EnforceEvenStricterJobAuthScopeInRunRelatedApis
		},
		api: func(s *build.PipelineGeneralSettings) **bool {
			return &s.EnforceEvenStricterJobAuthScopeInRunRelatedApis
		},
	},
	{
		name:        "enforce_job_scope_for_forks",
		description: "Limit the job authorization scope of builds of pull requests from forks.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceJobScopeForForks },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceJobAuthScopeForForks },
	},
	{
		name:        "enforce_no_access_to_secrets_from_forks",
		description: "Prevent builds of pull requests from forks from accessing secrets.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceNoAccessToSecretsFromForks },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceNoAccessToSecretsFromForks },
	},
	{
		name:        "enforce_referenced_github_repo_scoped_token",
		description: "Restrict the token scope for the GitHub repositories referenced in YAML pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.EnforceReferencedGitHubRepoScopedToken },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.EnforceReferencedGitHubRepoScopedToken },
	},
	{
		name:        "fork_protection_enabled",
		description: "Master switch of the fork protections of the project's pipelines.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.ForkProtectionEnabled },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.ForkProtectionEnabled },
	},
	{
		name:        "is_comment_required_for_pull_request",
		description: "Require a comment before a build of a pull request from a fork runs.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.IsCommentRequiredForPullRequest },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.IsCommentRequiredForPullRequest },
	},
	{
		name:        "project_pipeline_failure_analysis_enabled",
		description: "Whether pipeline failure analysis is enabled for the project.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.ProjectPipelineFailureAnalysisEnabled },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.ProjectPipelineFailureAnalysisEnabled },
	},
	{
		name:        "require_comments_for_non_team_member_and_non_contributors",
		description: "Restrict the required-comment rule to pull requests from users who are neither team members nor contributors.",
		model: func(m *projectPipelineSettingsModel) *types.Bool {
			return &m.RequireCommentsForNonTeamMemberAndNonContributors
		},
		api: func(s *build.PipelineGeneralSettings) **bool {
			return &s.RequireCommentsForNonTeamMemberAndNonContributors
		},
	},
	{
		name:        "require_comments_for_non_team_members_only",
		description: "Restrict the required-comment rule to pull requests from users who are not team members.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.RequireCommentsForNonTeamMembersOnly },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.RequireCommentsForNonTeamMembersOnly },
	},
	{
		name:        "restrict_eol_node_versions",
		description: "Restrict the use of end-of-life Node versions in tasks.",
		model:       func(m *projectPipelineSettingsModel) *types.Bool { return &m.RestrictEolNodeVersions },
		api:         func(s *build.PipelineGeneralSettings) **bool { return &s.RestrictEolNodeVersions },
	},
}

// projectPipelineSettingsBoolAttributes builds the schema attribute of every field.
func projectPipelineSettingsBoolAttributes() map[string]schema.Attribute {
	attrs := make(map[string]schema.Attribute, len(projectPipelineSettingsFields))
	for _, f := range projectPipelineSettingsFields {
		attrs[f.name] = schema.BoolAttribute{
			Optional:    !f.readOnly,
			Computed:    true,
			Description: f.description,
			PlanModifiers: []planmodifier.Bool{
				projectPipelineSettingsKeepState{},
			},
		}
	}
	return attrs
}

// projectPipelineSettingsKeepState is UseStateForUnknown that also keeps a null state
// value: a setting the service does not report (it never serves auditEnforceSettableVar
// on some organizations) is null in state, and an unknown plan against it would show a
// change on every plan.
type projectPipelineSettingsKeepState struct{}

func (projectPipelineSettingsKeepState) Description(context.Context) string {
	return "Keeps the prior state value, including null, when the configuration leaves the attribute open."
}

func (m projectPipelineSettingsKeepState) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (projectPipelineSettingsKeepState) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	// A create has no state; a configured or already known value stands.
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() || !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// projectPipelineSettingsExpand is the PATCH body: only the writable attributes the plan
// holds a value for. An omitted attribute is not sent, so the service keeps its value.
func projectPipelineSettingsExpand(model *projectPipelineSettingsModel) *build.PipelineGeneralSettings {
	body := &build.PipelineGeneralSettings{}
	for _, f := range projectPipelineSettingsFields {
		v := f.model(model)
		if f.readOnly || v.IsNull() || v.IsUnknown() {
			continue
		}
		b := v.ValueBool()
		*f.api(body) = &b
	}
	return body
}

// projectPipelineSettingsFlatten copies the service's settings into the model. With
// keepKnown a value the model already holds (the planned one) stays, which is what a
// write must return while the service still propagates it; an attribute still unknown
// takes the service's value, or null when the service does not report it. Without
// keepKnown (a read) the service's value always wins.
func projectPipelineSettingsFlatten(settings *build.PipelineGeneralSettings, model *projectPipelineSettingsModel, keepKnown bool) {
	if settings == nil {
		settings = &build.PipelineGeneralSettings{}
	}
	for _, f := range projectPipelineSettingsFields {
		v := f.model(model)
		served := *f.api(settings)
		switch {
		case keepKnown && !v.IsUnknown():
			// the planned value stands
		case served != nil:
			*v = types.BoolValue(*served)
		case v.IsUnknown():
			*v = types.BoolNull()
		}
	}
}

// projectPipelineSettingsDiff is the PATCH body that moves the service from current
// back to original: only the fields where both are reported and they differ.
func projectPipelineSettingsDiff(original, current *build.PipelineGeneralSettings) *build.PipelineGeneralSettings {
	body := &build.PipelineGeneralSettings{}
	for _, f := range projectPipelineSettingsFields {
		want, have := *f.api(original), *f.api(current)
		if f.readOnly || want == nil || (have != nil && *have == *want) {
			continue
		}
		b := *want
		*f.api(body) = &b
	}
	return body
}

// projectPipelineSettingsIsEmpty reports whether a PATCH body carries no field.
func projectPipelineSettingsIsEmpty(s *build.PipelineGeneralSettings) bool {
	for _, f := range projectPipelineSettingsFields {
		if *f.api(s) != nil {
			return false
		}
	}
	return true
}

// projectPipelineSettingsMismatch names the fields whose reported value differs from the
// one sent. A field the service does not report cannot be checked and is not named.
func projectPipelineSettingsMismatch(sent, got *build.PipelineGeneralSettings) []string {
	var names []string
	for _, f := range projectPipelineSettingsFields {
		want, have := *f.api(sent), *f.api(got)
		if want != nil && have != nil && *want != *have {
			names = append(names, fmt.Sprintf("%s = %t (the service reports %t)", f.name, *want, *have))
		}
	}
	return names
}

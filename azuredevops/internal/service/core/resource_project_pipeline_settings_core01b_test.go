//go:build all || core

package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// projectPipelineSettingsForkAttributes maps each fork and pull-request setting of
// betterado_project_pipeline_settings to the JSON key the service serves it under.
var projectPipelineSettingsForkAttributes = map[string]string{
	"enforce_job_scope_for_forks":                               "enforceJobAuthScopeForForks",
	"enforce_no_access_to_secrets_from_forks":                   "enforceNoAccessToSecretsFromForks",
	"enforce_referenced_github_repo_scoped_token":               "enforceReferencedGitHubRepoScopedToken",
	"fork_protection_enabled":                                   "forkProtectionEnabled",
	"is_comment_required_for_pull_request":                      "isCommentRequiredForPullRequest",
	"require_comments_for_non_team_member_and_non_contributors": "requireCommentsForNonTeamMemberAndNonContributors",
	"require_comments_for_non_team_members_only":                "requireCommentsForNonTeamMembersOnly",
	"restrict_eol_node_versions":                                "restrictEolNodeVersions",
	"project_pipeline_failure_analysis_enabled":                 "projectPipelineFailureAnalysisEnabled",
}

// core-047, core-048, core-041, core-045, core-049, core-051, core-050, core-055,
// core-058 (and the build-21x/22x twins): every setting is an Optional+Computed
// attribute bound to the JSON key the service serves.
func TestProjectPipelineSettings_ForkSettings_SchemaAndWireKeys(t *testing.T) {
	attrs := projectPipelineSettingsTestSchema(t).Attributes
	byName := map[string]projectPipelineSettingsField{}
	for _, f := range projectPipelineSettingsFields {
		byName[f.name] = f
	}
	for name, key := range projectPipelineSettingsForkAttributes {
		a, ok := attrs[name]
		require.Truef(t, ok, "%s must be an attribute", name)
		assert.True(t, a.IsOptional(), name)
		assert.True(t, a.IsComputed(), name)

		f, ok := byName[name]
		require.Truef(t, ok, "%s must be a managed field", name)
		body := &build.PipelineGeneralSettings{}
		v := true
		*f.api(body) = &v
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		assert.JSONEq(t, `{"`+key+`":true}`, string(encoded), name)
	}
}

func TestProjectPipelineSettings_ForkSettings_ExpandAndFlattenRoundTrip(t *testing.T) {
	m := projectPipelineSettingsUnknownPlan()
	m.ForkProtectionEnabled = types.BoolValue(false)
	m.EnforceJobScopeForForks = types.BoolValue(true)
	m.RestrictEolNodeVersions = types.BoolValue(true)

	body := projectPipelineSettingsExpand(&m)
	require.NotNil(t, body.ForkProtectionEnabled)
	assert.False(t, *body.ForkProtectionEnabled, "false is a value, not an omission")
	require.NotNil(t, body.EnforceJobAuthScopeForForks)
	assert.True(t, *body.EnforceJobAuthScopeForForks)
	require.NotNil(t, body.RestrictEolNodeVersions)
	assert.True(t, *body.RestrictEolNodeVersions)
	assert.Nil(t, body.IsCommentRequiredForPullRequest, "an omitted setting is not sent")

	served := &build.PipelineGeneralSettings{
		EnforceNoAccessToSecretsFromForks:                 converter.Bool(true),
		EnforceReferencedGitHubRepoScopedToken:            converter.Bool(true),
		IsCommentRequiredForPullRequest:                   converter.Bool(true),
		RequireCommentsForNonTeamMembersOnly:              converter.Bool(true),
		RequireCommentsForNonTeamMemberAndNonContributors: converter.Bool(false),
		ProjectPipelineFailureAnalysisEnabled:             converter.Bool(true),
	}
	got := projectPipelineSettingsUnknownPlan()
	projectPipelineSettingsFlatten(served, &got, false)
	assert.True(t, got.EnforceNoAccessToSecretsFromForks.ValueBool())
	assert.True(t, got.EnforceReferencedGitHubRepoScopedToken.ValueBool())
	assert.True(t, got.IsCommentRequiredForPullRequest.ValueBool())
	assert.True(t, got.RequireCommentsForNonTeamMembersOnly.ValueBool())
	assert.False(t, got.RequireCommentsForNonTeamMemberAndNonContributors.IsNull())
	assert.False(t, got.RequireCommentsForNonTeamMemberAndNonContributors.ValueBool())
	assert.True(t, got.ProjectPipelineFailureAnalysisEnabled.ValueBool())
	assert.True(t, got.ForkProtectionEnabled.IsNull(), "a setting the service does not report is null")
}

// The service propagates a write after it returns: a fork setting read back stale must
// not be stored, the write waits until the service reports the new value.
func TestProjectPipelineSettings_ForkSettings_UpdateWaitsForAStaleRead(t *testing.T) {
	projectPipelineSettingsFastSettle(t)
	r, mock := projectPipelineSettingsTestResource(t)
	s := projectPipelineSettingsTestSchema(t)

	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateBuildGeneralSettingsArgs) (*build.PipelineGeneralSettings, error) {
			require.NotNil(t, a.NewSettings.ForkProtectionEnabled)
			assert.False(t, *a.NewSettings.ForkProtectionEnabled)
			return nil, nil
		})
	stale := projectPipelineSettingsServed(true)
	fresh := projectPipelineSettingsServed(true)
	fresh.ForkProtectionEnabled = converter.Bool(false)
	gomock.InOrder(
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(stale, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(projectPipelineSettingsSettleReads),
	)

	stateModel := projectPipelineSettingsUnknownPlan()
	stateModel.ID = types.StringValue(projectPipelineSettingsTestProject)
	for _, f := range projectPipelineSettingsFields {
		*f.model(&stateModel) = types.BoolValue(true)
	}
	plan := stateModel
	plan.ForkProtectionEnabled = types.BoolValue(false)

	req := resource.UpdateRequest{
		State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)},
		Plan:  tfsdk.Plan{Schema: s, Raw: projectPipelineSettingsRawOf(t, plan)},
	}
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: projectPipelineSettingsRawOf(t, stateModel)}}
	r.Update(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectPipelineSettingsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.ForkProtectionEnabled.ValueBool())
}

// The original value of a fork setting is put back on destroy.
func TestProjectPipelineSettings_ForkSettings_RestoredOnDelete(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)
	original := &build.PipelineGeneralSettings{IsCommentRequiredForPullRequest: converter.Bool(false), RestrictEolNodeVersions: converter.Bool(false)}
	current := &build.PipelineGeneralSettings{IsCommentRequiredForPullRequest: converter.Bool(true), RestrictEolNodeVersions: converter.Bool(false)}
	encoded, err := json.Marshal(original)
	require.NoError(t, err)

	mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(current, nil)
	mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateBuildGeneralSettingsArgs) (*build.PipelineGeneralSettings, error) {
			require.NotNil(t, a.NewSettings.IsCommentRequiredForPullRequest)
			assert.False(t, *a.NewSettings.IsCommentRequiredForPullRequest)
			assert.Nil(t, a.NewSettings.RestrictEolNodeVersions, "an unchanged setting is not sent")
			return nil, nil
		})
	diags := r.restoreSettings(context.Background(), projectPipelineSettingsTestProject,
		projectPipelineSettingsFakePrivate{projectPipelineSettingsOriginalKey: encoded})
	require.False(t, diags.HasError(), "%v", diags)
}

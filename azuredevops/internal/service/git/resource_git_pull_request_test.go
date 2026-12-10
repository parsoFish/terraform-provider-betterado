//go:build all || git

package git

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitPullRequestTestID       = 42
	gitPullRequestTestIdentity = "55555555-5555-5555-5555-555555555555"
)

func gitPullRequestTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitPullRequestResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp.Schema
}

func gitPullRequestTestRaw(t *testing.T, m gitPullRequestModel) tftypes.Value {
	t.Helper()
	s := gitPullRequestTestSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st.Raw
}

// gitPullRequestTestPlanModel is a plan for a new pull request: configured values set, every
// computed value unknown.
func gitPullRequestTestPlanModel() gitPullRequestModel {
	return gitPullRequestModel{
		ID:                    types.StringUnknown(),
		ProjectID:             types.StringValue(testProjectUUID.String()),
		RepositoryID:          types.StringValue(testRepoUUID.String()),
		PullRequestID:         types.Int64Unknown(),
		SourceBranch:          types.StringValue("feature"),
		TargetBranch:          types.StringValue("main"),
		Title:                 types.StringValue("A title"),
		Description:           types.StringNull(),
		IsDraft:               types.BoolValue(false),
		Status:                types.StringValue(gitPullRequestStatusActive),
		AutoComplete:          types.BoolValue(false),
		CompletionOptions:     types.ObjectUnknown(gitPullRequestCompletionAttrTypes),
		Labels:                types.SetUnknown(types.StringType),
		ArtifactID:            types.StringUnknown(),
		AutoCompleteSetBy:     types.ObjectUnknown(gitPullRequestIdentityAttrTypes),
		CreatedBy:             types.ObjectUnknown(gitPullRequestIdentityAttrTypes),
		CreationDate:          types.StringUnknown(),
		ClosedBy:              types.ObjectUnknown(gitPullRequestIdentityAttrTypes),
		ClosedDate:            types.StringUnknown(),
		CommitIDs:             types.ListUnknown(types.StringType),
		HasMultipleMergeBases: types.BoolUnknown(),
		LastMergeCommitID:     types.StringUnknown(),

		SourceRepositoryID:      types.StringNull(),
		MergeOptions:            types.ObjectUnknown(gitPullRequestMergeOptionsAttrTypes),
		Properties:              types.MapUnknown(types.StringType),
		WorkItemIDs:             types.SetUnknown(types.Int64Type),
		Reviewers:               types.ListUnknown(types.ObjectType{AttrTypes: gitPullRequestReviewerAttrTypes}),
		LastMergeSourceCommitID: types.StringUnknown(),
		LastMergeTargetCommitID: types.StringUnknown(),
		MergeFailureMessage:     types.StringUnknown(),
		MergeFailureType:        types.StringUnknown(),
		MergeStatus:             types.StringUnknown(),
		SupportsIterations:      types.BoolUnknown(),
	}
}

func gitPullRequestTestIdentityRef(id, name string) *webapi.IdentityRef {
	return &webapi.IdentityRef{Id: converter.String(id), DisplayName: converter.String(name), UniqueName: converter.String(name + "@example.test")}
}

// gitPullRequestTestAPI is a pull request as the service returns it.
func gitPullRequestTestAPI() *git.GitPullRequest {
	status := git.PullRequestStatusValues.Active
	merge := git.PullRequestAsyncStatusValues.Succeeded
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return &git.GitPullRequest{
		PullRequestId: converter.Int(gitPullRequestTestID),
		ArtifactId:    converter.String("vstfs:///Git/PullRequestId/p/r/42"),
		Repository: &git.GitRepository{
			Id:      &testRepoUUID,
			Project: &core.TeamProjectReference{Id: &testProjectUUID, Name: converter.String("the-project")},
		},
		SourceRefName:         converter.String("refs/heads/feature"),
		TargetRefName:         converter.String("refs/heads/main"),
		Title:                 converter.String("A title"),
		Status:                &status,
		MergeStatus:           &merge,
		CreatedBy:             gitPullRequestTestIdentityRef(gitPullRequestTestIdentity, "creator"),
		CreationDate:          &azuredevops.Time{Time: created},
		LastMergeCommit:       &git.GitCommitRef{CommitId: converter.String("aaaa")},
		LastMergeSourceCommit: &git.GitCommitRef{CommitId: converter.String("bbbb")},
		Commits:               &[]git.GitCommitRef{{CommitId: converter.String("bbbb")}, {CommitId: converter.String("cccc")}},
	}
}

// newGitPullRequestTestResource is a resource whose service holds no properties and no work item
// links; use newGitPullRequestBareTestResource to expect those reads yourself.
func newGitPullRequestTestResource(t *testing.T) (*gitPullRequestResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	r, gitMock := newGitPullRequestBareTestResource(t)
	gitMock.EXPECT().GetPullRequestProperties(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	gitMock.EXPECT().GetPullRequestWorkItemRefs(gomock.Any(), gomock.Any()).Return(&[]webapi.ResourceRef{}, nil).AnyTimes()
	return r, gitMock
}

func newGitPullRequestBareTestResource(t *testing.T) (*gitPullRequestResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	r, ok := NewGitPullRequestResource().(*gitPullRequestResource)
	require.True(t, ok)
	r.clients = &client.AggregatedClient{GitReposClient: gitMock}
	r.currentIdentityID = func(context.Context) (string, error) { return gitPullRequestTestIdentity, nil }
	r.pollInterval = time.Millisecond
	r.mergeTimeout = 200 * time.Millisecond
	r.notSetGrace = 5 * time.Millisecond
	r.settleTimeout = 200 * time.Millisecond
	return r, gitMock
}

func gitPullRequestTestIDs(m gitPullRequestModel) gitPullRequestModel {
	m.PullRequestID = types.Int64Value(gitPullRequestTestID)
	m.RepositoryID = types.StringValue(testRepoUUID.String())
	return m
}

func gitPullRequestTestObject(t *testing.T, attrs map[string]attr.Value) types.Object {
	t.Helper()
	obj, diags := types.ObjectValue(gitPullRequestCompletionAttrTypes, attrs)
	require.False(t, diags.HasError(), "%v", diags)
	return obj
}

// ---------- flatten ----------------------------------------------------------

func TestFlattenGitPullRequest_readMapsEveryField(t *testing.T) {
	pr := gitPullRequestTestAPI()
	pr.Description = converter.String("body")
	pr.IsDraft = converter.Bool(true)
	pr.AutoCompleteSetBy = gitPullRequestTestIdentityRef(gitPullRequestTestIdentity, "auto")
	pr.HasMultipleMergeBases = converter.Bool(true)
	closed := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	pr.ClosedDate = &azuredevops.Time{Time: closed}
	pr.ClosedBy = gitPullRequestTestIdentityRef(gitPullRequestTestIdentity, "closer")
	squash := git.GitPullRequestMergeStrategyValues.Squash
	pr.CompletionOptions = &git.GitPullRequestCompletionOptions{
		AutoCompleteIgnoreConfigIds: &[]int{9, 3},
		BypassPolicy:                converter.Bool(true),
		BypassReason:                converter.String("because"),
		DeleteSourceBranch:          converter.Bool(true),
		MergeCommitMessage:          converter.String("merged"),
		MergeStrategy:               &squash,
		TransitionWorkItems:         converter.Bool(true),
	}
	pr.Labels = &[]core.WebApiTagDefinition{{Name: converter.String("b")}, {Name: converter.String("a")}, {Name: converter.String("gone"), Active: converter.Bool(false)}}

	m, diags := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, pr, false)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, testRepoUUID.String()+"/42", m.ID.ValueString())
	assert.Equal(t, int64(42), m.PullRequestID.ValueInt64())
	assert.Equal(t, testProjectUUID.String(), m.ProjectID.ValueString())
	assert.Equal(t, testRepoUUID.String(), m.RepositoryID.ValueString())
	assert.Equal(t, "refs/heads/feature", m.SourceBranch.ValueString())
	assert.Equal(t, "refs/heads/main", m.TargetBranch.ValueString())
	assert.Equal(t, "A title", m.Title.ValueString())
	assert.Equal(t, "body", m.Description.ValueString())
	assert.True(t, m.IsDraft.ValueBool())
	assert.Equal(t, "active", m.Status.ValueString())
	assert.True(t, m.AutoComplete.ValueBool())
	assert.Equal(t, "vstfs:///Git/PullRequestId/p/r/42", m.ArtifactID.ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", m.CreationDate.ValueString())
	assert.Equal(t, "2026-12-02T09:30:00Z", m.ClosedDate.ValueString())
	assert.True(t, m.HasMultipleMergeBases.ValueBool())
	assert.Equal(t, "aaaa", m.LastMergeCommitID.ValueString())

	for name, obj := range map[string]types.Object{"auto_complete_set_by": m.AutoCompleteSetBy, "created_by": m.CreatedBy, "closed_by": m.ClosedBy} {
		require.False(t, obj.IsNull(), name)
		assert.Equal(t, gitPullRequestTestIdentity, obj.Attributes()["id"].(types.String).ValueString(), name)
	}
	assert.Equal(t, "creator@example.test", m.CreatedBy.Attributes()["unique_name"].(types.String).ValueString())

	var commits, labels []string
	require.False(t, m.CommitIDs.ElementsAs(context.Background(), &commits, false).HasError())
	assert.Equal(t, []string{"bbbb", "cccc"}, commits)
	require.False(t, m.Labels.ElementsAs(context.Background(), &labels, false).HasError())
	assert.ElementsMatch(t, []string{"a", "b"}, labels)

	var opts gitPullRequestCompletionModel
	require.False(t, m.CompletionOptions.As(context.Background(), &opts, basetypes.ObjectAsOptions{}).HasError())
	var ids []int64
	require.False(t, opts.AutoCompleteIgnoreConfigIDs.ElementsAs(context.Background(), &ids, false).HasError())
	assert.Equal(t, []int64{3, 9}, ids)
	assert.True(t, opts.BypassPolicy.ValueBool())
	assert.Equal(t, "because", opts.BypassReason.ValueString())
	assert.True(t, opts.DeleteSourceBranch.ValueBool())
	assert.Equal(t, "merged", opts.MergeCommitMessage.ValueString())
	assert.Equal(t, "squash", opts.MergeStrategy.ValueString())
	assert.True(t, opts.TransitionWorkItems.ValueBool())
}

func TestFlattenGitPullRequest_readOfAPlainPullRequestHasNoOptionalValues(t *testing.T) {
	m, diags := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	require.False(t, diags.HasError())
	assert.True(t, m.Description.IsNull())
	assert.False(t, m.IsDraft.ValueBool())
	assert.False(t, m.AutoComplete.ValueBool())
	assert.True(t, m.AutoCompleteSetBy.IsNull())
	assert.True(t, m.ClosedBy.IsNull())
	assert.True(t, m.ClosedDate.IsNull())
	assert.True(t, m.CompletionOptions.IsNull())
	assert.Equal(t, 0, len(m.Labels.Elements()))
	assert.False(t, m.Labels.IsNull())
}

func TestFlattenGitPullRequest_theZeroIdentityIsNobody(t *testing.T) {
	pr := gitPullRequestTestAPI()
	pr.AutoCompleteSetBy = gitPullRequestTestIdentityRef(gitPullRequestNoIdentity, "nobody")
	m, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, pr, false)
	assert.True(t, m.AutoCompleteSetBy.IsNull())
	assert.False(t, m.AutoComplete.ValueBool())
}

func TestFlattenGitPullRequest_keepsTheConfiguredSpelling(t *testing.T) {
	prev := gitPullRequestTestPlanModel()
	prev.ProjectID = types.StringValue("the-project")
	prev.RepositoryID = types.StringValue(testRepoUUID.String())
	m, _ := flattenGitPullRequest(context.Background(), prev, gitPullRequestTestAPI(), false)
	assert.Equal(t, "feature", m.SourceBranch.ValueString())
	assert.Equal(t, "main", m.TargetBranch.ValueString())
	assert.Equal(t, "the-project", m.ProjectID.ValueString(), "a project given by name stays")

	prev.SourceBranch = types.StringValue("other")
	m, _ = flattenGitPullRequest(context.Background(), prev, gitPullRequestTestAPI(), false)
	assert.Equal(t, "refs/heads/feature", m.SourceBranch.ValueString(), "a different branch is reported")
}

func TestFlattenGitPullRequest_aWriteResponseWithoutOptionsKeepsThePlan(t *testing.T) {
	prev := gitPullRequestTestPlanModel()
	prev.CompletionOptions = gitPullRequestTestObject(t, map[string]attr.Value{
		"auto_complete_ignore_config_ids": types.SetValueMust(types.Int64Type, []attr.Value{}),
		"bypass_policy":                   types.BoolValue(false),
		"bypass_reason":                   types.StringNull(),
		"delete_source_branch":            types.BoolValue(true),
		"merge_commit_message":            types.StringNull(),
		"merge_strategy":                  types.StringValue("squash"),
		"transition_work_items":           types.BoolValue(false),
	})
	written, _ := flattenGitPullRequest(context.Background(), prev, gitPullRequestTestAPI(), true)
	assert.Equal(t, prev.CompletionOptions, written.CompletionOptions)
	read, _ := flattenGitPullRequest(context.Background(), prev, gitPullRequestTestAPI(), false)
	assert.True(t, read.CompletionOptions.IsNull(), "a read without options means the service has none")
}

// ---------- config validation ------------------------------------------------

func gitPullRequestTestValidate(t *testing.T, m gitPullRequestModel) []string {
	t.Helper()
	r, _ := newGitPullRequestTestResource(t)
	resp := &resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{
		Config: tfsdk.Config{Schema: gitPullRequestTestSchema(t), Raw: gitPullRequestTestRaw(t, m)},
	}, resp)
	var out []string
	for _, e := range resp.Diagnostics.Errors() {
		out = append(out, e.Detail())
	}
	return out
}

func TestGitPullRequestValidateConfig(t *testing.T) {
	opts := func(attrs map[string]attr.Value) types.Object {
		full := map[string]attr.Value{
			"auto_complete_ignore_config_ids": types.SetNull(types.Int64Type),
			"bypass_policy":                   types.BoolNull(),
			"bypass_reason":                   types.StringNull(),
			"delete_source_branch":            types.BoolNull(),
			"merge_commit_message":            types.StringNull(),
			"merge_strategy":                  types.StringNull(),
			"transition_work_items":           types.BoolNull(),
		}
		for k, v := range attrs {
			full[k] = v
		}
		return gitPullRequestTestObject(t, full)
	}

	t.Run("a plain pull request is valid", func(t *testing.T) {
		assert.Empty(t, gitPullRequestTestValidate(t, gitPullRequestTestPlanModel()))
	})
	t.Run("a bypass reason needs bypass_policy", func(t *testing.T) {
		m := gitPullRequestTestPlanModel()
		m.CompletionOptions = opts(map[string]attr.Value{"bypass_reason": types.StringValue("urgent")})
		errs := gitPullRequestTestValidate(t, m)
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "bypass_policy = true")

		m.CompletionOptions = opts(map[string]attr.Value{"bypass_reason": types.StringValue("urgent"), "bypass_policy": types.BoolValue(false)})
		assert.Len(t, gitPullRequestTestValidate(t, m), 1)

		m.CompletionOptions = opts(map[string]attr.Value{"bypass_reason": types.StringValue("urgent"), "bypass_policy": types.BoolValue(true)})
		assert.Empty(t, gitPullRequestTestValidate(t, m))
	})
	t.Run("auto-complete needs an active pull request", func(t *testing.T) {
		m := gitPullRequestTestPlanModel()
		m.AutoComplete = types.BoolValue(true)
		assert.Empty(t, gitPullRequestTestValidate(t, m))
		m.Status = types.StringValue(gitPullRequestStatusAbandoned)
		errs := gitPullRequestTestValidate(t, m)
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "active pull request")
	})
}

func TestGitPullRequestSchema_validators(t *testing.T) {
	s := gitPullRequestTestSchema(t)
	status := s.Attributes["status"].(schema.StringAttribute)
	for value, ok := range map[string]bool{"active": true, "abandoned": true, "completed": true, "draft": false, "": false} {
		resp := gitPullRequestTestRejects(t, status.Validators, value)
		assert.Equal(t, ok, !resp, "status %q", value)
	}
	opts := s.Attributes["completion_options"].(schema.SingleNestedAttribute).Attributes["merge_strategy"].(schema.StringAttribute)
	for value, ok := range map[string]bool{"noFastForward": true, "squash": true, "rebase": true, "rebaseMerge": true, "merge": false} {
		assert.Equal(t, ok, !gitPullRequestTestRejects(t, opts.Validators, value), "merge_strategy %q", value)
	}
	title := s.Attributes["title"].(schema.StringAttribute)
	assert.True(t, gitPullRequestTestRejects(t, title.Validators, ""), "an empty title is rejected")
	assert.True(t, gitPullRequestTestRejects(t, title.Validators, string(make([]byte, gitPullRequestMaxTitleLength+1))), "a title over the limit is rejected")
	assert.False(t, gitPullRequestTestRejects(t, title.Validators, "ok"))
	description := s.Attributes["description"].(schema.StringAttribute)
	assert.True(t, gitPullRequestTestRejects(t, description.Validators, string(make([]byte, gitPullRequestMaxDescriptionLength+1))))
	assert.False(t, gitPullRequestTestRejects(t, description.Validators, "ok"))
}

// ---------- plan modifiers ---------------------------------------------------

func TestGitPullRequestBranchRequiresReplace(t *testing.T) {
	s := gitPullRequestTestSchema(t)
	mods := s.Attributes["source_branch"].(schema.StringAttribute).PlanModifiers
	require.Len(t, mods, 1)
	run := func(plan, state string) bool {
		resp := &planmodifier.StringResponse{}
		mods[0].PlanModifyString(context.Background(), planmodifier.StringRequest{
			PlanValue:  types.StringValue(plan),
			StateValue: types.StringValue(state),
			Plan:       tfsdk.Plan{Raw: tftypes.NewValue(tftypes.String, plan)},
			State:      tfsdk.State{Raw: tftypes.NewValue(tftypes.String, state)},
		}, resp)
		return resp.RequiresReplace
	}
	assert.False(t, run("feature", "refs/heads/feature"), "short and full spelling are one branch")
	assert.False(t, run("refs/heads/feature", "feature"))
	assert.True(t, run("other", "refs/heads/feature"))
}

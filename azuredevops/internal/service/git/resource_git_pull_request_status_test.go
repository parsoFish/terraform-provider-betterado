//go:build all || git

package git

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const gitPullRequestStatusTestPR = 7

func gitPullRequestStatusTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&gitPullRequestStatusResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp
}

func newGitPullRequestStatusTestResource(t *testing.T) (*gitPullRequestStatusResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	gitMock := gitPullRequestStatusTestMock(t)
	r, ok := NewGitPullRequestStatusResource().(*gitPullRequestStatusResource)
	require.True(t, ok)
	r.clients = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	return r, gitMock
}

// gitPullRequestStatusTestModel is a model as the plan (statusID 0) or the state holds it.
func gitPullRequestStatusTestModel(statusID int64, state, description string) gitPullRequestStatusModel {
	m := gitPullRequestStatusModel{
		ID:            types.StringUnknown(),
		ProjectID:     types.StringValue(gitPullRequestStatusTestProject),
		RepositoryID:  types.StringValue(gitPullRequestStatusTestRepo),
		PullRequestID: types.Int64Value(gitPullRequestStatusTestPR),
		IterationID:   types.Int64Null(),
		ContextName:   types.StringValue("ci"),
		ContextGenre:  types.StringValue("build"),
		State:         types.StringValue(state),
		Description:   types.StringValue(description),
		TargetURL:     types.StringNull(),
		StatusID:      types.Int64Unknown(),
		CreatedBy:     types.ObjectUnknown(gitPullRequestIdentityAttrTypes),
		CreationDate:  types.StringUnknown(),
		UpdatedDate:   types.StringUnknown(),
	}
	if statusID > 0 {
		m.StatusID = types.Int64Value(statusID)
		m.ID = types.StringValue(gitPullRequestStatusTestRef(int(statusID)).String())
		m.CreatedBy = types.ObjectNull(gitPullRequestIdentityAttrTypes)
		m.CreationDate = types.StringValue("2026-01-02T03:04:05Z")
		m.UpdatedDate = types.StringValue("2026-01-02T03:04:05Z")
	}
	return m
}

func gitPullRequestStatusTestRef(statusID int) gitPullRequestStatusRef {
	return gitPullRequestStatusRef{
		project: gitPullRequestStatusTestProject, repo: gitPullRequestStatusTestRepo,
		pullRequestID: gitPullRequestStatusTestPR, statusID: statusID,
	}
}

func gitPullRequestStatusTestAPI(id int, state git.GitStatusState, description string) *git.GitPullRequestStatus {
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	return &git.GitPullRequestStatus{
		Id:           &id,
		State:        &state,
		Description:  converter.String(description),
		Context:      &git.GitStatusContext{Name: converter.String("ci"), Genre: converter.String("build")},
		CreatedBy:    &webapi.IdentityRef{Id: converter.String(gitPullRequestStatusTestGUID), DisplayName: converter.String("Ann")},
		CreationDate: &created,
		UpdatedDate:  &created,
	}
}

func gitPullRequestStatusTestPlan(t *testing.T, m gitPullRequestStatusModel) tfsdk.Plan {
	t.Helper()
	s := gitPullRequestStatusTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func gitPullRequestStatusTestState(t *testing.T, m gitPullRequestStatusModel) tfsdk.State {
	t.Helper()
	s := gitPullRequestStatusTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func gitPullRequestStatusTestCreate(t *testing.T, r *gitPullRequestStatusResource, plan gitPullRequestStatusModel) *resource.CreateResponse {
	t.Helper()
	s := gitPullRequestStatusTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestStatusTestPlan(t, plan)}, resp)
	return resp
}

func TestGitPullRequestStatusSchema_isValid(t *testing.T) {
	resp := gitPullRequestStatusTestSchema(t)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"project_id", "repository_id", "pull_request_id", "context_name", "state"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), "%s is required", name)
	}
	for _, name := range []string{"iteration_id", "context_genre", "description", "target_url"} {
		assert.True(t, resp.Schema.Attributes[name].IsOptional(), "%s is optional", name)
	}
	for _, name := range []string{"status_id", "created_by", "creation_date", "updated_date"} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is read-only", name)
	}
}

func TestGitPullRequestStatusCreate_buildsTheStateFromTheWrite(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	var sent git.CreatePullRequestStatusArgs
	// No read is expected: a read straight after the write can still show nothing.
	gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestStatusArgs) (*git.GitPullRequestStatus, error) {
			sent = args
			return gitPullRequestStatusTestAPI(5, git.GitStatusStateValues.Pending, "building"), nil
		},
	)

	plan := gitPullRequestStatusTestModel(0, "pending", "building")
	plan.TargetURL = types.StringValue("https://example.test/b/1")
	resp := gitPullRequestStatusTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitPullRequestStatusTestProject, *sent.Project)
	assert.Equal(t, gitPullRequestStatusTestRepo, *sent.RepositoryId)
	assert.Equal(t, gitPullRequestStatusTestPR, *sent.PullRequestId)
	assert.Equal(t, "ci", *sent.Status.Context.Name)
	assert.Equal(t, "build", *sent.Status.Context.Genre)
	assert.Equal(t, git.GitStatusStateValues.Pending, *sent.Status.State)
	assert.Equal(t, "building", *sent.Status.Description)
	assert.Equal(t, "https://example.test/b/1", *sent.Status.TargetUrl)
	assert.Nil(t, sent.Status.IterationId, "a status of the pull request as a whole names no iteration")

	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(5), got.StatusID.ValueInt64())
	assert.Equal(t, gitPullRequestStatusTestRef(5).String(), got.ID.ValueString())
	assert.Equal(t, "pending", got.State.ValueString())
	assert.Equal(t, "Ann", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.CreationDate.ValueString())
	assert.Equal(t, "https://example.test/b/1", got.TargetURL.ValueString(), "the target URL the write left out is the one planned")
	assert.True(t, got.IterationID.IsNull())
}

func TestGitPullRequestStatusCreate_sendsTheIteration(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	var sent git.CreatePullRequestStatusArgs
	gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestStatusArgs) (*git.GitPullRequestStatus, error) {
			sent = args
			// The answer leaves the iteration out: the planned one stays.
			return gitPullRequestStatusTestAPI(5, git.GitStatusStateValues.Pending, "building"), nil
		},
	)
	plan := gitPullRequestStatusTestModel(0, "pending", "building")
	plan.IterationID = types.Int64Value(2)
	resp := gitPullRequestStatusTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 2, *sent.Status.IterationId)
	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.IterationID.ValueInt64())
}

func TestGitPullRequestStatusCreate_leavesWhatWasNotConfiguredNull(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	var sent git.CreatePullRequestStatusArgs
	gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestStatusArgs) (*git.GitPullRequestStatus, error) {
			sent = args
			return gitPullRequestStatusTestAPI(5, git.GitStatusStateValues.Succeeded, ""), nil
		},
	)

	plan := gitPullRequestStatusTestModel(0, "succeeded", "")
	plan.Description, plan.ContextGenre = types.StringNull(), types.StringNull()
	resp := gitPullRequestStatusTestCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.Status.Description)
	assert.Nil(t, sent.Status.Context.Genre)
	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Description.IsNull())
	assert.True(t, got.TargetURL.IsNull())
}

func TestGitPullRequestStatusCreate_failuresAreErrors(t *testing.T) {
	for name, answer := range map[string]struct {
		status *git.GitPullRequestStatus
		err    error
	}{
		"the write fails":      {nil, gitPullRequestStatusTestServerError},
		"no status comes back": {nil, nil},
		"the status has no id": {&git.GitPullRequestStatus{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestStatusTestResource(t)
			gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).Return(answer.status, answer.err)
			resp := gitPullRequestStatusTestCreate(t, r, gitPullRequestStatusTestModel(0, "pending", "d"))
			require.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "nothing is stored for a status that was not created")
		})
	}
}

func TestGitPullRequestStatusUpdate_followsTheStatusTheServiceAnswersWith(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).
		Return(gitPullRequestStatusTestAPI(6, git.GitStatusStateValues.Succeeded, "done"), nil)
	// The replaced status goes; no read is made, so a stale one cannot reach the state.
	gitMock.EXPECT().DeletePullRequestStatus(gomock.Any(), git.DeletePullRequestStatusArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
		PullRequestId: converter.Int(gitPullRequestStatusTestPR), StatusId: converter.Int(5),
	}).Return(nil)

	prior := gitPullRequestStatusTestModel(5, "pending", "building")
	resp := &resource.UpdateResponse{State: gitPullRequestStatusTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  gitPullRequestStatusTestPlan(t, gitPullRequestStatusTestModel(0, "succeeded", "done")),
		State: gitPullRequestStatusTestState(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(6), got.StatusID.ValueInt64())
	assert.Equal(t, gitPullRequestStatusTestRef(6).String(), got.ID.ValueString())
	assert.Equal(t, "succeeded", got.State.ValueString())
	assert.Equal(t, "done", got.Description.ValueString())
}

func TestGitPullRequestStatusUpdate_keepsTheStatusWhenTheServiceUpdatesInPlace(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	// No delete is expected: the answer is the status that was there.
	gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).
		Return(gitPullRequestStatusTestAPI(5, git.GitStatusStateValues.Failed, "broke"), nil)

	prior := gitPullRequestStatusTestModel(5, "pending", "building")
	resp := &resource.UpdateResponse{State: gitPullRequestStatusTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  gitPullRequestStatusTestPlan(t, gitPullRequestStatusTestModel(0, "failed", "broke")),
		State: gitPullRequestStatusTestState(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(5), got.StatusID.ValueInt64())
	assert.Equal(t, "failed", got.State.ValueString())
}

func TestGitPullRequestStatusUpdate_aStatusThatCannotBeReplacedIsAnErrorThatKeepsTheNewOne(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	gitMock.EXPECT().CreatePullRequestStatus(gomock.Any(), gomock.Any()).
		Return(gitPullRequestStatusTestAPI(6, git.GitStatusStateValues.Succeeded, "done"), nil)
	gitMock.EXPECT().DeletePullRequestStatus(gomock.Any(), gomock.Any()).Return(gitPullRequestStatusTestServerError)

	prior := gitPullRequestStatusTestModel(5, "pending", "building")
	resp := &resource.UpdateResponse{State: gitPullRequestStatusTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  gitPullRequestStatusTestPlan(t, gitPullRequestStatusTestModel(0, "succeeded", "done")),
		State: gitPullRequestStatusTestState(t, prior),
	}, resp)
	require.True(t, resp.Diagnostics.HasError())

	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(6), got.StatusID.ValueInt64(), "the status that was written is tracked")
}

func TestGitPullRequestStatusRead_mapsTheStatus(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	api := gitPullRequestStatusTestAPI(5, git.GitStatusStateValues.Error, "changed outside")
	api.IterationId = converter.Int(3)
	gitMock.EXPECT().GetPullRequestStatus(gomock.Any(), git.GetPullRequestStatusArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
		PullRequestId: converter.Int(gitPullRequestStatusTestPR), StatusId: converter.Int(5),
	}).Return(api, nil)

	prior := gitPullRequestStatusTestModel(5, "pending", "building")
	resp := &resource.ReadResponse{State: gitPullRequestStatusTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestStatusTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "error", got.State.ValueString())
	assert.Equal(t, "changed outside", got.Description.ValueString())
	assert.Equal(t, "ci", got.ContextName.ValueString())
	assert.Equal(t, "build", got.ContextGenre.ValueString())
	assert.Equal(t, int64(3), got.IterationID.ValueInt64())
}

func TestGitPullRequestStatusRead_anIterationTheServiceDoesNotReportIsNull(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	api := gitPullRequestStatusTestAPI(5, git.GitStatusStateValues.Pending, "building")
	api.IterationId = converter.Int(0)
	gitMock.EXPECT().GetPullRequestStatus(gomock.Any(), gomock.Any()).Return(api, nil)

	prior := gitPullRequestStatusTestModel(5, "pending", "building")
	prior.IterationID = types.Int64Value(1)
	resp := &resource.ReadResponse{State: gitPullRequestStatusTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestStatusTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.IterationID.IsNull(), "a read reports what the service holds")
}

func TestGitPullRequestStatusRead_aDeletedStatusLeavesTheState(t *testing.T) {
	for name, answer := range map[string]struct {
		status *git.GitPullRequestStatus
		err    error
	}{
		"404":             {nil, gitPullRequestStatusTestHTTP(404)},
		"an empty answer": {&git.GitPullRequestStatus{}, nil},
		"no answer":       {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestStatusTestResource(t)
			gitMock.EXPECT().GetPullRequestStatus(gomock.Any(), gomock.Any()).Return(answer.status, answer.err)
			prior := gitPullRequestStatusTestModel(5, "pending", "building")
			resp := &resource.ReadResponse{State: gitPullRequestStatusTestState(t, prior)}
			r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestStatusTestState(t, prior)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

func TestGitPullRequestStatusRead_otherErrorsAreErrors(t *testing.T) {
	r, gitMock := newGitPullRequestStatusTestResource(t)
	gitMock.EXPECT().GetPullRequestStatus(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestServerError)
	prior := gitPullRequestStatusTestModel(5, "pending", "building")
	resp := &resource.ReadResponse{State: gitPullRequestStatusTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestStatusTestState(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a failed read does not drop the resource")
}

func TestGitPullRequestStatusDelete(t *testing.T) {
	for name, answer := range map[string]struct {
		err     error
		wantErr bool
	}{
		"deletes":               {nil, false},
		"a status already gone": {gitPullRequestStatusTestHTTP(404), false},
		"another failure":       {gitPullRequestStatusTestServerError, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestStatusTestResource(t)
			gitMock.EXPECT().DeletePullRequestStatus(gomock.Any(), gomock.Any()).Return(answer.err)
			prior := gitPullRequestStatusTestModel(5, "pending", "building")
			resp := &resource.DeleteResponse{State: gitPullRequestStatusTestState(t, prior)}
			r.Delete(context.Background(), resource.DeleteRequest{State: gitPullRequestStatusTestState(t, prior)}, resp)
			assert.Equal(t, answer.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestParseGitPullRequestStatusImportID(t *testing.T) {
	ref, err := parseGitPullRequestStatusImportID("proj/repo/7/5")
	require.NoError(t, err)
	assert.Equal(t, gitPullRequestStatusRef{project: "proj", repo: "repo", pullRequestID: 7, statusID: 5}, ref)
	assert.Equal(t, "proj/repo/7/5", ref.String())

	for _, bad := range []string{"", "proj/repo/7", "proj/repo/7/5/1", "proj/repo/x/5", "proj/repo/7/0", "proj/repo/7/-1", "/repo/7/5", "proj//7/5"} {
		_, err := parseGitPullRequestStatusImportID(bad)
		assert.Error(t, err, bad)
	}
}

func TestGitPullRequestStatusImportState_rejectsAMalformedID(t *testing.T) {
	r, _ := newGitPullRequestStatusTestResource(t)
	s := gitPullRequestStatusTestSchema(t).Schema
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "not-an-id"}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "proj/repo/7/5"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

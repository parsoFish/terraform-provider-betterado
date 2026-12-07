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

const (
	gitPullRequestIterationStatusTestPR        = 7
	gitPullRequestIterationStatusTestIteration = 2
)

func gitPullRequestIterationStatusTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&gitPullRequestIterationStatusResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp
}

func newGitPullRequestIterationStatusTestResource(t *testing.T) (*gitPullRequestIterationStatusResource, *azdosdkmocks.MockGitClient) {
	t.Helper()
	gitMock := azdosdkmocks.NewMockGitClient(gomock.NewController(t))
	r, ok := NewGitPullRequestIterationStatusResource().(*gitPullRequestIterationStatusResource)
	require.True(t, ok)
	r.clients = &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}
	return r, gitMock
}

// gitPullRequestIterationStatusTestModel is a model as the plan or the state holds it.
func gitPullRequestIterationStatusTestModel(statusID int64, state, description string) gitPullRequestIterationStatusModel {
	m := gitPullRequestIterationStatusModel{
		ID:            types.StringUnknown(),
		ProjectID:     types.StringValue(gitReadOnlyTestProject),
		RepositoryID:  types.StringValue(gitReadOnlyTestRepo),
		PullRequestID: types.Int64Value(gitPullRequestIterationStatusTestPR),
		IterationID:   types.Int64Value(gitPullRequestIterationStatusTestIteration),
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
		m.ID = types.StringValue(gitPullRequestIterationStatusTestRef(int(statusID)).String())
		m.CreatedBy = types.ObjectNull(gitPullRequestIdentityAttrTypes)
		m.CreationDate = types.StringValue("2026-01-02T03:04:05Z")
		m.UpdatedDate = types.StringValue("2026-01-02T03:04:05Z")
	}
	return m
}

func gitPullRequestIterationStatusTestRef(statusID int) gitPullRequestIterationStatusRef {
	return gitPullRequestIterationStatusRef{
		project: gitReadOnlyTestProject, repo: gitReadOnlyTestRepo,
		pullRequestID: gitPullRequestIterationStatusTestPR, iterationID: gitPullRequestIterationStatusTestIteration, statusID: statusID,
	}
}

func gitPullRequestIterationStatusTestAPI(id int, state git.GitStatusState, description string) *git.GitPullRequestStatus {
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	return &git.GitPullRequestStatus{
		Id:           &id,
		State:        &state,
		Description:  converter.String(description),
		Context:      &git.GitStatusContext{Name: converter.String("ci"), Genre: converter.String("build")},
		CreatedBy:    &webapi.IdentityRef{Id: converter.String("44444444-4444-4444-4444-444444444444"), DisplayName: converter.String("Ann")},
		CreationDate: &created,
		UpdatedDate:  &created,
		IterationId:  converter.Int(gitPullRequestIterationStatusTestIteration),
	}
}

func gitPullRequestIterationStatusTestPlan(t *testing.T, m gitPullRequestIterationStatusModel) tfsdk.Plan {
	t.Helper()
	s := gitPullRequestIterationStatusTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func gitPullRequestIterationStatusTestState(t *testing.T, m gitPullRequestIterationStatusModel) tfsdk.State {
	t.Helper()
	s := gitPullRequestIterationStatusTestSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func TestGitPullRequestIterationStatusSchema_isValid(t *testing.T) {
	resp := gitPullRequestIterationStatusTestSchema(t)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"project_id", "repository_id", "pull_request_id", "iteration_id", "context_name", "state"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), "%s is required", name)
	}
	for _, name := range []string{"context_genre", "description", "target_url"} {
		assert.True(t, resp.Schema.Attributes[name].IsOptional(), "%s is optional", name)
	}
	for _, name := range []string{"status_id", "created_by", "creation_date", "updated_date"} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is read-only", name)
	}
}

func TestGitPullRequestIterationStatusCreate_buildsTheStateFromTheWrite(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	var sent git.CreatePullRequestIterationStatusArgs
	// No read is expected: a read straight after the write can still show nothing.
	gitMock.EXPECT().CreatePullRequestIterationStatus(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestIterationStatusArgs) (*git.GitPullRequestStatus, error) {
			sent = args
			return gitPullRequestIterationStatusTestAPI(5, git.GitStatusStateValues.Pending, "building"), nil
		},
	)

	plan := gitPullRequestIterationStatusTestModel(0, "pending", "building")
	plan.TargetURL = types.StringValue("https://example.test/b/1")
	s := gitPullRequestIterationStatusTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestIterationStatusTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitReadOnlyTestProject, *sent.Project)
	assert.Equal(t, gitReadOnlyTestRepo, *sent.RepositoryId)
	assert.Equal(t, gitPullRequestIterationStatusTestPR, *sent.PullRequestId)
	assert.Equal(t, gitPullRequestIterationStatusTestIteration, *sent.IterationId)
	assert.Equal(t, "ci", *sent.Status.Context.Name)
	assert.Equal(t, "build", *sent.Status.Context.Genre)
	assert.Equal(t, git.GitStatusStateValues.Pending, *sent.Status.State)
	assert.Equal(t, "building", *sent.Status.Description)
	assert.Equal(t, "https://example.test/b/1", *sent.Status.TargetUrl)

	var got gitPullRequestIterationStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(5), got.StatusID.ValueInt64())
	assert.Equal(t, gitPullRequestIterationStatusTestRef(5).String(), got.ID.ValueString())
	assert.Equal(t, "pending", got.State.ValueString())
	assert.Equal(t, "Ann", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.CreationDate.ValueString())
	assert.Equal(t, "https://example.test/b/1", got.TargetURL.ValueString(), "the target URL the write left out is the one planned")
}

func TestGitPullRequestIterationStatusCreate_leavesWhatWasNotConfiguredNull(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	var sent git.CreatePullRequestIterationStatusArgs
	gitMock.EXPECT().CreatePullRequestIterationStatus(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.CreatePullRequestIterationStatusArgs) (*git.GitPullRequestStatus, error) {
			sent = args
			return gitPullRequestIterationStatusTestAPI(5, git.GitStatusStateValues.Succeeded, ""), nil
		},
	)

	plan := gitPullRequestIterationStatusTestModel(0, "succeeded", "")
	plan.Description, plan.ContextGenre = types.StringNull(), types.StringNull()
	s := gitPullRequestIterationStatusTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestIterationStatusTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.Status.Description)
	assert.Nil(t, sent.Status.Context.Genre)
	var got gitPullRequestIterationStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Description.IsNull())
	assert.True(t, got.TargetURL.IsNull())
}

func TestGitPullRequestIterationStatusCreate_failuresAreErrors(t *testing.T) {
	for name, answer := range map[string]struct {
		status *git.GitPullRequestStatus
		err    error
	}{
		"the write fails":      {nil, gitReadOnlyTestServerError},
		"no status comes back": {nil, nil},
		"the status has no id": {&git.GitPullRequestStatus{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestIterationStatusTestResource(t)
			gitMock.EXPECT().CreatePullRequestIterationStatus(gomock.Any(), gomock.Any()).Return(answer.status, answer.err)
			s := gitPullRequestIterationStatusTestSchema(t).Schema
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
			r.Create(context.Background(), resource.CreateRequest{Plan: gitPullRequestIterationStatusTestPlan(t, gitPullRequestIterationStatusTestModel(0, "pending", "d"))}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull(), "nothing is stored for a status that was not created")
		})
	}
}

func TestGitPullRequestIterationStatusUpdate_followsTheStatusTheServiceAnswersWith(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	gitMock.EXPECT().CreatePullRequestIterationStatus(gomock.Any(), gomock.Any()).
		Return(gitPullRequestIterationStatusTestAPI(6, git.GitStatusStateValues.Succeeded, "done"), nil)
	// The replaced status goes; no read is made.
	gitMock.EXPECT().DeletePullRequestIterationStatus(gomock.Any(), git.DeletePullRequestIterationStatusArgs{
		Project: converter.String(gitReadOnlyTestProject), RepositoryId: converter.String(gitReadOnlyTestRepo),
		PullRequestId: converter.Int(gitPullRequestIterationStatusTestPR), IterationId: converter.Int(gitPullRequestIterationStatusTestIteration),
		StatusId: converter.Int(5),
	}).Return(nil)

	prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
	resp := &resource.UpdateResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  gitPullRequestIterationStatusTestPlan(t, gitPullRequestIterationStatusTestModel(0, "succeeded", "done")),
		State: gitPullRequestIterationStatusTestState(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestIterationStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(6), got.StatusID.ValueInt64())
	assert.Equal(t, gitPullRequestIterationStatusTestRef(6).String(), got.ID.ValueString())
	assert.Equal(t, "succeeded", got.State.ValueString())
	assert.Equal(t, "done", got.Description.ValueString())
}

func TestGitPullRequestIterationStatusUpdate_keepsTheStatusWhenTheServiceUpdatesInPlace(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	// No delete is expected: the answer is the status that was there.
	gitMock.EXPECT().CreatePullRequestIterationStatus(gomock.Any(), gomock.Any()).
		Return(gitPullRequestIterationStatusTestAPI(5, git.GitStatusStateValues.Failed, "broke"), nil)

	prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
	resp := &resource.UpdateResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  gitPullRequestIterationStatusTestPlan(t, gitPullRequestIterationStatusTestModel(0, "failed", "broke")),
		State: gitPullRequestIterationStatusTestState(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestIterationStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(5), got.StatusID.ValueInt64())
	assert.Equal(t, "failed", got.State.ValueString())
}

func TestGitPullRequestIterationStatusUpdate_aStatusThatCannotBeReplacedIsAnErrorThatKeepsTheNewOne(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	gitMock.EXPECT().CreatePullRequestIterationStatus(gomock.Any(), gomock.Any()).
		Return(gitPullRequestIterationStatusTestAPI(6, git.GitStatusStateValues.Succeeded, "done"), nil)
	gitMock.EXPECT().DeletePullRequestIterationStatus(gomock.Any(), gomock.Any()).Return(gitReadOnlyTestServerError)

	prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
	resp := &resource.UpdateResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  gitPullRequestIterationStatusTestPlan(t, gitPullRequestIterationStatusTestModel(0, "succeeded", "done")),
		State: gitPullRequestIterationStatusTestState(t, prior),
	}, resp)
	require.True(t, resp.Diagnostics.HasError())

	var got gitPullRequestIterationStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(6), got.StatusID.ValueInt64(), "the status that was written is tracked")
}

func TestGitPullRequestIterationStatusRead_mapsTheStatus(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	gitMock.EXPECT().GetPullRequestIterationStatus(gomock.Any(), git.GetPullRequestIterationStatusArgs{
		Project: converter.String(gitReadOnlyTestProject), RepositoryId: converter.String(gitReadOnlyTestRepo),
		PullRequestId: converter.Int(gitPullRequestIterationStatusTestPR), IterationId: converter.Int(gitPullRequestIterationStatusTestIteration),
		StatusId: converter.Int(5),
	}).Return(gitPullRequestIterationStatusTestAPI(5, git.GitStatusStateValues.Error, "changed outside"), nil)

	prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
	resp := &resource.ReadResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestIterationStatusTestState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitPullRequestIterationStatusModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "error", got.State.ValueString())
	assert.Equal(t, "changed outside", got.Description.ValueString())
	assert.Equal(t, "ci", got.ContextName.ValueString())
	assert.Equal(t, "build", got.ContextGenre.ValueString())
}

func TestGitPullRequestIterationStatusRead_aDeletedStatusLeavesTheState(t *testing.T) {
	for name, answer := range map[string]struct {
		status *git.GitPullRequestStatus
		err    error
	}{
		"404":             {nil, gitReadOnlyTestStatus(404)},
		"an empty answer": {&git.GitPullRequestStatus{}, nil},
		"no answer":       {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestIterationStatusTestResource(t)
			gitMock.EXPECT().GetPullRequestIterationStatus(gomock.Any(), gomock.Any()).Return(answer.status, answer.err)
			prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
			resp := &resource.ReadResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
			r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestIterationStatusTestState(t, prior)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

func TestGitPullRequestIterationStatusRead_otherErrorsAreErrors(t *testing.T) {
	r, gitMock := newGitPullRequestIterationStatusTestResource(t)
	gitMock.EXPECT().GetPullRequestIterationStatus(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestServerError)
	prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
	resp := &resource.ReadResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
	r.Read(context.Background(), resource.ReadRequest{State: gitPullRequestIterationStatusTestState(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a failed read does not drop the resource")
}

func TestGitPullRequestIterationStatusDelete(t *testing.T) {
	for name, answer := range map[string]struct {
		err     error
		wantErr bool
	}{
		"deletes":               {nil, false},
		"a status already gone": {gitReadOnlyTestStatus(404), false},
		"another failure":       {gitReadOnlyTestServerError, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, gitMock := newGitPullRequestIterationStatusTestResource(t)
			gitMock.EXPECT().DeletePullRequestIterationStatus(gomock.Any(), gomock.Any()).Return(answer.err)
			prior := gitPullRequestIterationStatusTestModel(5, "pending", "building")
			resp := &resource.DeleteResponse{State: gitPullRequestIterationStatusTestState(t, prior)}
			r.Delete(context.Background(), resource.DeleteRequest{State: gitPullRequestIterationStatusTestState(t, prior)}, resp)
			assert.Equal(t, answer.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestParseGitPullRequestIterationStatusImportID(t *testing.T) {
	ref, err := parseGitPullRequestIterationStatusImportID("proj/repo/7/2/5")
	require.NoError(t, err)
	assert.Equal(t, gitPullRequestIterationStatusRef{project: "proj", repo: "repo", pullRequestID: 7, iterationID: 2, statusID: 5}, ref)
	assert.Equal(t, "proj/repo/7/2/5", ref.String())

	for _, bad := range []string{"", "proj/repo/7/2", "proj/repo/7/2/5/1", "proj/repo/x/2/5", "proj/repo/7/0/5", "proj/repo/7/2/-1", "/repo/7/2/5", "proj//7/2/5"} {
		_, err := parseGitPullRequestIterationStatusImportID(bad)
		assert.Error(t, err, bad)
	}
}

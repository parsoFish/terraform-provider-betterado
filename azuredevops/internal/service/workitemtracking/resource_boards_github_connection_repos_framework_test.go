//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	boardsGithubTestRepoA = "https://github.com/octo/a"
	boardsGithubTestRepoB = "https://github.com/octo/b"
	boardsGithubTestRepoC = "https://github.com/octo/c"
)

func boardsGithubTestResource(t *testing.T) (*BoardsGithubConnectionReposResource, *azdosdkmocks.MockWorkitemtrackingClient) {
	t.Helper()
	c, mock := witMiscTestClient(t)
	return &BoardsGithubConnectionReposResource{client: c}, mock
}

func boardsGithubTestSet(urls ...string) types.Set {
	values := make([]attr.Value, 0, len(urls))
	for _, u := range urls {
		values = append(values, types.StringValue(u))
	}
	return types.SetValueMust(types.StringType, values)
}

func boardsGithubTestModel(id types.String, urls types.Set) boardsGithubConnectionReposModel {
	return boardsGithubConnectionReposModel{
		ID: id, ProjectID: types.StringValue(witMiscTestProjectID), ConnectionID: types.StringValue(witMiscTestObjectID), RepositoryURLs: urls,
	}
}

func boardsGithubTestRepos(urls ...string) *[]workitemtracking.GitHubConnectionRepoModel {
	out := make([]workitemtracking.GitHubConnectionRepoModel, 0, len(urls))
	for _, u := range urls {
		out = append(out, workitemtracking.GitHubConnectionRepoModel{GitHubRepositoryUrl: converter.String(u)})
	}
	return &out
}

func boardsGithubTestStateOf(t *testing.T, st tfsdk.State) boardsGithubConnectionReposModel {
	t.Helper()
	var m boardsGithubConnectionReposModel
	require.False(t, st.Get(context.Background(), &m).HasError())
	return m
}

func boardsGithubTestURLsOf(t *testing.T, m boardsGithubConnectionReposModel) []string {
	t.Helper()
	urls, diags := boardsGithubStrings(context.Background(), m.RepositoryURLs)
	require.False(t, diags.HasError())
	return urls
}

// expectBatch expects one batch request and returns the models it was given.
func boardsGithubTestExpectBatch(t *testing.T, mock *azdosdkmocks.MockWorkitemtrackingClient, operation string, answer *[]workitemtracking.GitHubConnectionRepoModel, err error) {
	t.Helper()
	mock.EXPECT().UpdateGithubConnectionRepos(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateGithubConnectionReposArgs) (*[]workitemtracking.GitHubConnectionRepoModel, error) {
			assert.Equal(t, witMiscTestProjectID, *args.Project)
			assert.Equal(t, uuid.MustParse(witMiscTestObjectID), *args.ConnectionId)
			assert.Equal(t, operation, *args.ReposOperationData.OperationType)
			return answer, err
		},
	)
}

func TestBoardsGithubConnectionRepos_Schema(t *testing.T) {
	s := witMiscTestResourceSchema(t, NewBoardsGithubConnectionReposResource())
	for _, name := range []string{"project_id", "connection_id", "repository_urls"} {
		assert.True(t, s.Attributes[name].IsRequired(), name)
	}
	assert.True(t, s.Attributes["id"].IsComputed())
}

// Create adds only the repositories that are not attached yet, and trusts the
// POST answer: it reads the connection once before the write and never after.
func TestBoardsGithubConnectionRepos_Create_AddsMissingOnly(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos("https://GitHub.com/octo/a/"), nil).Times(1)
	mock.EXPECT().UpdateGithubConnectionRepos(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateGithubConnectionReposArgs) (*[]workitemtracking.GitHubConnectionRepoModel, error) {
			assert.Equal(t, "add", *args.ReposOperationData.OperationType)
			require.Len(t, *args.ReposOperationData.GitHubRepositoryUrls, 1)
			assert.Equal(t, boardsGithubTestRepoB, *(*args.ReposOperationData.GitHubRepositoryUrls)[0].GitHubRepositoryUrl)
			return boardsGithubTestRepos(boardsGithubTestRepoB), nil
		},
	)

	resp := witMiscTestResourceCreate(t, r, boardsGithubTestModel(types.StringUnknown(), boardsGithubTestSet(boardsGithubTestRepoA, boardsGithubTestRepoB)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := boardsGithubTestStateOf(t, resp.State)
	assert.Equal(t, witMiscTestProjectID+"/"+witMiscTestObjectID, got.ID.ValueString())
	assert.ElementsMatch(t, []string{boardsGithubTestRepoA, boardsGithubTestRepoB}, boardsGithubTestURLsOf(t, got))
}

func TestBoardsGithubConnectionRepos_Create_AllAttachedAlreadySendsNothing(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(boardsGithubTestRepoA), nil)
	resp := witMiscTestResourceCreate(t, r, boardsGithubTestModel(types.StringUnknown(), boardsGithubTestSet(boardsGithubTestRepoA)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBoardsGithubConnectionRepos_Create_PerRepositoryErrorFails(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(), nil)
	boardsGithubTestExpectBatch(t, mock, "add", &[]workitemtracking.GitHubConnectionRepoModel{
		{GitHubRepositoryUrl: converter.String(boardsGithubTestRepoA)},
		{GitHubRepositoryUrl: converter.String(boardsGithubTestRepoB), ErrorMessage: converter.String("repository not found")},
	}, nil)

	resp := witMiscTestResourceCreate(t, r, boardsGithubTestModel(types.StringUnknown(), boardsGithubTestSet(boardsGithubTestRepoA, boardsGithubTestRepoB)))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "repository not found")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), boardsGithubTestRepoB)
	assert.True(t, resp.State.Raw.IsNull(), "nothing is recorded for a failed create")
}

func TestBoardsGithubConnectionRepos_Create_ErrorsAreReturned(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	assert.True(t, witMiscTestResourceCreate(t, r, boardsGithubTestModel(types.StringUnknown(), boardsGithubTestSet(boardsGithubTestRepoA))).Diagnostics.HasError())

	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(), nil)
	boardsGithubTestExpectBatch(t, mock, "add", nil, witMiscTestServerError())
	assert.True(t, witMiscTestResourceCreate(t, r, boardsGithubTestModel(types.StringUnknown(), boardsGithubTestSet(boardsGithubTestRepoA))).Diagnostics.HasError())
}

func TestBoardsGithubConnectionRepos_Read_KeepsManagedAttachedURLs(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	// B was detached outside Terraform; C was attached outside Terraform and stays unmanaged.
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(boardsGithubTestRepoA, boardsGithubTestRepoC), nil)

	state := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA, boardsGithubTestRepoB))
	resp := witMiscTestResourceRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{boardsGithubTestRepoA}, boardsGithubTestURLsOf(t, boardsGithubTestStateOf(t, resp.State)))
}

func TestBoardsGithubConnectionRepos_Read_AfterImportTakesEverything(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(boardsGithubTestRepoA, boardsGithubTestRepoC), nil)

	state := boardsGithubTestModel(types.StringValue("x"), types.SetNull(types.StringType))
	resp := witMiscTestResourceRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []string{boardsGithubTestRepoA, boardsGithubTestRepoC}, boardsGithubTestURLsOf(t, boardsGithubTestStateOf(t, resp.State)))
}

func TestBoardsGithubConnectionRepos_Read_NotFoundAndOtherErrors(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	resp := witMiscTestResourceRead(t, r, boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA)))
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a connection that is gone takes the resource with it")

	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())
	resp = witMiscTestResourceRead(t, r, boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA)))
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

// The service answers 500 (not 404) for a connection that does not exist.
func boardsGithubTestConnectionGone() error {
	return azuredevops.WrappedError{
		StatusCode: converter.Int(500),
		TypeKey:    converter.String("GitHubBoardsConnectionDoesNotExistException"),
		Message:    converter.String("VS402656: The connection does not exist or has already been removed."),
	}
}

func TestBoardsGithubConnectionRepos_ConnectionGoneIsDetectedByTypeKey(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(nil, boardsGithubTestConnectionGone()).Times(2)

	state := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA))
	read := witMiscTestResourceRead(t, r, state)
	assert.False(t, read.Diagnostics.HasError())
	assert.True(t, read.State.Raw.IsNull())
	assert.False(t, witMiscTestResourceDelete(t, r, state).Diagnostics.HasError())

	assert.True(t, boardsGithubConnectionGone(witMiscTestNotFound()))
	assert.False(t, boardsGithubConnectionGone(witMiscTestServerError()), "any other 500 is a real error")
}

func TestBoardsGithubConnectionRepos_Read_AllDetachedLeavesEmptySetForPlan(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(), nil)
	resp := witMiscTestResourceRead(t, r, boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA)))
	require.False(t, resp.Diagnostics.HasError())
	assert.Empty(t, boardsGithubTestURLsOf(t, boardsGithubTestStateOf(t, resp.State)), "the plan re-adds what drifted away")
}

func TestBoardsGithubConnectionRepos_Update_AddsThenRemoves(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	var order []string
	mock.EXPECT().UpdateGithubConnectionRepos(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateGithubConnectionReposArgs) (*[]workitemtracking.GitHubConnectionRepoModel, error) {
			op := *args.ReposOperationData.OperationType
			order = append(order, op)
			require.Len(t, *args.ReposOperationData.GitHubRepositoryUrls, 1)
			url := *(*args.ReposOperationData.GitHubRepositoryUrls)[0].GitHubRepositoryUrl
			if op == "add" {
				assert.Equal(t, boardsGithubTestRepoC, url)
			} else {
				assert.Equal(t, boardsGithubTestRepoA, url)
			}
			return boardsGithubTestRepos(url), nil
		},
	).Times(2)

	state := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA, boardsGithubTestRepoB))
	plan := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoB, boardsGithubTestRepoC))
	resp := witMiscTestResourceUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"add", "remove"}, order, "a failed add must leave the old set in place")
	assert.ElementsMatch(t, []string{boardsGithubTestRepoB, boardsGithubTestRepoC}, boardsGithubTestURLsOf(t, boardsGithubTestStateOf(t, resp.State)))
}

func TestBoardsGithubConnectionRepos_Update_FailedAddStopsBeforeRemove(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	boardsGithubTestExpectBatch(t, mock, "add", nil, witMiscTestServerError()) // only one call is expected
	state := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA))
	plan := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoB))
	assert.True(t, witMiscTestResourceUpdate(t, r, state, plan).Diagnostics.HasError())
}

func TestBoardsGithubConnectionRepos_Delete_DetachesWhatIsStillAttached(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(boardsGithubTestRepoA, boardsGithubTestRepoC), nil)
	mock.EXPECT().UpdateGithubConnectionRepos(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.UpdateGithubConnectionReposArgs) (*[]workitemtracking.GitHubConnectionRepoModel, error) {
			assert.Equal(t, "remove", *args.ReposOperationData.OperationType)
			require.Len(t, *args.ReposOperationData.GitHubRepositoryUrls, 1, "B is already gone and C is not managed")
			assert.Equal(t, boardsGithubTestRepoA, *(*args.ReposOperationData.GitHubRepositoryUrls)[0].GitHubRepositoryUrl)
			return boardsGithubTestRepos(boardsGithubTestRepoA), nil
		},
	)
	state := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA, boardsGithubTestRepoB))
	assert.False(t, witMiscTestResourceDelete(t, r, state).Diagnostics.HasError())
}

func TestBoardsGithubConnectionRepos_Delete_GoneConnectionAndErrors(t *testing.T) {
	r, mock := boardsGithubTestResource(t)
	state := boardsGithubTestModel(types.StringValue("x"), boardsGithubTestSet(boardsGithubTestRepoA))

	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(nil, witMiscTestNotFound())
	assert.False(t, witMiscTestResourceDelete(t, r, state).Diagnostics.HasError())

	mock.EXPECT().GetGithubConnectionRepositories(gomock.Any(), gomock.Any()).Return(boardsGithubTestRepos(boardsGithubTestRepoA), nil)
	boardsGithubTestExpectBatch(t, mock, "remove", nil, witMiscTestServerError())
	assert.True(t, witMiscTestResourceDelete(t, r, state).Diagnostics.HasError())
}

func TestBoardsGithubConnectionRepos_Import(t *testing.T) {
	do := func(id string) resource.ImportStateResponse {
		r := &BoardsGithubConnectionReposResource{}
		sch := witMiscTestSchemaResponse(t, r)
		resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		return resp
	}
	resp := do(witMiscTestProjectID + "/" + witMiscTestObjectID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := boardsGithubTestStateOf(t, resp.State)
	assert.Equal(t, witMiscTestProjectID, got.ProjectID.ValueString())
	assert.Equal(t, witMiscTestObjectID, got.ConnectionID.ValueString())
	assert.True(t, got.RepositoryURLs.IsNull())

	for _, bad := range []string{"", "x", witMiscTestProjectID, witMiscTestProjectID + "/", "proj/" + witMiscTestObjectID} {
		assert.True(t, do(bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestBoardsGithubRepoKey(t *testing.T) {
	assert.Equal(t, boardsGithubRepoKey("https://github.com/octo/a"), boardsGithubRepoKey(" https://GitHub.com/Octo/A/ "))
	assert.NotEqual(t, boardsGithubRepoKey("https://github.com/octo/a"), boardsGithubRepoKey("https://github.com/octo/b"))
}

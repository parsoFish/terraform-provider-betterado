//go:build all || git

package git

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitCommitTestChange(changeType, path, objectID, originalObjectID, originalPath string, isFolder bool) interface{} {
	item := map[string]interface{}{"path": path, "isFolder": isFolder, "gitObjectType": "blob", "objectId": objectID, "originalObjectId": originalObjectID}
	change := map[string]interface{}{"changeType": changeType, "item": item}
	if originalPath != "" {
		change["originalPath"] = originalPath
	}
	return change
}

func TestGitCommitChangesDataSource_readPagesUntilEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	counts := git.ChangeCountDictionary{"Add": 1, "Rename": 1}
	page1 := []interface{}{
		gitCommitTestChange("add", "/a.txt", "new1", "", "", false),
		gitCommitTestChange("rename", "/b.txt", "new2", "old2", "/old-b.txt", false),
	}
	gitMock.EXPECT().GetChanges(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetChangesArgs) (*git.GitCommitChanges, error) {
		assert.Equal(t, gitCommitTestCommit, *a.CommitId)
		assert.Equal(t, gitCommitTestRepo, *a.RepositoryId)
		switch *a.Skip {
		case 0:
			return &git.GitCommitChanges{ChangeCounts: &counts, Changes: &page1}, nil
		case 2:
			return &git.GitCommitChanges{ChangeCounts: &counts, Changes: &[]interface{}{}}, nil
		}
		t.Errorf("unexpected skip %d", *a.Skip)
		return nil, errors.New("unexpected skip")
	}).Times(2)

	resp := gitCommitTestRead(t, NewGitCommitChangesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got gitCommitChangesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, gitCommitTestRepo+"/"+gitCommitTestCommit, got.ID.ValueString())
	var gotCounts map[string]int64
	require.False(t, got.ChangeCounts.ElementsAs(context.Background(), &gotCounts, false).HasError())
	assert.Equal(t, map[string]int64{"Add": 1, "Rename": 1}, gotCounts)
	var changes []gitCommitChangeModel
	require.False(t, got.Changes.ElementsAs(context.Background(), &changes, false).HasError())
	require.Len(t, changes, 2)
	assert.Equal(t, "add", changes[0].ChangeType.ValueString())
	assert.Equal(t, "/a.txt", changes[0].Path.ValueString())
	assert.Equal(t, "", changes[0].OriginalPath.ValueString())
	assert.Equal(t, "rename", changes[1].ChangeType.ValueString())
	assert.Equal(t, "/old-b.txt", changes[1].OriginalPath.ValueString())
	assert.Equal(t, "old2", changes[1].OriginalObjectID.ValueString())
}

func TestGitCommitChangesDataSource_readCommitWithNoChanges(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetChanges(gomock.Any(), gomock.Any()).Return(&git.GitCommitChanges{}, nil)
	resp := gitCommitTestRead(t, NewGitCommitChangesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitCommitChangesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Empty(t, got.Changes.Elements())
	assert.Empty(t, got.ChangeCounts.Elements())
}

func TestGitCommitChangesDataSource_readErrors(t *testing.T) {
	cases := map[string]struct {
		err         error
		wantSummary string
	}{
		"not found": {azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}, "Commit not found"},
		"failure":   {errors.New("boom"), "Error reading commit changes"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetChanges(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp := gitCommitTestRead(t, NewGitCommitChangesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
				"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantSummary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

func TestGitCommitDecodeChange_rejectsNonObject(t *testing.T) {
	_, err := gitCommitDecodeChange("not a change")
	require.Error(t, err)
	_, err = gitCommitDecodeChange(map[string]interface{}{"changeType": 5})
	require.Error(t, err)
}

func TestGitCommitStatusesDataSource_readLatestOnlyIsOneRequest(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	page := []git.GitStatus{
		gitCommitTestStatus(2, "deploy", "", git.GitStatusStateValues.Pending),
		gitCommitTestStatus(1, "build", "ci", git.GitStatusStateValues.Failed),
	}
	// A second request would carry skip=2, which the service applies to the ungrouped list.
	gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetStatusesArgs) (*[]git.GitStatus, error) {
		require.NotNil(t, a.LatestOnly)
		assert.True(t, *a.LatestOnly)
		assert.Equal(t, "proj", *a.Project)
		assert.Equal(t, 0, *a.Skip)
		return &page, nil
	}).Times(1)

	resp := gitCommitTestRead(t, NewGitCommitStatusesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit, "project_id": "proj", "latest_only": true,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitCommitStatusesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var statuses []gitCommitStatusModel
	require.False(t, got.Statuses.ElementsAs(context.Background(), &statuses, false).HasError())
	require.Len(t, statuses, 2)
	assert.Equal(t, "deploy", statuses[0].ContextName.ValueString())
	assert.Equal(t, "pending", statuses[0].State.ValueString())
	assert.Equal(t, "", statuses[0].ContextGenre.ValueString())
	assert.Equal(t, "failed", statuses[1].State.ValueString())
	assert.Equal(t, "2026-01-02T04:04:05Z", statuses[1].UpdatedDate.ValueString())
}

func TestGitCommitStatusesDataSource_readLatestOnlyRefusesATruncatedListing(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	full := make([]git.GitStatus, gitCommitPageSize)
	gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).Return(&full, nil)
	resp := gitCommitTestRead(t, NewGitCommitStatusesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit, "latest_only": true,
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading commit statuses", resp.Diagnostics.Errors()[0].Summary())
}

func TestGitCommitStatusesDataSource_readPagesAFullListingUntilEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	first := []git.GitStatus{gitCommitTestStatus(1, "build", "ci", git.GitStatusStateValues.Failed)}
	gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetStatusesArgs) (*[]git.GitStatus, error) {
		assert.Nil(t, a.LatestOnly)
		if *a.Skip == 0 {
			return &first, nil
		}
		assert.Equal(t, 1, *a.Skip)
		return &[]git.GitStatus{}, nil
	}).Times(2)
	resp := gitCommitTestRead(t, NewGitCommitStatusesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitCommitStatusesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Len(t, got.Statuses.Elements(), 1)
}

func TestGitCommitStatusesDataSource_readNoStatusesAndNotLatestOnlyByDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	gitMock := azdosdkmocks.NewMockGitClient(ctrl)
	gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a git.GetStatusesArgs) (*[]git.GitStatus, error) {
		assert.Nil(t, a.LatestOnly)
		assert.Nil(t, a.Project)
		return &[]git.GitStatus{}, nil
	})
	resp := gitCommitTestRead(t, NewGitCommitStatusesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
		"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got gitCommitStatusesDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Statuses.IsNull())
	assert.Empty(t, got.Statuses.Elements())
}

func TestGitCommitStatusesDataSource_readErrors(t *testing.T) {
	cases := map[string]struct {
		err         error
		wantSummary string
	}{
		"not found": {azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}, "Commit not found"},
		"failure":   {errors.New("boom"), "Error reading commit statuses"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			gitMock := azdosdkmocks.NewMockGitClient(ctrl)
			gitMock.EXPECT().GetStatuses(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			resp := gitCommitTestRead(t, NewGitCommitStatusesDataSource(), &client.AggregatedClient{GitReposClient: gitMock, Ctx: context.Background()}, map[string]any{
				"repository_id": gitCommitTestRepo, "commit_id": gitCommitTestCommit,
			})
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantSummary, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

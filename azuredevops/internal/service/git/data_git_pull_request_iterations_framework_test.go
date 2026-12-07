//go:build all || git

package git

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const gitPullRequestIterationsTestPR = 7

func gitPullRequestIterationsTestConfig() gitPullRequestIterationsModel {
	return gitPullRequestIterationsModel{
		ID: types.StringNull(), ProjectID: types.StringValue(gitReadOnlyTestProject), RepositoryID: types.StringValue(gitReadOnlyTestRepo),
		PullRequestID: types.Int64Value(gitPullRequestIterationsTestPR), IncludeCommits: types.BoolNull(), IncludeChanges: types.BoolNull(),
		Iterations: types.ListNull(types.ObjectType{AttrTypes: gitPullRequestIterationsItemAttrTypes}),
	}
}

func gitPullRequestIterationsTestIteration(id int) git.GitPullRequestIteration {
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	updated := azuredevops.Time{Time: time.Date(2026, 1, 2, 4, 4, 5, 0, time.UTC)}
	reason := git.IterationReasonValues.Push
	pushID := 90 + id
	return git.GitPullRequestIteration{
		Id:              &id,
		Author:          &webapi.IdentityRef{Id: converter.String("44444444-4444-4444-4444-444444444444"), DisplayName: converter.String("Ann"), UniqueName: converter.String("ann@example.test")},
		CreatedDate:     &created,
		UpdatedDate:     &updated,
		Description:     converter.String("a push"),
		Reason:          &reason,
		SourceRefCommit: &git.GitCommitRef{CommitId: converter.String("s1")},
		TargetRefCommit: &git.GitCommitRef{CommitId: converter.String("t1")},
		CommonRefCommit: &git.GitCommitRef{CommitId: converter.String("c1")},
		Push:            &git.GitPushRef{PushId: &pushID},
		HasMoreCommits:  converter.Bool(false),
	}
}

func TestGitPullRequestIterationsDataSource_mapsTheIterations(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), git.GetPullRequestIterationsArgs{
		Project: converter.String(gitReadOnlyTestProject), RepositoryId: converter.String(gitReadOnlyTestRepo), PullRequestId: converter.Int(gitPullRequestIterationsTestPR),
	}).Return(&[]git.GitPullRequestIteration{gitPullRequestIterationsTestIteration(1), gitPullRequestIterationsTestIteration(2), {}}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, gitPullRequestIterationsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitReadOnlyTestRepo+"/7", state.ID.ValueString())
	require.Len(t, state.Iterations.Elements(), 2, "an iteration without an ID is left out")
	second := state.Iterations.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, int64(2), second["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "push", second["reason"].(types.String).ValueString())
	assert.Equal(t, "a push", second["description"].(types.String).ValueString())
	assert.Equal(t, "s1", second["source_commit_id"].(types.String).ValueString())
	assert.Equal(t, "t1", second["target_commit_id"].(types.String).ValueString())
	assert.Equal(t, "c1", second["common_ancestor_commit_id"].(types.String).ValueString())
	assert.Equal(t, int64(92), second["push_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "2026-01-02T03:04:05Z", second["created_date"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T04:04:05Z", second["updated_date"].(types.String).ValueString())
	assert.Equal(t, "Ann", second["author"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	assert.True(t, second["old_target_ref_name"].(types.String).IsNull())
	assert.True(t, second["commit_ids"].(types.List).IsNull(), "commits are read only when asked for")
	assert.True(t, second["changes"].(types.List).IsNull(), "changes are read only when asked for")
}

func TestGitPullRequestIterationsDataSource_readsTheCommitsInPages(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	iteration := gitPullRequestIterationsTestIteration(1)
	gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), gomock.Any()).Return(&[]git.GitPullRequestIteration{iteration}, nil)

	type page struct{ top, skip int }
	var pages []page
	gitMock.EXPECT().GetPullRequestIterationCommits(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetPullRequestIterationCommitsArgs) (*[]git.GitCommitRef, error) {
			pages = append(pages, page{*args.Top, *args.Skip})
			n := 500
			if len(pages) == 2 {
				n = 3
			}
			commits := make([]git.GitCommitRef, n)
			for i := range commits {
				commits[i].CommitId = converter.String("c")
			}
			return &commits, nil
		},
	).Times(2)

	cfg := gitPullRequestIterationsTestConfig()
	cfg.IncludeCommits = types.BoolValue(true)
	resp, state := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []page{{500, 0}, {500, 500}}, pages)
	ids := state.Iterations.Elements()[0].(types.Object).Attributes()["commit_ids"].(types.List)
	assert.Len(t, ids.Elements(), 503)
}

func TestGitPullRequestIterationsDataSource_mapsTheChanges(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), gomock.Any()).Return(&[]git.GitPullRequestIteration{gitPullRequestIterationsTestIteration(1)}, nil)
	add, rename := git.VersionControlChangeTypeValues.Add, git.VersionControlChangeTypeValues.Rename
	var args git.GetPullRequestIterationChangesArgs
	gitMock.EXPECT().GetPullRequestIterationChanges(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a git.GetPullRequestIterationChangesArgs) (*git.GitPullRequestIterationChanges, error) {
			args = a
			return &git.GitPullRequestIterationChanges{ChangeEntries: &[]git.GitPullRequestChange{
				{ChangeId: converter.Int(1), ChangeType: &add, Item: map[string]interface{}{"path": "/a.md"}},
				{ChangeId: converter.Int(2), ChangeType: &rename, Item: map[string]interface{}{"path": "/b.md"}, OriginalPath: converter.String("/old.md")},
				{ChangeId: converter.Int(3)},
			}}, nil
		},
	)

	cfg := gitPullRequestIterationsTestConfig()
	cfg.IncludeChanges = types.BoolValue(true)
	resp, state := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 1, *args.IterationId)
	assert.Equal(t, gitPullRequestIterationsChangesPage, *args.Top)
	changes := state.Iterations.Elements()[0].(types.Object).Attributes()["changes"].(types.List).Elements()
	require.Len(t, changes, 3)
	first := changes[0].(types.Object).Attributes()
	assert.Equal(t, "/a.md", first["path"].(types.String).ValueString())
	assert.Equal(t, "add", first["change_type"].(types.String).ValueString())
	assert.Equal(t, int64(1), first["change_id"].(types.Int64).ValueInt64())
	assert.True(t, first["original_path"].(types.String).IsNull())
	second := changes[1].(types.Object).Attributes()
	assert.Equal(t, "/old.md", second["original_path"].(types.String).ValueString())
	third := changes[2].(types.Object).Attributes()
	assert.True(t, third["path"].(types.String).IsNull(), "a change without an item has no path")
	assert.True(t, third["change_type"].(types.String).IsNull())
}

func TestGitPullRequestIterationsDataSource_noIterationsIsAnEmptyList(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), gomock.Any()).Return(&[]git.GitPullRequestIteration{}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, gitPullRequestIterationsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []attr.Value{}, state.Iterations.Elements())
}

func TestGitPullRequestIterationsDataSource_failuresAreErrors(t *testing.T) {
	t.Run("the list", func(t *testing.T) {
		gitMock := gitReadOnlyTestMock(t)
		gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestStatus(404))
		resp, _ := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, gitPullRequestIterationsTestConfig())
		require.True(t, resp.Diagnostics.HasError(), "a pull request that does not exist is an error")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading pull request iterations")
	})
	t.Run("the commits", func(t *testing.T) {
		gitMock := gitReadOnlyTestMock(t)
		gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), gomock.Any()).Return(&[]git.GitPullRequestIteration{gitPullRequestIterationsTestIteration(1)}, nil)
		gitMock.EXPECT().GetPullRequestIterationCommits(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestServerError)
		cfg := gitPullRequestIterationsTestConfig()
		cfg.IncludeCommits = types.BoolValue(true)
		resp, _ := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "iteration commits")
	})
	t.Run("the changes", func(t *testing.T) {
		gitMock := gitReadOnlyTestMock(t)
		gitMock.EXPECT().GetPullRequestIterations(gomock.Any(), gomock.Any()).Return(&[]git.GitPullRequestIteration{gitPullRequestIterationsTestIteration(1)}, nil)
		gitMock.EXPECT().GetPullRequestIterationChanges(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestServerError)
		cfg := gitPullRequestIterationsTestConfig()
		cfg.IncludeChanges = types.BoolValue(true)
		resp, _ := gitReadOnlyTestRead(t, NewGitPullRequestIterationsDataSource(), gitMock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "iteration changes")
	})
}

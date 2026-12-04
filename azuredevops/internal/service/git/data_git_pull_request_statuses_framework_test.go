//go:build all || git

package git

import (
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitPullRequestStatusesTestConfig(iteration types.Int64) gitPullRequestStatusesModel {
	return gitPullRequestStatusesModel{
		ID:            types.StringNull(),
		ProjectID:     types.StringValue(gitPullRequestStatusTestProject),
		RepositoryID:  types.StringValue(gitPullRequestStatusTestRepo),
		PullRequestID: types.Int64Value(gitPullRequestStatusTestPR),
		IterationID:   iteration,
		Statuses:      types.ListNull(types.ObjectType{AttrTypes: gitPullRequestStatusesItemAttrTypes}),
	}
}

func TestGitPullRequestStatusesDataSource_readsTheStatusesOfThePullRequest(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	genre := "build"
	second := gitPullRequestStatusTestAPI(2, git.GitStatusStateValues.Failed, "")
	second.Context = &git.GitStatusContext{Name: converter.String("lint")}
	second.IterationId = converter.Int(1)
	second.UpdatedDate = &azuredevops.Time{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)}
	first := gitPullRequestStatusTestAPI(1, git.GitStatusStateValues.Succeeded, "all good")
	first.Context.Genre = &genre
	first.TargetUrl = converter.String("https://example.test/b/1")
	gitMock.EXPECT().GetPullRequestStatuses(gomock.Any(), git.GetPullRequestStatusesArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
		PullRequestId: converter.Int(gitPullRequestStatusTestPR),
	}).Return(&[]git.GitPullRequestStatus{*first, *second}, nil)

	resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestStatusesDataSource(), gitMock, gitPullRequestStatusesTestConfig(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitPullRequestStatusTestRepo+"/7", got.ID.ValueString())
	items := got.Statuses.Elements()
	require.Len(t, items, 2)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, int64(1), a["status_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "ci", a["context_name"].(types.String).ValueString())
	assert.Equal(t, "build", a["context_genre"].(types.String).ValueString())
	assert.Equal(t, "succeeded", a["state"].(types.String).ValueString())
	assert.Equal(t, "all good", a["description"].(types.String).ValueString())
	assert.Equal(t, "https://example.test/b/1", a["target_url"].(types.String).ValueString())
	assert.True(t, a["iteration_id"].(types.Int64).IsNull())
	assert.Equal(t, "Ann", a["created_by"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", a["creation_date"].(types.String).ValueString())

	b := items[1].(types.Object).Attributes()
	assert.Equal(t, "lint", b["context_name"].(types.String).ValueString())
	assert.True(t, b["context_genre"].(types.String).IsNull(), "a status without a genre has none")
	assert.True(t, b["description"].(types.String).IsNull(), "an empty description is none")
	assert.Equal(t, int64(1), b["iteration_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "2026-02-03T04:05:06Z", b["updated_date"].(types.String).ValueString())
}

func TestGitPullRequestStatusesDataSource_readsTheStatusesOfOneIteration(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	// Only the iteration route is called.
	gitMock.EXPECT().GetPullRequestIterationStatuses(gomock.Any(), git.GetPullRequestIterationStatusesArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
		PullRequestId: converter.Int(gitPullRequestStatusTestPR), IterationId: converter.Int(2),
	}).Return(&[]git.GitPullRequestStatus{*gitPullRequestStatusTestAPI(9, git.GitStatusStateValues.Pending, "x")}, nil)

	resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestStatusesDataSource(), gitMock, gitPullRequestStatusesTestConfig(types.Int64Value(2)))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitPullRequestStatusTestRepo+"/7/2", got.ID.ValueString())
	assert.Len(t, got.Statuses.Elements(), 1)
}

func TestGitPullRequestStatusesDataSource_noStatusesIsAnEmptyList(t *testing.T) {
	for name, answer := range map[string]*[]git.GitPullRequestStatus{"empty": {}, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			gitMock := gitPullRequestStatusTestMock(t)
			gitMock.EXPECT().GetPullRequestStatuses(gomock.Any(), gomock.Any()).Return(answer, nil)
			resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestStatusesDataSource(), gitMock, gitPullRequestStatusesTestConfig(types.Int64Null()))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, got.Statuses.IsNull())
			assert.Empty(t, got.Statuses.Elements())
		})
	}
}

func TestGitPullRequestStatusesDataSource_errors(t *testing.T) {
	t.Run("the service fails", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetPullRequestStatuses(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestServerError)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPullRequestStatusesDataSource(), gitMock, gitPullRequestStatusesTestConfig(types.Int64Null()))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a pull request that does not exist is an error, not an empty list", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetPullRequestStatuses(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestHTTP(404))
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPullRequestStatusesDataSource(), gitMock, gitPullRequestStatusesTestConfig(types.Int64Null()))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a blank repository", func(t *testing.T) {
		cfg := gitPullRequestStatusesTestConfig(types.Int64Null())
		cfg.RepositoryID = types.StringValue(" ")
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPullRequestStatusesDataSource(), gitPullRequestStatusTestMock(t), cfg)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

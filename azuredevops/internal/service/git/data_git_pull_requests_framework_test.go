//go:build all || git

package git

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitPullRequestsTestConfig() gitPullRequestsModel {
	return gitPullRequestsModel{
		ID:                 types.StringNull(),
		ProjectID:          types.StringValue(gitPullRequestStatusTestProject),
		RepositoryID:       types.StringNull(),
		Status:             types.StringNull(),
		CreatorID:          types.StringNull(),
		ReviewerID:         types.StringNull(),
		SourceBranch:       types.StringNull(),
		TargetBranch:       types.StringNull(),
		SourceRepositoryID: types.StringNull(),
		MaxResults:         types.Int64Null(),
		PullRequests:       types.ListNull(types.ObjectType{AttrTypes: gitPullRequestsItemAttrTypes}),
	}
}

func gitPullRequestsTestAPI(id int) git.GitPullRequest {
	created := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	repoID := uuid.MustParse(gitPullRequestStatusTestRepo)
	return git.GitPullRequest{
		PullRequestId: &id,
		Title:         converter.String("Add a thing"),
		Description:   converter.String("It adds a thing"),
		Status:        &git.PullRequestStatusValues.Active,
		IsDraft:       converter.Bool(true),
		SourceRefName: converter.String("refs/heads/feature"),
		TargetRefName: converter.String("refs/heads/main"),
		Repository:    &git.GitRepository{Id: &repoID},
		MergeStatus:   &git.PullRequestAsyncStatusValues.Succeeded,
		ArtifactId:    converter.String("vstfs:///Git/PullRequestId/p%2Fr%2F7"),
		LastMergeCommit: &git.GitCommitRef{
			CommitId: converter.String("abc123"),
		},
		CreatedBy:    &webapi.IdentityRef{Id: converter.String(gitPullRequestStatusTestGUID), DisplayName: converter.String("Ann")},
		CreationDate: &created,
	}
}

func TestGitPullRequestsDataSource_searchesTheProject(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	var sent git.GetPullRequestsByProjectArgs
	gitMock.EXPECT().GetPullRequestsByProject(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args git.GetPullRequestsByProjectArgs) (*[]git.GitPullRequest, error) {
			sent = args
			return &[]git.GitPullRequest{gitPullRequestsTestAPI(7)}, nil
		},
	)

	cfg := gitPullRequestsTestConfig()
	cfg.Status = types.StringValue("all")
	cfg.CreatorID = types.StringValue(gitPullRequestStatusTestGUID)
	cfg.ReviewerID = types.StringValue(gitPullRequestStatusTestGUID)
	cfg.SourceBranch = types.StringValue("refs/heads/feature")
	cfg.TargetBranch = types.StringValue("refs/heads/main")
	cfg.SourceRepositoryID = types.StringValue(gitPullRequestStatusTestRepo)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitPullRequestStatusTestProject, *sent.Project)
	assert.Equal(t, git.PullRequestStatusValues.All, *sent.SearchCriteria.Status)
	assert.Equal(t, gitPullRequestStatusTestGUID, sent.SearchCriteria.CreatorId.String())
	assert.Equal(t, gitPullRequestStatusTestGUID, sent.SearchCriteria.ReviewerId.String())
	assert.Equal(t, gitPullRequestStatusTestRepo, sent.SearchCriteria.SourceRepositoryId.String())
	assert.Equal(t, "refs/heads/feature", *sent.SearchCriteria.SourceRefName)
	assert.Equal(t, "refs/heads/main", *sent.SearchCriteria.TargetRefName)
	assert.Equal(t, 0, *sent.Skip)
	assert.Equal(t, gitPullRequestsPageSize, *sent.Top)

	assert.NotEmpty(t, got.ID.ValueString())
	items := got.PullRequests.Elements()
	require.Len(t, items, 1)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, int64(7), a["pull_request_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "Add a thing", a["title"].(types.String).ValueString())
	assert.Equal(t, "It adds a thing", a["description"].(types.String).ValueString())
	assert.Equal(t, "active", a["status"].(types.String).ValueString())
	assert.True(t, a["is_draft"].(types.Bool).ValueBool())
	assert.Equal(t, "refs/heads/feature", a["source_branch"].(types.String).ValueString())
	assert.Equal(t, "refs/heads/main", a["target_branch"].(types.String).ValueString())
	assert.Equal(t, gitPullRequestStatusTestRepo, a["repository_id"].(types.String).ValueString())
	assert.Equal(t, "succeeded", a["merge_status"].(types.String).ValueString())
	assert.Equal(t, "abc123", a["last_merge_commit_id"].(types.String).ValueString())
	assert.Equal(t, "Ann", a["created_by"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", a["creation_date"].(types.String).ValueString())
	assert.True(t, a["closed_date"].(types.String).IsNull(), "an open pull request has no closed date")
}

func TestGitPullRequestsDataSource_searchesOneRepository(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	var sent git.GetPullRequestsArgs
	// Only the repository route is called, and without a status the service's default stands.
	gitMock.EXPECT().GetPullRequests(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args git.GetPullRequestsArgs) (*[]git.GitPullRequest, error) {
			sent = args
			return &[]git.GitPullRequest{}, nil
		},
	)
	cfg := gitPullRequestsTestConfig()
	cfg.RepositoryID = types.StringValue(gitPullRequestStatusTestRepo)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitPullRequestStatusTestRepo, *sent.RepositoryId)
	assert.Equal(t, gitPullRequestStatusTestProject, *sent.Project)
	assert.Nil(t, sent.SearchCriteria.Status)
	assert.Nil(t, sent.SearchCriteria.CreatorId)
	assert.False(t, got.PullRequests.IsNull())
	assert.Empty(t, got.PullRequests.Elements())
}

func TestGitPullRequestsDataSource_readsPagesUpToMaxResults(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	page := func(from, n int) *[]git.GitPullRequest {
		prs := make([]git.GitPullRequest, 0, n)
		for i := 0; i < n; i++ {
			prs = append(prs, gitPullRequestsTestAPI(from+i))
		}
		return &prs
	}
	gomock.InOrder(
		gitMock.EXPECT().GetPullRequestsByProject(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ interface{}, args git.GetPullRequestsByProjectArgs) (*[]git.GitPullRequest, error) {
				assert.Equal(t, 0, *args.Skip)
				assert.Equal(t, 100, *args.Top)
				return page(1, 100), nil
			}),
		gitMock.EXPECT().GetPullRequestsByProject(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ interface{}, args git.GetPullRequestsByProjectArgs) (*[]git.GitPullRequest, error) {
				assert.Equal(t, 100, *args.Skip)
				assert.Equal(t, 20, *args.Top, "the last page asks only for what max_results still allows")
				return page(101, 20), nil
			}),
	)
	cfg := gitPullRequestsTestConfig()
	cfg.MaxResults = types.Int64Value(120)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.PullRequests.Elements(), 120)
}

func TestGitPullRequestsDataSource_aShortPageEndsTheSearch(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	gitMock.EXPECT().GetPullRequestsByProject(gomock.Any(), gomock.Any()).
		Return(&[]git.GitPullRequest{gitPullRequestsTestAPI(1), gitPullRequestsTestAPI(2)}, nil).Times(1)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPullRequestsDataSource(), gitMock, gitPullRequestsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.PullRequests.Elements(), 2)
}

func TestGitPullRequestsDataSource_errors(t *testing.T) {
	t.Run("the service fails", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetPullRequestsByProject(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestServerError)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPullRequestsDataSource(), gitMock, gitPullRequestsTestConfig())
		assert.True(t, resp.Diagnostics.HasError())
	})
	for _, attribute := range []string{"creator_id", "reviewer_id", "source_repository_id"} {
		t.Run("a "+attribute+" that is not a GUID", func(t *testing.T) {
			cfg := gitPullRequestsTestConfig()
			switch attribute {
			case "creator_id":
				cfg.CreatorID = types.StringValue("ann")
			case "reviewer_id":
				cfg.ReviewerID = types.StringValue("ann")
			default:
				cfg.SourceRepositoryID = types.StringValue("ann")
			}
			// The service is never asked.
			resp, _ := gitPullRequestStatusTestRead(t, NewGitPullRequestsDataSource(), gitPullRequestStatusTestMock(t), cfg)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

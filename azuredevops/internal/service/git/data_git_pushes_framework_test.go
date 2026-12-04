//go:build all || git

package git

import (
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitPushesTestConfig() gitPushesModel {
	return gitPushesModel{
		ID:             types.StringNull(),
		ProjectID:      types.StringValue(gitPullRequestStatusTestProject),
		RepositoryID:   types.StringValue(gitPullRequestStatusTestRepo),
		PushID:         types.Int64Null(),
		FromDate:       types.StringNull(),
		ToDate:         types.StringNull(),
		PusherID:       types.StringNull(),
		RefName:        types.StringNull(),
		MaxResults:     types.Int64Null(),
		CommitsPerPush: types.Int64Null(),
		Pushes:         types.ListNull(types.ObjectType{AttrTypes: gitPushesItemAttrTypes}),
	}
}

func gitPushesTestAPI(id int) git.GitPush {
	date := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	return git.GitPush{
		PushId:   &id,
		Date:     &date,
		PushedBy: &webapi.IdentityRef{Id: converter.String(gitPullRequestStatusTestGUID), DisplayName: converter.String("Ann")},
		RefUpdates: &[]git.GitRefUpdate{{
			Name:        converter.String("refs/heads/main"),
			OldObjectId: converter.String("0000000000000000000000000000000000000000"),
			NewObjectId: converter.String("1111111111111111111111111111111111111111"),
		}},
	}
}

func TestGitPushesDataSource_searchesThePushes(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	var sent git.GetPushesArgs
	gitMock.EXPECT().GetPushes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args git.GetPushesArgs) (*[]git.GitPush, error) {
			sent = args
			return &[]git.GitPush{gitPushesTestAPI(4)}, nil
		},
	)

	cfg := gitPushesTestConfig()
	cfg.FromDate = types.StringValue("2026-01-01T00:00:00Z")
	cfg.ToDate = types.StringValue("2026-02-01T00:00:00Z")
	cfg.PusherID = types.StringValue(gitPullRequestStatusTestGUID)
	cfg.RefName = types.StringValue("refs/heads/main")
	resp, got := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitPullRequestStatusTestProject, *sent.Project)
	assert.Equal(t, gitPullRequestStatusTestRepo, *sent.RepositoryId)
	assert.Equal(t, 0, *sent.Skip)
	assert.Equal(t, gitPushesPageSize, *sent.Top)
	assert.True(t, *sent.SearchCriteria.IncludeRefUpdates)
	assert.Equal(t, "2026-01-01T00:00:00Z", sent.SearchCriteria.FromDate.Time.Format(time.RFC3339))
	assert.Equal(t, "2026-02-01T00:00:00Z", sent.SearchCriteria.ToDate.Time.Format(time.RFC3339))
	assert.Equal(t, gitPullRequestStatusTestGUID, sent.SearchCriteria.PusherId.String())
	assert.Equal(t, "refs/heads/main", *sent.SearchCriteria.RefName)

	assert.Equal(t, gitPullRequestStatusTestRepo+"/pushes", got.ID.ValueString())
	items := got.Pushes.Elements()
	require.Len(t, items, 1)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, int64(4), a["push_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "2026-01-02T03:04:05Z", a["date"].(types.String).ValueString())
	assert.Equal(t, "Ann", a["pushed_by"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	refs := a["ref_updates"].(types.List).Elements()
	require.Len(t, refs, 1)
	ref := refs[0].(types.Object).Attributes()
	assert.Equal(t, "refs/heads/main", ref["name"].(types.String).ValueString())
	assert.Equal(t, "1111111111111111111111111111111111111111", ref["new_object_id"].(types.String).ValueString())
	assert.Empty(t, a["commits"].(types.List).Elements(), "no commits are read unless asked for")
	assert.False(t, a["commits"].(types.List).IsNull())
}

func TestGitPushesDataSource_readsTheCommitsOfEachPush(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	gitMock.EXPECT().GetPushes(gomock.Any(), gomock.Any()).
		Return(&[]git.GitPush{gitPushesTestAPI(4), gitPushesTestAPI(3)}, nil)
	date := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	for _, id := range []int{4, 3} {
		gitMock.EXPECT().GetPushCommits(gomock.Any(), git.GetPushCommitsArgs{
			Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
			PushId: converter.Int(id), Top: converter.Int(5),
		}).Return(&[]git.GitCommitRef{{
			CommitId: converter.String("abc"),
			Comment:  converter.String("a message"),
			Author:   &git.GitUserDate{Name: converter.String("Ann"), Date: &date},
		}}, nil)
	}
	cfg := gitPushesTestConfig()
	cfg.CommitsPerPush = types.Int64Value(5)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	for _, item := range got.Pushes.Elements() {
		commits := item.(types.Object).Attributes()["commits"].(types.List).Elements()
		require.Len(t, commits, 1)
		c := commits[0].(types.Object).Attributes()
		assert.Equal(t, "abc", c["commit_id"].(types.String).ValueString())
		assert.Equal(t, "a message", c["comment"].(types.String).ValueString())
		assert.Equal(t, "Ann", c["author_name"].(types.String).ValueString())
		assert.Equal(t, "2026-01-02T03:04:05Z", c["author_date"].(types.String).ValueString())
	}
}

func TestGitPushesDataSource_readsOnePush(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	// Only the single-push route is called.
	gitMock.EXPECT().GetPush(gomock.Any(), git.GetPushArgs{
		Project: converter.String(gitPullRequestStatusTestProject), RepositoryId: converter.String(gitPullRequestStatusTestRepo),
		PushId: converter.Int(4), IncludeRefUpdates: converter.Bool(true),
	}).Return(func() *git.GitPush { p := gitPushesTestAPI(4); return &p }(), nil)

	cfg := gitPushesTestConfig()
	cfg.PushID = types.Int64Value(4)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gitPullRequestStatusTestRepo+"/pushes/4", got.ID.ValueString())
	assert.Len(t, got.Pushes.Elements(), 1)
}

func TestGitPushesDataSource_readsPagesUpToMaxResults(t *testing.T) {
	gitMock := gitPullRequestStatusTestMock(t)
	page := func(from, n int) *[]git.GitPush {
		pushes := make([]git.GitPush, 0, n)
		for i := 0; i < n; i++ {
			pushes = append(pushes, gitPushesTestAPI(from+i))
		}
		return &pushes
	}
	gomock.InOrder(
		gitMock.EXPECT().GetPushes(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ interface{}, args git.GetPushesArgs) (*[]git.GitPush, error) {
				assert.Equal(t, 0, *args.Skip)
				assert.Equal(t, 100, *args.Top)
				return page(1, 100), nil
			},
		),
		gitMock.EXPECT().GetPushes(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ interface{}, args git.GetPushesArgs) (*[]git.GitPush, error) {
				assert.Equal(t, 100, *args.Skip)
				assert.Equal(t, 5, *args.Top)
				return page(101, 5), nil
			},
		),
	)
	cfg := gitPushesTestConfig()
	cfg.MaxResults = types.Int64Value(105)
	resp, got := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.Pushes.Elements(), 105)
}

func TestGitPushesDataSource_errors(t *testing.T) {
	t.Run("the service fails", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetPushes(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestServerError)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, gitPushesTestConfig())
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("the commits cannot be read", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetPushes(gomock.Any(), gomock.Any()).Return(&[]git.GitPush{gitPushesTestAPI(4)}, nil)
		gitMock.EXPECT().GetPushCommits(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestServerError)
		cfg := gitPushesTestConfig()
		cfg.CommitsPerPush = types.Int64Value(1)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, cfg)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a push that does not exist", func(t *testing.T) {
		gitMock := gitPullRequestStatusTestMock(t)
		gitMock.EXPECT().GetPush(gomock.Any(), gomock.Any()).Return(nil, gitPullRequestStatusTestHTTP(404))
		cfg := gitPushesTestConfig()
		cfg.PushID = types.Int64Value(99)
		resp, _ := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitMock, cfg)
		assert.True(t, resp.Diagnostics.HasError())
	})
	for name, set := range map[string]func(*gitPushesModel){
		"a from_date that is not RFC 3339": func(m *gitPushesModel) { m.FromDate = types.StringValue("yesterday") },
		"a to_date that is not RFC 3339":   func(m *gitPushesModel) { m.ToDate = types.StringValue("2026-01-01") },
		"a pusher_id that is not a GUID":   func(m *gitPushesModel) { m.PusherID = types.StringValue("ann") },
		"a push_id with a search": func(m *gitPushesModel) {
			m.PushID = types.Int64Value(1)
			m.RefName = types.StringValue("refs/heads/main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := gitPushesTestConfig()
			set(&cfg)
			// The service is never asked.
			resp, _ := gitPullRequestStatusTestRead(t, NewGitPushesDataSource(), gitPullRequestStatusTestMock(t), cfg)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

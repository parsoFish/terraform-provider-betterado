//go:build all || git

package git

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// gitCommitsTestConfig is a configuration with nothing but the repository set.
func gitCommitsTestConfig() gitCommitsModel {
	return gitCommitsModel{
		ID: types.StringNull(), ProjectID: types.StringValue(gitReadOnlyTestProject), RepositoryID: types.StringValue(gitReadOnlyTestRepo),
		Branch: types.StringNull(), Tag: types.StringNull(), CommitID: types.StringNull(),
		CompareBranch: types.StringNull(), CompareTag: types.StringNull(), CompareCommitID: types.StringNull(),
		Path: types.StringNull(), Author: types.StringNull(), Committer: types.StringNull(),
		FromDate: types.StringNull(), ToDate: types.StringNull(), HistoryMode: types.StringNull(),
		ExcludeDeletes: types.BoolNull(), MaxCommits: types.Int64Null(),
		CommitIDs: types.ListNull(types.StringType),
		Commits:   types.ListNull(types.ObjectType{AttrTypes: gitCommitsItemAttrTypes}),
	}
}

func gitCommitsTestCommits(prefix string, n int) *[]git.GitCommitRef {
	commits := make([]git.GitCommitRef, n)
	for i := range commits {
		date := azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
		commits[i] = git.GitCommitRef{
			CommitId:  converter.String(prefix + string(rune('a'+i%26)) + string(rune('a'+i/26))),
			Comment:   converter.String("message"),
			Author:    &git.GitUserDate{Name: converter.String("Ann"), Email: converter.String("ann@example.test"), Date: &date},
			Committer: &git.GitUserDate{Name: converter.String("Bob"), Email: converter.String("bob@example.test"), Date: &date},
			RemoteUrl: converter.String("https://example.test/commit"),
		}
	}
	return &commits
}

func TestGitCommitsDataSource_sendsTheCriteria(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	var got git.GetCommitsArgs
	gitMock.EXPECT().GetCommits(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetCommitsArgs) (*[]git.GitCommitRef, error) {
			got = args
			return gitCommitsTestCommits("c", 2), nil
		},
	)

	cfg := gitCommitsTestConfig()
	cfg.Branch = types.StringValue("refs/heads/feature")
	cfg.CompareTag = types.StringValue("refs/tags/v1")
	cfg.Path = types.StringValue("/src/main.go")
	cfg.Author = types.StringValue("Ann")
	cfg.Committer = types.StringValue("Bob")
	cfg.FromDate = types.StringValue("2026-01-01T00:00:00Z")
	cfg.ToDate = types.StringValue("2026-02-01T00:00:00Z")
	cfg.HistoryMode = types.StringValue("firstParent")
	cfg.ExcludeDeletes = types.BoolValue(true)
	resp, state := gitReadOnlyTestRead(t, NewGitCommitsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitReadOnlyTestProject, *got.Project)
	assert.Equal(t, gitReadOnlyTestRepo, *got.RepositoryId)
	c := got.SearchCriteria
	require.NotNil(t, c)
	assert.Equal(t, "feature", *c.ItemVersion.Version, "the branch is sent by its short name")
	assert.Equal(t, git.GitVersionTypeValues.Branch, *c.ItemVersion.VersionType)
	assert.Equal(t, "v1", *c.CompareVersion.Version, "the tag is sent by its short name")
	assert.Equal(t, git.GitVersionTypeValues.Tag, *c.CompareVersion.VersionType)
	assert.Equal(t, "/src/main.go", *c.ItemPath)
	assert.Equal(t, "Ann", *c.Author)
	assert.Equal(t, "Bob", *c.User)
	assert.Equal(t, "2026-01-01T00:00:00Z", *c.FromDate)
	assert.Equal(t, "2026-02-01T00:00:00Z", *c.ToDate)
	assert.Equal(t, git.GitHistoryModeValues.FirstParent, *c.HistoryMode)
	assert.True(t, *c.ExcludeDeletes)
	assert.Equal(t, gitCommitsPageSize, *c.Top)
	assert.Equal(t, 0, *c.Skip)

	require.Len(t, state.Commits.Elements(), 2)
	assert.Equal(t, 2, len(state.CommitIDs.Elements()))
	first := state.Commits.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "caa", first["commit_id"].(types.String).ValueString())
	assert.Equal(t, "message", first["comment"].(types.String).ValueString())
	assert.False(t, first["comment_truncated"].(types.Bool).ValueBool())
	author := first["author"].(types.Object).Attributes()
	assert.Equal(t, "Ann", author["name"].(types.String).ValueString())
	assert.Equal(t, "ann@example.test", author["email"].(types.String).ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", author["date"].(types.String).ValueString())
	assert.Equal(t, "Bob", first["committer"].(types.Object).Attributes()["name"].(types.String).ValueString())
	assert.True(t, state.ID.ValueString() != "" && state.ID.ValueString() != gitCommitsID(gitCommitsTestConfig(), gitCommitsDefaultMax))
}

func TestGitCommitsDataSource_readsPagesUntilTheLimit(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	type page struct{ top, skip int }
	var pages []page
	gitMock.EXPECT().GetCommits(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetCommitsArgs) (*[]git.GitCommitRef, error) {
			c := args.SearchCriteria
			pages = append(pages, page{*c.Top, *c.Skip})
			return gitCommitsTestCommits(string(rune('a'+len(pages))), *c.Top), nil
		},
	).Times(3)

	cfg := gitCommitsTestConfig()
	cfg.MaxCommits = types.Int64Value(250)
	resp, state := gitReadOnlyTestRead(t, NewGitCommitsDataSource(), gitMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []page{{100, 0}, {100, 100}, {50, 200}}, pages)
	assert.Len(t, state.Commits.Elements(), 250)
}

func TestGitCommitsDataSource_stopsAtAShortPage(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	calls := 0
	gitMock.EXPECT().GetCommits(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args git.GetCommitsArgs) (*[]git.GitCommitRef, error) {
			calls++
			return gitCommitsTestCommits("c", 3), nil
		},
	)

	resp, state := gitReadOnlyTestRead(t, NewGitCommitsDataSource(), gitMock, gitCommitsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 1, calls, "three commits is fewer than a page: there is no next page")
	assert.Len(t, state.Commits.Elements(), 3)
}

func TestGitCommitsDataSource_noCommitsIsAnEmptyList(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetCommits(gomock.Any(), gomock.Any()).Return(&[]git.GitCommitRef{}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitCommitsDataSource(), gitMock, gitCommitsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, state.Commits.IsNull())
	assert.Empty(t, state.Commits.Elements())
	assert.Empty(t, state.CommitIDs.Elements())
}

func TestGitCommitsDataSource_aFailedReadIsAnError(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetCommits(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestServerError)

	resp, _ := gitReadOnlyTestRead(t, NewGitCommitsDataSource(), gitMock, gitCommitsTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading commits")
}

func TestGitCommitsDataSource_compareNeedsAVersion(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	cfg := gitCommitsTestConfig()
	cfg.CompareBranch = types.StringValue("master")
	resp, _ := gitReadOnlyTestRead(t, NewGitCommitsDataSource(), gitMock, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "need branch, tag or commit_id")
}

func TestGitCommitsDataSource_oneVersionOfEachKind(t *testing.T) {
	ds, ok := NewGitCommitsDataSource().(*gitCommitsDataSource)
	require.True(t, ok)

	item := gitCommitsTestConfig()
	item.Branch = types.StringValue("a")
	assert.False(t, gitReadOnlyTestValidate(t, ds, item))
	item.Tag = types.StringValue("b")
	assert.True(t, gitReadOnlyTestValidate(t, ds, item), "branch and tag together")

	compare := gitCommitsTestConfig()
	compare.CompareBranch = types.StringValue("a")
	compare.CompareCommitID = types.StringValue("0123")
	assert.True(t, gitReadOnlyTestValidate(t, ds, compare), "compare_branch and compare_commit_id together")
}

func TestGitCommitsRFC3339Validator(t *testing.T) {
	check := func(value types.String) bool {
		resp := &validator.StringResponse{}
		gitCommitsRFC3339Validator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, check(types.StringValue("2026-01-31T09:30:00Z")))
	assert.False(t, check(types.StringValue("2026-01-31T09:30:00+10:00")))
	assert.False(t, check(types.StringNull()))
	assert.False(t, check(types.StringUnknown()))
	assert.True(t, check(types.StringValue("2026-01-31")))
	assert.True(t, check(types.StringValue("yesterday")))
}

func TestGitCommitsID_differsWithTheSearch(t *testing.T) {
	a := gitCommitsTestConfig()
	b := gitCommitsTestConfig()
	b.Author = types.StringValue("Ann")
	assert.Equal(t, gitCommitsID(a, 10), gitCommitsID(a, 10))
	assert.NotEqual(t, gitCommitsID(a, 10), gitCommitsID(b, 10))
	assert.NotEqual(t, gitCommitsID(a, 10), gitCommitsID(a, 11))
}

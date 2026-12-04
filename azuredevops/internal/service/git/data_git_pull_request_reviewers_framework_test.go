//go:build all || git

package git

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gitPullRequestReviewersTestConfig() gitPullRequestReviewersModel {
	return gitPullRequestReviewersModel{
		ID: types.StringNull(), ProjectID: types.StringValue(gitReadOnlyTestProject), RepositoryID: types.StringValue(gitReadOnlyTestRepo),
		PullRequestID: types.Int64Value(7),
		Reviewers:     types.ListNull(types.ObjectType{AttrTypes: gitPullRequestReviewersItemAttrTypes}),
	}
}

func TestGitPullRequestReviewersDataSource_mapsTheReviewers(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetPullRequestReviewers(gomock.Any(), git.GetPullRequestReviewersArgs{
		Project: converter.String(gitReadOnlyTestProject), RepositoryId: converter.String(gitReadOnlyTestRepo), PullRequestId: converter.Int(7),
	}).Return(&[]git.IdentityRefWithVote{
		{
			Id: converter.String("44444444-4444-4444-4444-444444444444"), DisplayName: converter.String("Ann"), UniqueName: converter.String("ann@example.test"),
			IsRequired: converter.Bool(true), IsFlagged: converter.Bool(true), HasDeclined: converter.Bool(false), Vote: converter.Int(10),
			IsDeletedInOrigin: converter.Bool(true),
			VotedFor: &[]git.IdentityRefWithVote{
				{Id: converter.String("55555555-5555-5555-5555-555555555555"), DisplayName: converter.String("Team"), UniqueName: converter.String("vstfs:///team"), Vote: converter.Int(5)},
			},
		},
		// The service omits the flags that are false and the vote of a reviewer who has not voted.
		{Id: converter.String("66666666-6666-6666-6666-666666666666"), DisplayName: converter.String("Bob")},
	}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitPullRequestReviewersDataSource(), gitMock, gitPullRequestReviewersTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, gitReadOnlyTestRepo+"/7", state.ID.ValueString())
	require.Len(t, state.Reviewers.Elements(), 2)
	ann := state.Reviewers.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "44444444-4444-4444-4444-444444444444", ann["id"].(types.String).ValueString())
	assert.Equal(t, "Ann", ann["display_name"].(types.String).ValueString())
	assert.Equal(t, "ann@example.test", ann["unique_name"].(types.String).ValueString())
	assert.True(t, ann["is_required"].(types.Bool).ValueBool())
	assert.True(t, ann["is_flagged"].(types.Bool).ValueBool())
	assert.False(t, ann["has_declined"].(types.Bool).ValueBool())
	assert.Equal(t, int64(10), ann["vote"].(types.Int64).ValueInt64())
	assert.True(t, ann["is_deleted_in_origin"].(types.Bool).ValueBool())
	votedFor := ann["voted_for"].(types.List).Elements()
	require.Len(t, votedFor, 1)
	team := votedFor[0].(types.Object).Attributes()
	assert.Equal(t, "Team", team["display_name"].(types.String).ValueString())
	assert.Equal(t, int64(5), team["vote"].(types.Int64).ValueInt64())

	bob := state.Reviewers.Elements()[1].(types.Object).Attributes()
	assert.False(t, bob["is_required"].(types.Bool).ValueBool())
	assert.False(t, bob["is_flagged"].(types.Bool).ValueBool())
	assert.Equal(t, int64(0), bob["vote"].(types.Int64).ValueInt64())
	assert.False(t, bob["voted_for"].(types.List).IsNull())
	assert.Empty(t, bob["voted_for"].(types.List).Elements())
}

func TestGitPullRequestReviewersDataSource_noReviewersIsAnEmptyList(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetPullRequestReviewers(gomock.Any(), gomock.Any()).Return(&[]git.IdentityRefWithVote{}, nil)

	resp, state := gitReadOnlyTestRead(t, NewGitPullRequestReviewersDataSource(), gitMock, gitPullRequestReviewersTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []attr.Value{}, state.Reviewers.Elements())
}

func TestGitPullRequestReviewersDataSource_aFailedReadIsAnError(t *testing.T) {
	gitMock := gitReadOnlyTestMock(t)
	gitMock.EXPECT().GetPullRequestReviewers(gomock.Any(), gomock.Any()).Return(nil, gitReadOnlyTestStatus(404))

	resp, _ := gitReadOnlyTestRead(t, NewGitPullRequestReviewersDataSource(), gitMock, gitPullRequestReviewersTestConfig())
	require.True(t, resp.Diagnostics.HasError(), "a pull request that does not exist is an error")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading pull request reviewers")
}

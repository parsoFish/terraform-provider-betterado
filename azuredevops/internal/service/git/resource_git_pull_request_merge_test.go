//go:build all || git

package git

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitPullRequestTestMergeOptions(t *testing.T, conflict, rename, disable types.Bool) types.Object {
	t.Helper()
	obj, diags := types.ObjectValue(gitPullRequestMergeOptionsAttrTypes, map[string]attr.Value{
		"conflict_authorship_commits":   conflict,
		"detect_rename_false_positives": rename,
		"disable_renames":               disable,
	})
	require.False(t, diags.HasError(), "%v", diags)
	return obj
}

func TestFlattenGitPullRequest_theMergeFieldsAreMapped(t *testing.T) {
	pr := gitPullRequestTestAPI()
	pr.LastMergeTargetCommit = &git.GitCommitRef{CommitId: converter.String("tttt")}
	failure := git.PullRequestMergeFailureTypeValues.ObjectTooLarge
	pr.MergeFailureType = &failure
	pr.MergeFailureMessage = converter.String("the object is too large")
	pr.SupportsIterations = converter.Bool(true)
	vote := 10
	pr.Reviewers = &[]git.IdentityRefWithVote{{
		Id: converter.String(gitPullRequestTestIdentity), DisplayName: converter.String("rev"), UniqueName: converter.String("rev@example.test"),
		Vote: &vote, IsRequired: converter.Bool(true), IsFlagged: converter.Bool(true),
	}}

	m, diags := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, pr, false)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "succeeded", m.MergeStatus.ValueString())
	assert.Equal(t, "bbbb", m.LastMergeSourceCommitID.ValueString())
	assert.Equal(t, "tttt", m.LastMergeTargetCommitID.ValueString())
	assert.Equal(t, "objectTooLarge", m.MergeFailureType.ValueString())
	assert.Equal(t, "the object is too large", m.MergeFailureMessage.ValueString())
	assert.True(t, m.SupportsIterations.ValueBool())

	require.Len(t, m.Reviewers.Elements(), 1)
	reviewer := m.Reviewers.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, gitPullRequestTestIdentity, reviewer["id"].(types.String).ValueString())
	assert.Equal(t, "rev", reviewer["display_name"].(types.String).ValueString())
	assert.Equal(t, int64(10), reviewer["vote"].(types.Int64).ValueInt64())
	assert.True(t, reviewer["is_required"].(types.Bool).ValueBool())
	assert.False(t, reviewer["has_declined"].(types.Bool).ValueBool())
	assert.True(t, reviewer["is_flagged"].(types.Bool).ValueBool())
}

func TestFlattenGitPullRequest_aMergeWithoutFailureHasNoFailureFields(t *testing.T) {
	m, diags := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	require.False(t, diags.HasError())
	assert.True(t, m.MergeFailureType.IsNull())
	assert.True(t, m.MergeFailureMessage.IsNull())
	assert.True(t, m.LastMergeTargetCommitID.IsNull())
	assert.False(t, m.SupportsIterations.ValueBool())
	assert.False(t, m.Reviewers.IsNull(), "no reviewer is an empty list")
	assert.Empty(t, m.Reviewers.Elements())

	queued := gitPullRequestTestAPI()
	queued.MergeStatus = nil
	queued.LastMergeCommit = nil
	m, _ = flattenGitPullRequest(context.Background(), gitPullRequestModel{}, queued, false)
	assert.True(t, m.MergeStatus.IsNull())
	assert.True(t, m.LastMergeCommitID.IsNull())
}

func TestFlattenGitPullRequest_aPullRequestFromAForkNamesTheBranchOfTheFork(t *testing.T) {
	forkID := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	pr := gitPullRequestTestAPI()
	pr.SourceRefName = converter.String("refs/pull/7/source")
	pr.ForkSource = &git.GitForkRef{Name: converter.String("refs/heads/feature"), Repository: &git.GitRepository{Id: &forkID}}

	m, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, pr, false)
	assert.Equal(t, "refs/heads/feature", m.SourceBranch.ValueString())
	assert.Equal(t, forkID.String(), m.SourceRepositoryID.ValueString())

	plain, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	assert.True(t, plain.SourceRepositoryID.IsNull())
	assert.Equal(t, "refs/heads/feature", plain.SourceBranch.ValueString())

	prev := gitPullRequestTestPlanModel()
	prev.SourceRepositoryID = types.StringValue(forkID.String())
	written, _ := flattenGitPullRequest(context.Background(), prev, gitPullRequestTestAPI(), true)
	assert.Equal(t, forkID.String(), written.SourceRepositoryID.ValueString(), "a write response that omits the fork keeps the plan")
	read, _ := flattenGitPullRequest(context.Background(), prev, gitPullRequestTestAPI(), false)
	assert.True(t, read.SourceRepositoryID.IsNull(), "a read that shows no fork means there is none")
}

func TestGitPullRequestMergeOptions_expandSendsOnlyWhatIsSet(t *testing.T) {
	ctx := context.Background()
	got, diags := expandGitPullRequestMergeOptions(ctx, types.ObjectUnknown(gitPullRequestMergeOptionsAttrTypes))
	require.False(t, diags.HasError())
	assert.Nil(t, got)
	got, _ = expandGitPullRequestMergeOptions(ctx, types.ObjectNull(gitPullRequestMergeOptionsAttrTypes))
	assert.Nil(t, got)

	got, diags = expandGitPullRequestMergeOptions(ctx, gitPullRequestTestMergeOptions(t, types.BoolValue(true), types.BoolUnknown(), types.BoolValue(false)))
	require.False(t, diags.HasError())
	require.NotNil(t, got)
	assert.True(t, *got.ConflictAuthorshipCommits)
	assert.Nil(t, got.DetectRenameFalsePositives)
	assert.False(t, *got.DisableRenames)
}

func TestGitPullRequestMergeOptions_changedCompletesThePlanWithTheStoredOptions(t *testing.T) {
	ctx := context.Background()
	stored := gitPullRequestTestMergeOptions(t, types.BoolValue(true), types.BoolValue(false), types.BoolValue(false))

	same := gitPullRequestTestMergeOptions(t, types.BoolValue(true), types.BoolUnknown(), types.BoolValue(false))
	_, changed, diags := gitPullRequestMergeOptionsChanged(ctx, same, stored)
	require.False(t, diags.HasError())
	assert.False(t, changed, "options equal to the stored ones are not sent")

	plan := gitPullRequestTestMergeOptions(t, types.BoolUnknown(), types.BoolUnknown(), types.BoolValue(true))
	sent, changed, _ := gitPullRequestMergeOptionsChanged(ctx, plan, stored)
	assert.True(t, changed)
	assert.True(t, *sent.DisableRenames)
	assert.True(t, *sent.ConflictAuthorshipCommits, "an option the plan leaves open keeps its stored value")

	sent, changed, _ = gitPullRequestMergeOptionsChanged(ctx, plan, types.ObjectNull(gitPullRequestMergeOptionsAttrTypes))
	assert.True(t, changed, "options on a pull request that has none are new")
	assert.True(t, *sent.DisableRenames)

	sent, changed, _ = gitPullRequestMergeOptionsChanged(ctx, types.ObjectUnknown(gitPullRequestMergeOptionsAttrTypes), stored)
	assert.False(t, changed)
	assert.Nil(t, sent)
}

func TestFlattenGitPullRequestMergeOptions(t *testing.T) {
	planned := gitPullRequestTestMergeOptions(t, types.BoolValue(true), types.BoolUnknown(), types.BoolUnknown())

	t.Run("a write response without options keeps the plan and settles what it left open", func(t *testing.T) {
		got, diags := flattenGitPullRequestMergeOptions(context.Background(), planned, nil, true)
		require.False(t, diags.HasError())
		assert.True(t, got.Attributes()["conflict_authorship_commits"].(types.Bool).ValueBool())
		assert.False(t, got.Attributes()["disable_renames"].(types.Bool).IsUnknown())
		assert.False(t, got.Attributes()["disable_renames"].(types.Bool).ValueBool())
	})
	t.Run("a read without options means the service has none", func(t *testing.T) {
		got, _ := flattenGitPullRequestMergeOptions(context.Background(), planned, nil, false)
		assert.True(t, got.IsNull())
	})
	t.Run("a plan that is unknown stays null for a write response without options", func(t *testing.T) {
		got, _ := flattenGitPullRequestMergeOptions(context.Background(), types.ObjectUnknown(gitPullRequestMergeOptionsAttrTypes), nil, true)
		assert.True(t, got.IsNull())
	})
	t.Run("the service's values replace the stored ones", func(t *testing.T) {
		got, diags := flattenGitPullRequestMergeOptions(context.Background(), planned, &git.GitPullRequestMergeOptions{
			DisableRenames: converter.Bool(true), ConflictAuthorshipCommits: converter.Bool(false),
		}, false)
		require.False(t, diags.HasError())
		assert.False(t, got.Attributes()["conflict_authorship_commits"].(types.Bool).ValueBool())
		assert.True(t, got.Attributes()["disable_renames"].(types.Bool).ValueBool())
		assert.False(t, got.Attributes()["detect_rename_false_positives"].(types.Bool).ValueBool())
	})
}

func TestGitPullRequestWithMergeState_takesTheLatestRead(t *testing.T) {
	m, _ := flattenGitPullRequest(context.Background(), gitPullRequestModel{}, gitPullRequestTestAPI(), false)
	latest := gitPullRequestTestAPI()
	failure := git.PullRequestMergeFailureTypeValues.Unknown
	latest.MergeFailureType = &failure
	latest.Commits = &[]git.GitCommitRef{{CommitId: converter.String("zzzz")}}
	latest.Reviewers = &[]git.IdentityRefWithVote{{Id: converter.String("r1")}}

	m = gitPullRequestWithMergeState(m, latest)
	assert.Equal(t, "unknown", m.MergeFailureType.ValueString())
	var commits []string
	require.False(t, m.CommitIDs.ElementsAs(context.Background(), &commits, false).HasError())
	assert.Equal(t, []string{"zzzz"}, commits)
	assert.Len(t, m.Reviewers.Elements(), 1)
}

func TestGitPullRequestWorkItemSet(t *testing.T) {
	ids := func(set types.Set) []int64 {
		out, diags := gitPullRequestWorkItemIDs(context.Background(), set)
		require.False(t, diags.HasError())
		return out
	}
	refs := &[]webapi.ResourceRef{{Id: converter.String("12")}, {Id: converter.String("5")}, {}, {Id: converter.String("not-a-number")}}
	assert.Equal(t, []int64{5, 12}, ids(gitPullRequestWorkItemSet(types.SetNull(types.Int64Type), refs)))

	assert.Empty(t, gitPullRequestWorkItemSet(types.SetNull(types.Int64Type), &[]webapi.ResourceRef{}).Elements())
	assert.Empty(t, gitPullRequestWorkItemSet(types.SetUnknown(types.Int64Type), nil).Elements(), "an open plan settles to the empty set")
	kept := types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(3)})
	assert.Equal(t, kept, gitPullRequestWorkItemSet(kept, nil), "a response that reports none keeps what is stored")
}

func TestGitPullRequestIDDiffAndSameArtifact(t *testing.T) {
	add, remove := gitPullRequestIDDiff([]int64{1, 2, 3}, []int64{2, 3, 4})
	assert.Equal(t, []int64{4}, add)
	assert.Equal(t, []int64{1}, remove)
	add, remove = gitPullRequestIDDiff(nil, nil)
	assert.Empty(t, add)
	assert.Empty(t, remove)

	assert.True(t, gitPullRequestSameArtifact("vstfs:///Git/PullRequestId/p%2Fr%2F4", "vstfs:///Git/PullRequestId/p/r/4"))
	assert.True(t, gitPullRequestSameArtifact("vstfs:///Git/PullRequestId/p%2fr%2f4", "vstfs:///Git/PullRequestId/P%2Fr%2F4"))
	assert.False(t, gitPullRequestSameArtifact("vstfs:///Git/PullRequestId/p%2Fr%2F4", "vstfs:///Git/PullRequestId/p%2Fr%2F5"))
}

package git

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
)

// gitPullRequestReviewerFlags are the writable flags of a reviewer.
type gitPullRequestReviewerFlags struct {
	isRequired  bool
	isFlagged   bool
	hasDeclined bool
}

// gitPullRequestReviewerFlagsOf reads the flags the service reports; one it does not report is false.
func gitPullRequestReviewerFlagsOf(rv *git.IdentityRefWithVote) gitPullRequestReviewerFlags {
	flags := gitPullRequestReviewerFlags{}
	if rv == nil {
		return flags
	}
	if rv.IsRequired != nil {
		flags.isRequired = *rv.IsRequired
	}
	if rv.IsFlagged != nil {
		flags.isFlagged = *rv.IsFlagged
	}
	if rv.HasDeclined != nil {
		flags.hasDeclined = *rv.HasDeclined
	}
	return flags
}

// flattenGitPullRequestReviewer copies the reviewer as the service reports it into the model: the
// four attributes that address it are kept as they are.
func flattenGitPullRequestReviewer(prev gitPullRequestReviewerModel, rv *git.IdentityRefWithVote) (gitPullRequestReviewerModel, diag.Diagnostics) {
	next := prev
	flags := gitPullRequestReviewerFlagsOf(rv)
	next.IsRequired = types.BoolValue(flags.isRequired)
	next.IsFlagged = types.BoolValue(flags.isFlagged)
	next.HasDeclined = types.BoolValue(flags.hasDeclined)

	next.Vote = types.Int64Value(0)
	if rv.Vote != nil {
		next.Vote = types.Int64Value(int64(*rv.Vote))
	}
	next.DisplayName = types.StringValue(gitPullRequestReviewerString(rv.DisplayName))
	next.Descriptor = types.StringValue(gitPullRequestReviewerString(rv.Descriptor))
	next.IsDeletedInOrigin = types.BoolValue(rv.IsDeletedInOrigin != nil && *rv.IsDeletedInOrigin)

	votedFor := make([]attr.Value, 0)
	if rv.VotedFor != nil {
		for _, group := range *rv.VotedFor {
			vote := int64(0)
			if group.Vote != nil {
				vote = int64(*group.Vote)
			}
			obj, d := types.ObjectValue(gitPullRequestReviewerVotedForAttrTypes, map[string]attr.Value{
				"id":           types.StringValue(gitPullRequestReviewerString(group.Id)),
				"display_name": types.StringValue(gitPullRequestReviewerString(group.DisplayName)),
				"unique_name":  types.StringValue(gitPullRequestReviewerString(group.UniqueName)),
				"vote":         types.Int64Value(vote),
			})
			if d.HasError() {
				return prev, d
			}
			votedFor = append(votedFor, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitPullRequestReviewerVotedForAttrTypes}, votedFor)
	if diags.HasError() {
		return prev, diags
	}
	next.VotedFor = list
	return next, nil
}

func gitPullRequestReviewerString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

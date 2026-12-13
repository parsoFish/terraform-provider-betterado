package git

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitPullRequestMergeOptionsModel is the merge_options object.
type gitPullRequestMergeOptionsModel struct {
	ConflictAuthorshipCommits  types.Bool `tfsdk:"conflict_authorship_commits"`
	DetectRenameFalsePositives types.Bool `tfsdk:"detect_rename_false_positives"`
	DisableRenames             types.Bool `tfsdk:"disable_renames"`
}

// gitPullRequestOptionalString maps an optional API string: nothing is null.
func gitPullRequestOptionalString(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// gitPullRequestCommitID is the commit ID of a commit reference, null when there is none.
func gitPullRequestCommitID(c *git.GitCommitRef) types.String {
	if c == nil {
		return types.StringNull()
	}
	return gitPullRequestOptionalString(c.CommitId)
}

// gitPullRequestWithMergeState sets the fields that describe the merge job of the pull request: they
// are computed, so the latest read is the value even when it is a moment behind.
func gitPullRequestWithMergeState(m gitPullRequestModel, pr *git.GitPullRequest) gitPullRequestModel {
	m.LastMergeCommitID = gitPullRequestCommitID(pr.LastMergeCommit)
	m.LastMergeSourceCommitID = gitPullRequestCommitID(pr.LastMergeSourceCommit)
	m.LastMergeTargetCommitID = gitPullRequestCommitID(pr.LastMergeTargetCommit)
	m.MergeFailureMessage = gitPullRequestOptionalString(pr.MergeFailureMessage)
	m.MergeFailureType = types.StringNull()
	if pr.MergeFailureType != nil {
		m.MergeFailureType = types.StringValue(string(*pr.MergeFailureType))
	}
	m.MergeStatus = types.StringNull()
	if pr.MergeStatus != nil {
		m.MergeStatus = types.StringValue(string(*pr.MergeStatus))
	}
	m.SupportsIterations = types.BoolValue(pr.SupportsIterations != nil && *pr.SupportsIterations)
	m.HasMultipleMergeBases = types.BoolValue(pr.HasMultipleMergeBases != nil && *pr.HasMultipleMergeBases)
	m.CommitIDs = gitPullRequestCommitList(m.CommitIDs, pr.Commits)
	m.Reviewers = gitPullRequestReviewerList(pr.Reviewers)
	return m
}

// gitPullRequestReviewerList maps the reviewers of the pull request; none is an empty list.
func gitPullRequestReviewerList(reviewers *[]git.IdentityRefWithVote) types.List {
	elemType := types.ObjectType{AttrTypes: gitPullRequestReviewerAttrTypes}
	elems := []attr.Value{}
	if reviewers != nil {
		for _, rv := range *reviewers {
			elems = append(elems, types.ObjectValueMust(gitPullRequestReviewerAttrTypes, map[string]attr.Value{
				"id":           gitPullRequestOptionalString(rv.Id),
				"display_name": gitPullRequestOptionalString(rv.DisplayName),
				"unique_name":  gitPullRequestOptionalString(rv.UniqueName),
				"vote":         types.Int64Value(int64(gitPullRequestInt(rv.Vote))),
				"is_required":  types.BoolValue(rv.IsRequired != nil && *rv.IsRequired),
				"has_declined": types.BoolValue(rv.HasDeclined != nil && *rv.HasDeclined),
				"is_flagged":   types.BoolValue(rv.IsFlagged != nil && *rv.IsFlagged),
			}))
		}
	}
	return types.ListValueMust(elemType, elems)
}

func gitPullRequestInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// expandGitPullRequestMergeOptions reads the merge_options object, setting only the options that carry
// a configured or stored value. A null or unknown object yields nil.
func expandGitPullRequestMergeOptions(ctx context.Context, obj basetypes.ObjectValue) (*git.GitPullRequestMergeOptions, diag.Diagnostics) {
	if !gitPullRequestKnown(obj) {
		return nil, nil
	}
	var m gitPullRequestMergeOptionsModel
	if diags := obj.As(ctx, &m, basetypes.ObjectAsOptions{}); diags.HasError() {
		return nil, diags
	}
	out := &git.GitPullRequestMergeOptions{}
	if gitPullRequestKnown(m.ConflictAuthorshipCommits) {
		out.ConflictAuthorshipCommits = converter.Bool(m.ConflictAuthorshipCommits.ValueBool())
	}
	if gitPullRequestKnown(m.DetectRenameFalsePositives) {
		out.DetectRenameFalsePositives = converter.Bool(m.DetectRenameFalsePositives.ValueBool())
	}
	if gitPullRequestKnown(m.DisableRenames) {
		out.DisableRenames = converter.Bool(m.DisableRenames.ValueBool())
	}
	return out, nil
}

// gitPullRequestMergeOptionsChanged returns the merge options to send and whether the planned ones
// set anything the stored ones do not hold: options the plan leaves open take the stored value.
func gitPullRequestMergeOptionsChanged(ctx context.Context, plan, state basetypes.ObjectValue) (*git.GitPullRequestMergeOptions, bool, diag.Diagnostics) {
	planned, diags := expandGitPullRequestMergeOptions(ctx, plan)
	if diags.HasError() || planned == nil {
		return nil, false, diags
	}
	stored, diags := expandGitPullRequestMergeOptions(ctx, state)
	if diags.HasError() {
		return nil, false, diags
	}
	if stored == nil {
		return planned, true, nil
	}
	changed := false
	planned.ConflictAuthorshipCommits, changed = gitPullRequestFill(planned.ConflictAuthorshipCommits, stored.ConflictAuthorshipCommits, changed)
	planned.DetectRenameFalsePositives, changed = gitPullRequestFill(planned.DetectRenameFalsePositives, stored.DetectRenameFalsePositives, changed)
	planned.DisableRenames, changed = gitPullRequestFill(planned.DisableRenames, stored.DisableRenames, changed)
	return planned, changed, nil
}

// flattenGitPullRequestMergeOptions maps the merge options. A write response without them keeps the
// planned object, with the options the plan left open settled to false; a read without them has none.
func flattenGitPullRequestMergeOptions(ctx context.Context, prev types.Object, api *git.GitPullRequestMergeOptions, fromWrite bool) (types.Object, diag.Diagnostics) {
	null := types.ObjectNull(gitPullRequestMergeOptionsAttrTypes)
	var prevModel gitPullRequestMergeOptionsModel
	if gitPullRequestKnown(prev) {
		if diags := prev.As(ctx, &prevModel, basetypes.ObjectAsOptions{}); diags.HasError() {
			return null, diags
		}
	}
	if api == nil {
		if !fromWrite || !gitPullRequestKnown(prev) {
			return null, nil
		}
		api = &git.GitPullRequestMergeOptions{}
	}
	pick := func(got *bool, planned types.Bool) types.Bool {
		switch {
		case got != nil:
			return types.BoolValue(*got)
		case fromWrite && gitPullRequestKnown(planned):
			return planned
		default:
			return types.BoolValue(false)
		}
	}
	return types.ObjectValue(gitPullRequestMergeOptionsAttrTypes, map[string]attr.Value{
		"conflict_authorship_commits":   pick(api.ConflictAuthorshipCommits, prevModel.ConflictAuthorshipCommits),
		"detect_rename_false_positives": pick(api.DetectRenameFalsePositives, prevModel.DetectRenameFalsePositives),
		"disable_renames":               pick(api.DisableRenames, prevModel.DisableRenames),
	})
}

// gitPullRequestSourceRepository maps the repository of the source branch of a pull request from a
// fork. A write response that omits it keeps the planned value; a read without it has none.
func gitPullRequestSourceRepository(prev types.String, fork *git.GitForkRef, fromWrite bool) types.String {
	if fork != nil && fork.Repository != nil && fork.Repository.Id != nil {
		return gitPullRequestKeep(prev, fork.Repository.Id.String(), strings.EqualFold)
	}
	if fromWrite && gitPullRequestKnown(prev) {
		return prev
	}
	return types.StringNull()
}

// gitPullRequestWorkItemSet maps the work item references of the pull request. A response that has
// none to report keeps what is stored, and settles a plan that left it open to the empty set.
func gitPullRequestWorkItemSet(prev types.Set, refs *[]webapi.ResourceRef) types.Set {
	if refs == nil {
		if gitPullRequestKnown(prev) {
			return prev
		}
		return types.SetValueMust(types.Int64Type, []attr.Value{})
	}
	ids := make([]int64, 0, len(*refs))
	for _, ref := range *refs {
		if ref.Id == nil {
			continue
		}
		id, err := strconv.ParseInt(*ref.Id, 10, 64)
		if err != nil {
			continue // not a work item ID: nothing to link
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	elems := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		elems = append(elems, types.Int64Value(id))
	}
	return types.SetValueMust(types.Int64Type, elems)
}

// gitPullRequestSourceRef is the source branch of a pull request. For a pull request from a fork the
// service reports a ref of its own (`refs/pull/<id>/source`) as the source ref name and keeps the
// branch of the fork in forkSource.
func gitPullRequestSourceRef(pr *git.GitPullRequest) string {
	if pr.ForkSource != nil && pr.ForkSource.Name != nil && *pr.ForkSource.Name != "" {
		return *pr.ForkSource.Name
	}
	if pr.SourceRefName == nil {
		return ""
	}
	return *pr.SourceRefName
}

package git

import (
	"context"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitPullRequestBranchRequiresReplace replaces the pull request when a branch changes to another
// branch; the short and the full spelling of one branch are the same.
func gitPullRequestBranchRequiresReplace() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = gitPullRequestKnown(req.PlanValue) && gitPullRequestKnown(req.StateValue) &&
				!gitPullRequestSameBranch(req.PlanValue.ValueString(), req.StateValue.ValueString())
		},
		"Replaces the pull request when the branch changes.",
		"Replaces the pull request when the branch changes.",
	)
}

// expandGitPullRequestCompletionOptions reads the completion_options object, setting only the
// options that carry a configured or stored value. A null or unknown object yields nil.
func expandGitPullRequestCompletionOptions(ctx context.Context, obj basetypes.ObjectValue) (*git.GitPullRequestCompletionOptions, diag.Diagnostics) {
	if !gitPullRequestKnown(obj) {
		return nil, nil
	}
	var m gitPullRequestCompletionModel
	if diags := obj.As(ctx, &m, basetypes.ObjectAsOptions{}); diags.HasError() {
		return nil, diags
	}

	out := &git.GitPullRequestCompletionOptions{}
	if gitPullRequestKnown(m.AutoCompleteIgnoreConfigIDs) {
		var ids []int64
		if diags := m.AutoCompleteIgnoreConfigIDs.ElementsAs(ctx, &ids, false); diags.HasError() {
			return nil, diags
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		converted := make([]int, 0, len(ids))
		for _, id := range ids {
			converted = append(converted, int(id))
		}
		out.AutoCompleteIgnoreConfigIds = &converted
	}
	if gitPullRequestKnown(m.BypassPolicy) {
		out.BypassPolicy = converter.Bool(m.BypassPolicy.ValueBool())
	}
	if gitPullRequestKnown(m.BypassReason) {
		out.BypassReason = converter.String(m.BypassReason.ValueString())
	}
	if gitPullRequestKnown(m.DeleteSourceBranch) {
		out.DeleteSourceBranch = converter.Bool(m.DeleteSourceBranch.ValueBool())
	}
	if gitPullRequestKnown(m.MergeCommitMessage) {
		out.MergeCommitMessage = converter.String(m.MergeCommitMessage.ValueString())
	}
	if gitPullRequestKnown(m.MergeStrategy) {
		strategy := git.GitPullRequestMergeStrategy(m.MergeStrategy.ValueString())
		out.MergeStrategy = &strategy
	}
	if gitPullRequestKnown(m.TransitionWorkItems) {
		out.TransitionWorkItems = converter.Bool(m.TransitionWorkItems.ValueBool())
	}
	return out, nil
}

// gitPullRequestCompletionChanged reports whether the planned completion options set anything the
// stored ones do not already hold, and returns the options to send: the planned ones, completed
// with the stored ones for every option the plan leaves open.
func gitPullRequestCompletionChanged(ctx context.Context, plan, state basetypes.ObjectValue) (*git.GitPullRequestCompletionOptions, bool, diag.Diagnostics) {
	planned, diags := expandGitPullRequestCompletionOptions(ctx, plan)
	if diags.HasError() || planned == nil {
		return nil, false, diags
	}
	stored, diags := expandGitPullRequestCompletionOptions(ctx, state)
	if diags.HasError() {
		return nil, false, diags
	}
	if stored == nil {
		return planned, true, nil
	}

	changed := false
	if planned.AutoCompleteIgnoreConfigIds == nil {
		planned.AutoCompleteIgnoreConfigIds = stored.AutoCompleteIgnoreConfigIds
	} else if !gitPullRequestSameInts(planned.AutoCompleteIgnoreConfigIds, stored.AutoCompleteIgnoreConfigIds) {
		changed = true
	}
	planned.BypassPolicy, changed = gitPullRequestFill(planned.BypassPolicy, stored.BypassPolicy, changed)
	planned.BypassReason, changed = gitPullRequestFill(planned.BypassReason, stored.BypassReason, changed)
	planned.DeleteSourceBranch, changed = gitPullRequestFill(planned.DeleteSourceBranch, stored.DeleteSourceBranch, changed)
	planned.MergeCommitMessage, changed = gitPullRequestFill(planned.MergeCommitMessage, stored.MergeCommitMessage, changed)
	planned.MergeStrategy, changed = gitPullRequestFill(planned.MergeStrategy, stored.MergeStrategy, changed)
	planned.TransitionWorkItems, changed = gitPullRequestFill(planned.TransitionWorkItems, stored.TransitionWorkItems, changed)
	return planned, changed, nil
}

// gitPullRequestFill takes the stored value when the plan leaves the option open, and notes a
// planned value that differs from the stored one.
func gitPullRequestFill[T comparable](planned, stored *T, changed bool) (*T, bool) {
	if planned == nil {
		return stored, changed
	}
	if stored == nil || *stored != *planned {
		return planned, true
	}
	return planned, changed
}

func gitPullRequestSameInts(a, b *[]int) bool {
	var left, right []int
	if a != nil {
		left = *a
	}
	if b != nil {
		right = *b
	}
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// gitPullRequestAutoCompleteBy is the autoCompleteSetBy value that turns auto-complete on for the
// identity, or off for an empty one.
func gitPullRequestAutoCompleteBy(identityID string) *webapi.IdentityRef {
	if identityID == "" {
		identityID = gitPullRequestNoIdentity
	}
	return &webapi.IdentityRef{Id: converter.String(identityID)}
}

// gitPullRequestReflects reports whether a pull request read from the service shows what a write
// asked for. The service can still answer with the earlier object for a moment after a write.
func gitPullRequestReflects(got, want *git.GitPullRequest) bool {
	if got == nil {
		return false
	}
	if want.Title != nil && (got.Title == nil || *got.Title != *want.Title) {
		return false
	}
	if want.Description != nil {
		have := ""
		if got.Description != nil {
			have = *got.Description
		}
		if have != *want.Description {
			return false
		}
	}
	if want.TargetRefName != nil && (got.TargetRefName == nil || !gitPullRequestSameBranch(*got.TargetRefName, *want.TargetRefName)) {
		return false
	}
	if want.IsDraft != nil && (got.IsDraft != nil && *got.IsDraft) != *want.IsDraft {
		return false
	}
	if want.Status != nil {
		if got.Status == nil || *got.Status != *want.Status {
			return false
		}
		if *want.Status != git.PullRequestStatusValues.Active && got.ClosedDate == nil {
			return false
		}
	}
	if want.AutoCompleteSetBy != nil && want.AutoCompleteSetBy.Id != nil {
		set := got.AutoCompleteSetBy != nil && got.AutoCompleteSetBy.Id != nil && *got.AutoCompleteSetBy.Id != gitPullRequestNoIdentity
		if *want.AutoCompleteSetBy.Id == gitPullRequestNoIdentity {
			return !set
		}
		return set && strings.EqualFold(*got.AutoCompleteSetBy.Id, *want.AutoCompleteSetBy.Id)
	}
	return true
}

package git

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// gitPullRequestNoIdentity is the identity ID the service reads as "nobody"; sending it as
// autoCompleteSetBy turns auto-complete off.
const gitPullRequestNoIdentity = "00000000-0000-0000-0000-000000000000"

// gitPullRequestCompletionModel is the completion_options object.
type gitPullRequestCompletionModel struct {
	AutoCompleteIgnoreConfigIDs types.Set    `tfsdk:"auto_complete_ignore_config_ids"`
	BypassPolicy                types.Bool   `tfsdk:"bypass_policy"`
	BypassReason                types.String `tfsdk:"bypass_reason"`
	DeleteSourceBranch          types.Bool   `tfsdk:"delete_source_branch"`
	MergeCommitMessage          types.String `tfsdk:"merge_commit_message"`
	MergeStrategy               types.String `tfsdk:"merge_strategy"`
	TransitionWorkItems         types.Bool   `tfsdk:"transition_work_items"`
}

// gitPullRequestRefName is the full ref name of a branch given by its short or full name.
func gitPullRequestRefName(branch string) string {
	return withPrefix(REF_BRANCH_PREFIX, branch)
}

// gitPullRequestKnown reports whether v carries a configured or stored value.
func gitPullRequestKnown(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

func gitPullRequestTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func gitPullRequestIdentity(ref *webapi.IdentityRef) types.Object {
	null := types.ObjectNull(gitPullRequestIdentityAttrTypes)
	if ref == nil || ref.Id == nil || *ref.Id == "" || *ref.Id == gitPullRequestNoIdentity {
		return null
	}
	str := func(s *string) attr.Value {
		if s == nil {
			return types.StringNull()
		}
		return types.StringValue(*s)
	}
	return types.ObjectValueMust(gitPullRequestIdentityAttrTypes, map[string]attr.Value{
		"id":           types.StringValue(*ref.Id),
		"display_name": str(ref.DisplayName),
		"unique_name":  str(ref.UniqueName),
	})
}

// gitPullRequestFromWrite marks a PullRequest that is a write's own response: a field it leaves out
// is unknown to us and keeps the planned value, where in a read it means the service has none.
type gitPullRequestFromWrite bool

// flattenGitPullRequest builds the state model from an API pull request. prev supplies the spelling
// of what the practitioner configured and, for a write response, the values the response omits.
func flattenGitPullRequest(ctx context.Context, prev gitPullRequestModel, pr *git.GitPullRequest, fromWrite gitPullRequestFromWrite) (gitPullRequestModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := prev

	if pr.PullRequestId != nil {
		m.PullRequestID = types.Int64Value(int64(*pr.PullRequestId))
	}
	if repo := pr.Repository; repo != nil {
		if repo.Id != nil {
			m.RepositoryID = gitPullRequestKeep(prev.RepositoryID, repo.Id.String(), strings.EqualFold)
		}
		if repo.Project != nil {
			m.ProjectID = gitPullRequestKeepProject(prev.ProjectID, repo.Project)
		}
	}
	if gitPullRequestKnown(m.RepositoryID) && gitPullRequestKnown(m.PullRequestID) {
		m.ID = types.StringValue(fmt.Sprintf("%s/%d", m.RepositoryID.ValueString(), m.PullRequestID.ValueInt64()))
	}

	if source := gitPullRequestSourceRef(pr); source != "" {
		m.SourceBranch = gitPullRequestKeep(prev.SourceBranch, source, gitPullRequestSameBranch)
	}
	if pr.TargetRefName != nil {
		m.TargetBranch = gitPullRequestKeep(prev.TargetBranch, *pr.TargetRefName, gitPullRequestSameBranch)
	}
	if pr.Title != nil {
		m.Title = types.StringValue(*pr.Title)
	}
	m.Description = gitPullRequestDescription(prev.Description, pr.Description, bool(fromWrite))

	m.IsDraft = types.BoolValue(pr.IsDraft != nil && *pr.IsDraft)
	if pr.Status != nil && *pr.Status != git.PullRequestStatusValues.NotSet {
		m.Status = types.StringValue(string(*pr.Status))
	} else if !gitPullRequestKnown(m.Status) {
		m.Status = types.StringValue(gitPullRequestStatusActive)
	}

	m.AutoCompleteSetBy = gitPullRequestIdentity(pr.AutoCompleteSetBy)
	m.AutoComplete = types.BoolValue(!m.AutoCompleteSetBy.IsNull())
	m.CreatedBy = gitPullRequestIdentity(pr.CreatedBy)
	m.ClosedBy = gitPullRequestIdentity(pr.ClosedBy)
	m.CreationDate = gitPullRequestTime(pr.CreationDate)
	m.ClosedDate = gitPullRequestTime(pr.ClosedDate)
	m.ArtifactID = types.StringNull()
	if pr.ArtifactId != nil {
		m.ArtifactID = types.StringValue(*pr.ArtifactId)
	}

	var d diag.Diagnostics
	m.CompletionOptions, d = flattenGitPullRequestCompletionOptions(ctx, prev.CompletionOptions, pr.CompletionOptions, bool(fromWrite))
	diags.Append(d...)

	switch {
	case pr.Labels != nil:
		m.Labels = gitPullRequestLabelSet(pr.Labels)
	case !gitPullRequestKnown(prev.Labels):
		m.Labels = types.SetValueMust(types.StringType, []attr.Value{})
	}

	m = gitPullRequestWithMergeState(m, pr)
	m.MergeOptions, d = flattenGitPullRequestMergeOptions(ctx, prev.MergeOptions, pr.MergeOptions, bool(fromWrite))
	diags.Append(d...)
	m.SourceRepositoryID = gitPullRequestSourceRepository(prev.SourceRepositoryID, pr.ForkSource, bool(fromWrite))
	m.WorkItemIDs = gitPullRequestWorkItemSet(prev.WorkItemIDs, pr.WorkItemRefs)
	if !gitPullRequestKnown(prev.Properties) {
		m.Properties = types.MapValueMust(types.StringType, map[string]attr.Value{})
	}
	return m, diags
}

// gitPullRequestKeep returns the stored spelling when it names the same thing as the API value.
func gitPullRequestKeep(prev types.String, api string, same func(a, b string) bool) types.String {
	if gitPullRequestKnown(prev) && same(prev.ValueString(), api) {
		return prev
	}
	return types.StringValue(api)
}

func gitPullRequestSameBranch(a, b string) bool {
	return gitPullRequestRefName(a) == gitPullRequestRefName(b)
}

// gitPullRequestKeepProject keeps a configured project given by id or by name.
func gitPullRequestKeepProject(prev types.String, project *core.TeamProjectReference) types.String {
	if project.Id == nil {
		return prev
	}
	if gitPullRequestKnown(prev) {
		if strings.EqualFold(prev.ValueString(), project.Id.String()) ||
			(project.Name != nil && strings.EqualFold(prev.ValueString(), *project.Name)) {
			return prev
		}
	}
	return types.StringValue(project.Id.String())
}

// gitPullRequestDescription maps the description: the service reports none as an absent or empty value.
func gitPullRequestDescription(prev types.String, api *string, fromWrite bool) types.String {
	if api == nil && fromWrite && gitPullRequestKnown(prev) {
		return prev
	}
	if api == nil || *api == "" {
		if gitPullRequestKnown(prev) && prev.ValueString() == "" {
			return prev
		}
		return types.StringNull()
	}
	return types.StringValue(*api)
}

func gitPullRequestLabelSet(labels *[]core.WebApiTagDefinition) types.Set {
	elems := []attr.Value{}
	for _, l := range *labels {
		if l.Name == nil || (l.Active != nil && !*l.Active) {
			continue
		}
		elems = append(elems, types.StringValue(*l.Name))
	}
	return types.SetValueMust(types.StringType, elems)
}

func gitPullRequestCommitList(prev types.List, commits *[]git.GitCommitRef) types.List {
	if commits == nil {
		if gitPullRequestKnown(prev) {
			return prev
		}
		return types.ListNull(types.StringType)
	}
	elems := []attr.Value{}
	for _, c := range *commits {
		if c.CommitId != nil {
			elems = append(elems, types.StringValue(*c.CommitId))
		}
	}
	return types.ListValueMust(types.StringType, elems)
}

// flattenGitPullRequestCompletionOptions maps the completion options. A write response without them
// keeps the planned object; a read without them has none.
func flattenGitPullRequestCompletionOptions(ctx context.Context, prev types.Object, api *git.GitPullRequestCompletionOptions, fromWrite bool) (types.Object, diag.Diagnostics) {
	null := types.ObjectNull(gitPullRequestCompletionAttrTypes)
	if api == nil {
		if fromWrite && gitPullRequestKnown(prev) {
			return gitPullRequestResolveCompletion(prev)
		}
		return null, nil
	}

	var prevModel gitPullRequestCompletionModel
	if gitPullRequestKnown(prev) {
		if diags := prev.As(ctx, &prevModel, basetypes.ObjectAsOptions{}); diags.HasError() {
			return null, diags
		}
	}

	ids := []int64{}
	if api.AutoCompleteIgnoreConfigIds != nil {
		for _, id := range *api.AutoCompleteIgnoreConfigIds {
			ids = append(ids, int64(id))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	idValues := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		idValues = append(idValues, types.Int64Value(id))
	}

	strategy := types.StringNull()
	if api.MergeStrategy != nil {
		strategy = types.StringValue(string(*api.MergeStrategy))
	}
	return types.ObjectValue(gitPullRequestCompletionAttrTypes, map[string]attr.Value{
		"auto_complete_ignore_config_ids": types.SetValueMust(types.Int64Type, idValues),
		"bypass_policy":                   types.BoolValue(api.BypassPolicy != nil && *api.BypassPolicy),
		"bypass_reason":                   gitPullRequestDescription(prevModel.BypassReason, api.BypassReason, false),
		"delete_source_branch":            types.BoolValue(api.DeleteSourceBranch != nil && *api.DeleteSourceBranch),
		"merge_commit_message":            gitPullRequestDescription(prevModel.MergeCommitMessage, api.MergeCommitMessage, false),
		"merge_strategy":                  strategy,
		"transition_work_items":           types.BoolValue(api.TransitionWorkItems != nil && *api.TransitionWorkItems),
	})
}

// gitPullRequestResolveCompletion turns the options a plan left open into values: state holds none unknown.
func gitPullRequestResolveCompletion(planned types.Object) (types.Object, diag.Diagnostics) {
	attrs := make(map[string]attr.Value, len(planned.Attributes()))
	for name, value := range planned.Attributes() {
		switch {
		case !value.IsUnknown():
			attrs[name] = value
		case name == "auto_complete_ignore_config_ids":
			attrs[name] = types.SetValueMust(types.Int64Type, []attr.Value{})
		case gitPullRequestCompletionAttrTypes[name].Equal(types.BoolType):
			attrs[name] = types.BoolValue(false)
		default:
			attrs[name] = types.StringNull()
		}
	}
	return types.ObjectValue(gitPullRequestCompletionAttrTypes, attrs)
}

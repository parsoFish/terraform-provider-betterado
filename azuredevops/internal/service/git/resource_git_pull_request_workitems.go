package git

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// gitPullRequestRepositoryRef is the repository a repository ID names.
func gitPullRequestRepositoryRef(id string) (*git.GitRepository, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("%q is not a repository ID: %w", id, err)
	}
	return &git.GitRepository{Id: &parsed}, nil
}

// gitPullRequestWorkItemIDs reads a work item set into sorted IDs; nil when it carries no value.
func gitPullRequestWorkItemIDs(ctx context.Context, set types.Set) ([]int64, diag.Diagnostics) {
	if !gitPullRequestKnown(set) {
		return nil, nil
	}
	var ids []int64
	diags := set.ElementsAs(ctx, &ids, false)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, diags
}

// gitPullRequestSameIDs reports whether two sorted ID lists are the same.
func gitPullRequestSameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// getPullRequestWorkItemRefs reads the work items linked to the pull request.
func (r *gitPullRequestResource) getPullRequestWorkItemRefs(ctx context.Context, ref gitPullRequestRef) (*[]webapi.ResourceRef, error) {
	args := git.GetPullRequestWorkItemRefsArgs{
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.id),
	}
	if ref.project != "" {
		args.Project = converter.String(ref.project)
	}
	refs, err := r.clients.GitReposClient.GetPullRequestWorkItemRefs(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("reading the work items of pull request %s: %w", ref, err)
	}
	if refs == nil {
		refs = &[]webapi.ResourceRef{}
	}
	return refs, nil
}

// waitForWorkItems reads the work items of the pull request until they are exactly want, the timeout
// passes or the context ends. It returns the last references read and whether they matched.
func (r *gitPullRequestResource) waitForWorkItems(ctx context.Context, ref gitPullRequestRef, want []int64) (*[]webapi.ResourceRef, bool, error) {
	refs, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the work items of pull request %s", ref),
		Timeout:  r.settleTimeout,
		Interval: r.pollInterval,
	}, func(ctx context.Context) (*[]webapi.ResourceRef, bool, error) {
		refs, err := r.getPullRequestWorkItemRefs(ctx, ref)
		if err != nil {
			return nil, false, err
		}
		have := gitPullRequestWorkItemSet(types.SetNull(types.Int64Type), refs)
		haveIDs, diags := gitPullRequestWorkItemIDs(ctx, have)
		if diags.HasError() {
			return nil, false, fmt.Errorf("reading the work items of pull request %s: %v", ref, diags)
		}
		return refs, gitPullRequestSameIDs(haveIDs, want), nil
	})
	switch {
	case err == nil:
		return refs, true, nil
	case retry.IsTimeout(err) && !errors.Is(err, context.DeadlineExceeded):
		return refs, false, nil
	}
	return refs, false, err
}

// settleLinked sets what lives behind routes of their own, the work items and the properties, in the
// state a write produced. A configured value is waited for until the service shows it (work items) or
// is the one just written (properties); one the plan left open is read.
func (r *gitPullRequestResource) settleLinked(
	ctx context.Context, ref gitPullRequestRef, next, plan gitPullRequestModel, propertiesWritten bool,
) (gitPullRequestModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	want, d := gitPullRequestWorkItemIDs(ctx, plan.WorkItemIDs)
	diags.Append(d...)
	if diags.HasError() {
		return next, diags
	}
	var refs *[]webapi.ResourceRef
	if gitPullRequestKnown(plan.WorkItemIDs) {
		var ok bool
		var err error
		if refs, ok, err = r.waitForWorkItems(ctx, ref, want); err != nil {
			diags.AddError("Error reading pull request work items", err.Error())
			return next, diags
		}
		if !ok {
			diags.AddError("Error linking work items",
				fmt.Sprintf("pull request %s did not show the work items %v within %s", ref, want, r.settleTimeout))
			return next, diags
		}
	} else {
		var err error
		if refs, err = r.getPullRequestWorkItemRefs(ctx, ref); err != nil {
			diags.AddError("Error reading pull request work items", err.Error())
			return next, diags
		}
	}
	next.WorkItemIDs = gitPullRequestWorkItemSet(types.SetNull(types.Int64Type), refs)

	if propertiesWritten {
		next.Properties = plan.Properties
		return next, diags
	}
	props, err := r.getPullRequestProperties(ctx, ref)
	if err != nil {
		diags.AddError("Error reading pull request properties", err.Error())
		return next, diags
	}
	next.Properties = gitPullRequestPropertyValue(props)
	return next, diags
}

// gitPullRequestArtifactLinkRel is the relation type that links a work item to an artifact.
const gitPullRequestArtifactLinkRel = "ArtifactLink"

// gitPullRequestSameArtifact reports whether two artifact URLs name the same artifact: the service
// writes the separators of the ID percent-encoded, in either case.
func gitPullRequestSameArtifact(a, b string) bool {
	decode := func(s string) string {
		if out, err := url.PathUnescape(s); err == nil {
			return out
		}
		return s
	}
	return strings.EqualFold(decode(a), decode(b))
}

// syncWorkItemLinks links and unlinks work items so that the pull request is linked to the planned
// ones. The update of a pull request ignores its work item references: a link is the ArtifactLink
// relation of the work item.
func (r *gitPullRequestResource) syncWorkItemLinks(ctx context.Context, ref gitPullRequestRef, stored, plan gitPullRequestModel) error {
	if !gitPullRequestKnown(plan.WorkItemIDs) {
		return nil
	}
	want, diags := gitPullRequestWorkItemIDs(ctx, plan.WorkItemIDs)
	if diags.HasError() {
		return fmt.Errorf("reading work_item_ids: %v", diags)
	}
	have, diags := gitPullRequestWorkItemIDs(ctx, stored.WorkItemIDs)
	if diags.HasError() {
		return fmt.Errorf("reading the stored work_item_ids: %v", diags)
	}
	add, remove := gitPullRequestIDDiff(have, want)
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	if !gitPullRequestKnown(stored.ArtifactID) {
		return fmt.Errorf("pull request %s has no artifact ID to link work items to", ref)
	}
	artifact := stored.ArtifactID.ValueString()

	for _, id := range remove {
		if err := r.unlinkWorkItem(ctx, id, artifact); err != nil {
			return fmt.Errorf("unlinking work item %d from pull request %s: %w", id, ref, err)
		}
	}
	for _, id := range add {
		patch := []webapi.JsonPatchOperation{{
			Op:   &webapi.OperationValues.Add,
			Path: converter.String("/relations/-"),
			Value: workitemtracking.WorkItemRelation{
				Rel:        converter.String(gitPullRequestArtifactLinkRel),
				Url:        converter.String(artifact),
				Attributes: &map[string]interface{}{"name": "Pull Request"},
			},
		}}
		if _, err := r.clients.WorkItemTrackingClient.UpdateWorkItem(ctx, workitemtracking.UpdateWorkItemArgs{
			Id:       converter.Int(int(id)),
			Document: &patch,
		}); err != nil {
			return fmt.Errorf("linking work item %d to pull request %s: %w", id, ref, err)
		}
	}
	return nil
}

// unlinkWorkItem removes the link of the artifact from the work item. A work item that has no such
// link is already unlinked.
func (r *gitPullRequestResource) unlinkWorkItem(ctx context.Context, id int64, artifact string) error {
	expand := workitemtracking.WorkItemExpandValues.Relations
	item, err := r.clients.WorkItemTrackingClient.GetWorkItem(ctx, workitemtracking.GetWorkItemArgs{
		Id:     converter.Int(int(id)),
		Expand: &expand,
	})
	if err != nil {
		return fmt.Errorf("reading the work item: %w", err)
	}
	if item == nil || item.Relations == nil {
		return nil
	}
	for index, rel := range *item.Relations {
		if rel.Rel == nil || *rel.Rel != gitPullRequestArtifactLinkRel || rel.Url == nil || !gitPullRequestSameArtifact(*rel.Url, artifact) {
			continue
		}
		patch := []webapi.JsonPatchOperation{{
			Op:   &webapi.OperationValues.Remove,
			Path: converter.String(fmt.Sprintf("/relations/%d", index)),
		}}
		if _, err := r.clients.WorkItemTrackingClient.UpdateWorkItem(ctx, workitemtracking.UpdateWorkItemArgs{
			Id:       converter.Int(int(id)),
			Document: &patch,
		}); err != nil {
			return fmt.Errorf("removing the link: %w", err)
		}
		return nil
	}
	return nil
}

// gitPullRequestIDDiff returns the IDs to add and to remove to turn have into want.
func gitPullRequestIDDiff(have, want []int64) (add, remove []int64) {
	inHave := make(map[int64]bool, len(have))
	for _, id := range have {
		inHave[id] = true
	}
	inWant := make(map[int64]bool, len(want))
	for _, id := range want {
		inWant[id] = true
		if !inHave[id] {
			add = append(add, id)
		}
	}
	for _, id := range have {
		if !inWant[id] {
			remove = append(remove, id)
		}
	}
	return add, remove
}

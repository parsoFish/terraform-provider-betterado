package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Defaults of the wait that follows a reviewer write: the service can answer a read with the reviewer
// as it was before the write.
const (
	gitPullRequestReviewerPollInterval  = 2 * time.Second
	gitPullRequestReviewerSettleTimeout = 2 * time.Minute
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &gitPullRequestReviewerResource{}
	_ resource.ResourceWithConfigure   = &gitPullRequestReviewerResource{}
	_ resource.ResourceWithImportState = &gitPullRequestReviewerResource{}
)

// NewGitPullRequestReviewerResource is the factory function registered with the framework provider.
func NewGitPullRequestReviewerResource() resource.Resource {
	return &gitPullRequestReviewerResource{
		pollInterval:  gitPullRequestReviewerPollInterval,
		settleTimeout: gitPullRequestReviewerSettleTimeout,
	}
}

// gitPullRequestReviewerResource implements resource.Resource for betterado_git_pull_request_reviewer.
type gitPullRequestReviewerResource struct {
	clients       *client.AggregatedClient
	pollInterval  time.Duration
	settleTimeout time.Duration
}

func (r *gitPullRequestReviewerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request_reviewer"
}

func (r *gitPullRequestReviewerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.clients = clients
}

// gitPullRequestReviewerRef addresses one reviewer of one pull request.
type gitPullRequestReviewerRef struct {
	project       string
	repo          string
	pullRequestID int
	reviewerID    string
}

func (ref gitPullRequestReviewerRef) String() string {
	return fmt.Sprintf("%s/%s/%d/%s", ref.project, ref.repo, ref.pullRequestID, ref.reviewerID)
}

func gitPullRequestReviewerRefOf(m gitPullRequestReviewerModel) (gitPullRequestReviewerRef, error) {
	if m.ProjectID.IsNull() || m.ProjectID.IsUnknown() || m.RepositoryID.IsNull() || m.RepositoryID.IsUnknown() ||
		m.PullRequestID.IsNull() || m.PullRequestID.IsUnknown() || m.ReviewerID.IsNull() || m.ReviewerID.IsUnknown() {
		return gitPullRequestReviewerRef{}, fmt.Errorf("the state has no project_id, repository_id, pull_request_id or reviewer_id")
	}
	return gitPullRequestReviewerRef{
		project:       m.ProjectID.ValueString(),
		repo:          m.RepositoryID.ValueString(),
		pullRequestID: int(m.PullRequestID.ValueInt64()),
		reviewerID:    m.ReviewerID.ValueString(),
	}, nil
}

// gitPullRequestReviewerWanted is the flags a plan asks for; a flag the plan leaves unknown is false.
func gitPullRequestReviewerWanted(plan gitPullRequestReviewerModel) gitPullRequestReviewerFlags {
	return gitPullRequestReviewerFlags{
		isRequired:  plan.IsRequired.ValueBool(),
		isFlagged:   plan.IsFlagged.ValueBool(),
		hasDeclined: plan.HasDeclined.ValueBool(),
	}
}

// ---------- API calls --------------------------------------------------------

func (r *gitPullRequestReviewerResource) getReviewer(ctx context.Context, ref gitPullRequestReviewerRef) (*git.IdentityRefWithVote, error) {
	return r.clients.GitReposClient.GetPullRequestReviewer(ctx, git.GetPullRequestReviewerArgs{
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		ReviewerId:    converter.String(ref.reviewerID),
	})
}

// putReviewer adds the reviewer, or sets whether it is required. No vote is sent: the service would
// take it as the reviewer's own vote, and a re-send would reset the vote the reviewer cast.
func (r *gitPullRequestReviewerResource) putReviewer(ctx context.Context, ref gitPullRequestReviewerRef, isRequired bool) (*git.IdentityRefWithVote, error) {
	return r.clients.GitReposClient.CreatePullRequestReviewer(ctx, git.CreatePullRequestReviewerArgs{
		Reviewer:      &git.IdentityRefWithVote{Id: converter.String(ref.reviewerID), IsRequired: converter.Bool(isRequired)},
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		ReviewerId:    converter.String(ref.reviewerID),
	})
}

// patchReviewer sets the two flags the service lets a patch change.
func (r *gitPullRequestReviewerResource) patchReviewer(ctx context.Context, ref gitPullRequestReviewerRef, want gitPullRequestReviewerFlags) (*git.IdentityRefWithVote, error) {
	return r.clients.GitReposClient.UpdatePullRequestReviewer(ctx, git.UpdatePullRequestReviewerArgs{
		Reviewer: &git.IdentityRefWithVote{
			Id:          converter.String(ref.reviewerID),
			IsFlagged:   converter.Bool(want.isFlagged),
			HasDeclined: converter.Bool(want.hasDeclined),
		},
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		ReviewerId:    converter.String(ref.reviewerID),
	})
}

// settle returns the reviewer once it shows the wanted flags: the answer of the last write when it
// does, otherwise reads of the reviewer until they do. A read that fails is returned, and so is the
// timeout.
func (r *gitPullRequestReviewerResource) settle(
	ctx context.Context, ref gitPullRequestReviewerRef, last *git.IdentityRefWithVote, want gitPullRequestReviewerFlags,
) (*git.IdentityRefWithVote, error) {
	if last != nil && gitPullRequestReviewerFlagsOf(last) == want {
		return last, nil
	}
	rv, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("reviewer %s to show the written flags", ref),
		Timeout:   r.settleTimeout,
		Interval:  r.pollInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*git.IdentityRefWithVote, bool, error) {
		rv, err := r.getReviewer(ctx, ref)
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, false, err
			}
			return nil, false, fmt.Errorf("reading reviewer %s: %w", ref, err)
		}
		return rv, gitPullRequestReviewerFlagsOf(rv) == want, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("reviewer %s did not show is_required=%t is_flagged=%t has_declined=%t within %s",
				ref, want.isRequired, want.isFlagged, want.hasDeclined, t.Timeout)
		})
	}
	return rv, nil
}

// flattenReviewer copies the reviewer into the model. The reviewer routes do not report the graph
// descriptor, so it is resolved from the identity ID, once: it does not change for an identity.
func (r *gitPullRequestReviewerResource) flattenReviewer(
	ctx context.Context, ref gitPullRequestReviewerRef, prev gitPullRequestReviewerModel, rv *git.IdentityRefWithVote,
) (gitPullRequestReviewerModel, diag.Diagnostics) {
	reported := *rv
	switch {
	case gitPullRequestReviewerString(reported.Descriptor) != "":
	case !prev.Descriptor.IsNull() && !prev.Descriptor.IsUnknown() && prev.Descriptor.ValueString() != "":
		reported.Descriptor = converter.String(prev.Descriptor.ValueString())
	default:
		var diags diag.Diagnostics
		storageKey, err := uuid.Parse(ref.reviewerID)
		if err != nil {
			diags.AddError("Error reading pull request reviewer", fmt.Sprintf("reviewer_id %q is not a GUID: %v", ref.reviewerID, err))
			return prev, diags
		}
		descriptor, err := r.clients.GraphClient.GetDescriptor(ctx, graph.GetDescriptorArgs{StorageKey: &storageKey})
		switch {
		case err == nil && descriptor != nil && descriptor.Value != nil:
			reported.Descriptor = descriptor.Value
		case err == nil, utils.ResponseWasNotFound(err):
			// An identity with no graph subject (a legacy or deleted one) has no descriptor.
		default:
			diags.AddError("Error reading pull request reviewer", fmt.Sprintf("Resolving the descriptor of %s: %v", ref.reviewerID, err))
			return prev, diags
		}
	}
	return flattenGitPullRequestReviewer(prev, &reported)
}

// ---------- Create -----------------------------------------------------------

func (r *gitPullRequestReviewerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitPullRequestReviewerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestReviewerRefOf(plan)
	if err != nil {
		resp.Diagnostics.AddError("Error adding pull request reviewer", err.Error())
		return
	}
	want := gitPullRequestReviewerWanted(plan)

	added, err := r.putReviewer(ctx, ref, want.isRequired)
	if err != nil {
		resp.Diagnostics.AddError("Error adding pull request reviewer", fmt.Sprintf("Adding reviewer %s: %v", ref, err))
		return
	}
	if added == nil {
		resp.Diagnostics.AddError("Error adding pull request reviewer", fmt.Sprintf("the service returned no reviewer for %s", ref))
		return
	}

	// The reviewer exists now: it is stored at once, so a later failure leaves it tracked (and replaced)
	// instead of left behind.
	stored := plan
	stored.ID = types.StringValue(ref.String())
	next, diags := r.flattenReviewer(ctx, ref, stored, added)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
	if resp.Diagnostics.HasError() {
		return
	}

	last := added
	if want.isFlagged || want.hasDeclined {
		if last, err = r.patchReviewer(ctx, ref, want); err != nil {
			resp.Diagnostics.AddError("Error setting pull request reviewer flags", fmt.Sprintf("Updating reviewer %s: %v", ref, err))
			return
		}
	}
	settled, err := r.settle(ctx, ref, last, want)
	if err != nil {
		resp.Diagnostics.AddError("Error adding pull request reviewer", err.Error())
		return
	}
	final, diags := r.flattenReviewer(ctx, ref, next, settled)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &final)...)
}

// ---------- Read -------------------------------------------------------------

func (r *gitPullRequestReviewerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitPullRequestReviewerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestReviewerRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request reviewer", err.Error())
		return
	}
	rv, err := r.getReviewer(ctx, ref)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading pull request reviewer", fmt.Sprintf("Reading reviewer %s: %v", ref, err))
		return
	}
	// The service answers a reviewer that is not on the pull request with an empty object.
	if rv == nil || rv.Id == nil || *rv.Id == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	next, diags := r.flattenReviewer(ctx, ref, state, rv)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	next.ID = types.StringValue(ref.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// ---------- Update -----------------------------------------------------------

func (r *gitPullRequestReviewerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gitPullRequestReviewerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestReviewerRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error updating pull request reviewer", err.Error())
		return
	}
	want := gitPullRequestReviewerWanted(plan)
	stored := gitPullRequestReviewerFlags{
		isRequired:  state.IsRequired.ValueBool(),
		isFlagged:   state.IsFlagged.ValueBool(),
		hasDeclined: state.HasDeclined.ValueBool(),
	}

	var last *git.IdentityRefWithVote
	if want.isRequired != stored.isRequired {
		if last, err = r.putReviewer(ctx, ref, want.isRequired); err != nil {
			resp.Diagnostics.AddError("Error updating pull request reviewer", fmt.Sprintf("Updating reviewer %s: %v", ref, err))
			return
		}
	}
	if want.isFlagged != stored.isFlagged || want.hasDeclined != stored.hasDeclined {
		if last, err = r.patchReviewer(ctx, ref, want); err != nil {
			resp.Diagnostics.AddError("Error updating pull request reviewer", fmt.Sprintf("Updating reviewer %s: %v", ref, err))
			return
		}
	}
	settled, err := r.settle(ctx, ref, last, want)
	if err != nil {
		resp.Diagnostics.AddError("Error updating pull request reviewer", err.Error())
		return
	}
	next, diags := r.flattenReviewer(ctx, ref, plan, settled)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	next.ID = types.StringValue(ref.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// ---------- Delete -----------------------------------------------------------

func (r *gitPullRequestReviewerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitPullRequestReviewerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestReviewerRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error removing pull request reviewer", err.Error())
		return
	}
	err = r.clients.GitReposClient.DeletePullRequestReviewer(ctx, git.DeletePullRequestReviewerArgs{
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		ReviewerId:    converter.String(ref.reviewerID),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error removing pull request reviewer", fmt.Sprintf("Removing reviewer %s: %v", ref, err))
	}
}

// ---------- ImportState ------------------------------------------------------

func (r *gitPullRequestReviewerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ref, err := parseGitPullRequestReviewerImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ref.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), ref.project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("repository_id"), ref.repo)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pull_request_id"), int64(ref.pullRequestID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("reviewer_id"), ref.reviewerID)...)
}

// parseGitPullRequestReviewerImportID reads `<project_id>/<repository_id>/<pull_request_id>/<reviewer_id>`.
func parseGitPullRequestReviewerImportID(id string) (gitPullRequestReviewerRef, error) {
	invalid := fmt.Errorf("expected format '<project_id>/<repository_id>/<pull_request_id>/<reviewer_id>', got: %q", id)
	parts := strings.Split(id, "/")
	if len(parts) != 4 {
		return gitPullRequestReviewerRef{}, invalid
	}
	prID, err := strconv.Atoi(parts[2])
	if err != nil || prID <= 0 || parts[0] == "" || parts[1] == "" {
		return gitPullRequestReviewerRef{}, invalid
	}
	if _, err := uuid.Parse(parts[3]); err != nil {
		return gitPullRequestReviewerRef{}, invalid
	}
	return gitPullRequestReviewerRef{project: parts[0], repo: parts[1], pullRequestID: prID, reviewerID: parts[3]}, nil
}

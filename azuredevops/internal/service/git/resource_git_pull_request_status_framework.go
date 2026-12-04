package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &gitPullRequestStatusResource{}
	_ resource.ResourceWithConfigure   = &gitPullRequestStatusResource{}
	_ resource.ResourceWithImportState = &gitPullRequestStatusResource{}
)

// NewGitPullRequestStatusResource is the factory function registered with the framework provider.
func NewGitPullRequestStatusResource() resource.Resource {
	return &gitPullRequestStatusResource{}
}

// gitPullRequestStatusResource implements resource.Resource for betterado_git_pull_request_status.
type gitPullRequestStatusResource struct {
	clients *client.AggregatedClient
}

func (r *gitPullRequestStatusResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request_status"
}

func (r *gitPullRequestStatusResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// gitPullRequestStatusRef addresses one status of one pull request.
type gitPullRequestStatusRef struct {
	project       string
	repo          string
	pullRequestID int
	statusID      int
}

func (ref gitPullRequestStatusRef) String() string {
	return fmt.Sprintf("%s/%s/%d/%d", ref.project, ref.repo, ref.pullRequestID, ref.statusID)
}

func gitPullRequestStatusRefOf(m gitPullRequestStatusModel) (gitPullRequestStatusRef, error) {
	for _, known := range []bool{
		!m.ProjectID.IsNull() && !m.ProjectID.IsUnknown(),
		!m.RepositoryID.IsNull() && !m.RepositoryID.IsUnknown(),
		!m.PullRequestID.IsNull() && !m.PullRequestID.IsUnknown(),
		!m.StatusID.IsNull() && !m.StatusID.IsUnknown(),
	} {
		if !known {
			return gitPullRequestStatusRef{}, fmt.Errorf("the state has no project_id, repository_id, pull_request_id or status_id")
		}
	}
	return gitPullRequestStatusRef{
		project:       m.ProjectID.ValueString(),
		repo:          m.RepositoryID.ValueString(),
		pullRequestID: int(m.PullRequestID.ValueInt64()),
		statusID:      int(m.StatusID.ValueInt64()),
	}, nil
}

// gitPullRequestStatusBody is the status a plan asks for.
func gitPullRequestStatusBody(plan gitPullRequestStatusModel) *git.GitPullRequestStatus {
	status := &git.GitPullRequestStatus{
		Context: &git.GitStatusContext{Name: converter.String(plan.ContextName.ValueString())},
		State:   (*git.GitStatusState)(converter.String(plan.State.ValueString())),
	}
	if !plan.ContextGenre.IsNull() {
		status.Context.Genre = converter.String(plan.ContextGenre.ValueString())
	}
	if !plan.Description.IsNull() {
		status.Description = converter.String(plan.Description.ValueString())
	}
	if !plan.TargetURL.IsNull() {
		status.TargetUrl = converter.String(plan.TargetURL.ValueString())
	}
	if !plan.IterationID.IsNull() && !plan.IterationID.IsUnknown() {
		status.IterationId = converter.Int(int(plan.IterationID.ValueInt64()))
	}
	return status
}

// gitPullRequestStatusOptional is an optional attribute as the service reports it. The service reports one
// that was never set as absent or empty, and that stays null. In the answer to a write a value the answer
// leaves out keeps the planned one; in a read it means the service has none.
func gitPullRequestStatusOptional(prev types.String, api *string, fromWrite bool) types.String {
	switch {
	case api != nil && *api != "":
		return types.StringValue(*api)
	case prev.IsNull() || prev.IsUnknown():
		return types.StringNull()
	case fromWrite:
		return prev
	default:
		return types.StringValue("")
	}
}

// gitPullRequestStatusIteration is the iteration a status belongs to. A status of the pull request as a
// whole carries no iteration: the service omits it or reports 0.
func gitPullRequestStatusIteration(prev types.Int64, api *int, fromWrite bool) types.Int64 {
	switch {
	case api != nil && *api > 0:
		return types.Int64Value(int64(*api))
	case fromWrite && !prev.IsNull() && !prev.IsUnknown():
		return prev
	default:
		return types.Int64Null()
	}
}

// flattenGitPullRequestStatus copies the status as the service reports it into the model; the attributes
// that address it and the spelling of the context stay as configured.
func flattenGitPullRequestStatus(prev gitPullRequestStatusModel, status *git.GitPullRequestStatus, fromWrite bool) gitPullRequestStatusModel {
	next := prev
	if status.Id != nil {
		next.StatusID = types.Int64Value(int64(*status.Id))
	}
	if status.State != nil {
		next.State = types.StringValue(string(*status.State))
	}
	next.Description = gitPullRequestStatusOptional(prev.Description, status.Description, fromWrite)
	next.TargetURL = gitPullRequestStatusOptional(prev.TargetURL, status.TargetUrl, fromWrite)
	next.IterationID = gitPullRequestStatusIteration(prev.IterationID, status.IterationId, fromWrite)
	next.CreatedBy = gitPullRequestIdentity(status.CreatedBy)
	next.CreationDate = gitPullRequestTime(status.CreationDate)
	next.UpdatedDate = gitPullRequestTime(status.UpdatedDate)
	ref := gitPullRequestStatusRef{
		project:       prev.ProjectID.ValueString(),
		repo:          prev.RepositoryID.ValueString(),
		pullRequestID: int(prev.PullRequestID.ValueInt64()),
		statusID:      int(next.StatusID.ValueInt64()),
	}
	next.ID = types.StringValue(ref.String())
	return next
}

// ---------- Create / Update --------------------------------------------------

// write posts the status. The service keys a status by its context, and its only patch operation is
// remove: an update posts the status again and the service replaces the one of that context.
func (r *gitPullRequestStatusResource) write(ctx context.Context, plan gitPullRequestStatusModel, action string) (gitPullRequestStatusModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	status, err := r.clients.GitReposClient.CreatePullRequestStatus(ctx, git.CreatePullRequestStatusArgs{
		Status:        gitPullRequestStatusBody(plan),
		Project:       converter.String(plan.ProjectID.ValueString()),
		RepositoryId:  converter.String(plan.RepositoryID.ValueString()),
		PullRequestId: converter.Int(int(plan.PullRequestID.ValueInt64())),
	})
	if err != nil {
		diags.AddError("Error "+action+" pull request status",
			fmt.Sprintf("Writing status %q of pull request %d: %v", plan.ContextName.ValueString(), plan.PullRequestID.ValueInt64(), err))
		return plan, diags
	}
	// The state is built from the service's answer to the write, not from a read that may still show the
	// status as it was.
	if status == nil || status.Id == nil {
		diags.AddError("Error "+action+" pull request status", "the service returned no status ID")
		return plan, diags
	}
	return flattenGitPullRequestStatus(plan, status, true), diags
}

func (r *gitPullRequestStatusResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitPullRequestStatusModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	next, diags := r.write(ctx, plan, "creating")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *gitPullRequestStatusResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gitPullRequestStatusModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	next, diags := r.write(ctx, plan, "updating")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The new status is stored at once, so that a failure to remove the old one leaves it tracked.
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// When the service answers a write to an existing context with a new status, the old one is deleted
	// unless the service has already replaced it.
	if next.StatusID.ValueInt64() != state.StatusID.ValueInt64() {
		old, err := gitPullRequestStatusRefOf(state)
		if err != nil {
			resp.Diagnostics.AddError("Error updating pull request status", err.Error())
			return
		}
		if err := r.deleteStatus(ctx, old); err != nil {
			resp.Diagnostics.AddError("Error updating pull request status", fmt.Sprintf("Removing the replaced status %s: %v", old, err))
		}
	}
}

// ---------- Read -------------------------------------------------------------

func (r *gitPullRequestStatusResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitPullRequestStatusModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestStatusRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request status", err.Error())
		return
	}
	status, err := r.clients.GitReposClient.GetPullRequestStatus(ctx, git.GetPullRequestStatusArgs{
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		StatusId:      converter.Int(ref.statusID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading pull request status", fmt.Sprintf("Reading status %s: %v", ref, err))
		return
	}
	if status == nil || status.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	next := flattenGitPullRequestStatus(state, status, false)
	// The service reports the context of a status it holds; it is the identity of the status.
	if status.Context != nil {
		if status.Context.Name != nil {
			next.ContextName = types.StringValue(*status.Context.Name)
		}
		next.ContextGenre = gitPullRequestStatusOptional(state.ContextGenre, status.Context.Genre, false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// ---------- Delete -----------------------------------------------------------

func (r *gitPullRequestStatusResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitPullRequestStatusModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestStatusRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting pull request status", err.Error())
		return
	}
	if err := r.deleteStatus(ctx, ref); err != nil {
		resp.Diagnostics.AddError("Error deleting pull request status", fmt.Sprintf("Deleting status %s: %v", ref, err))
	}
}

// deleteStatus deletes the status; one that is already gone is deleted.
func (r *gitPullRequestStatusResource) deleteStatus(ctx context.Context, ref gitPullRequestStatusRef) error {
	err := r.clients.GitReposClient.DeletePullRequestStatus(ctx, git.DeletePullRequestStatusArgs{
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		StatusId:      converter.Int(ref.statusID),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		return err
	}
	return nil
}

// ---------- ImportState ------------------------------------------------------

func (r *gitPullRequestStatusResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ref, err := parseGitPullRequestStatusImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ref.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), ref.project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("repository_id"), ref.repo)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pull_request_id"), int64(ref.pullRequestID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_id"), int64(ref.statusID))...)
}

// parseGitPullRequestStatusImportID reads `<project_id>/<repository_id>/<pull_request_id>/<status_id>`.
func parseGitPullRequestStatusImportID(id string) (gitPullRequestStatusRef, error) {
	invalid := fmt.Errorf("expected format '<project_id>/<repository_id>/<pull_request_id>/<status_id>', got: %q", id)
	parts := strings.Split(id, "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" {
		return gitPullRequestStatusRef{}, invalid
	}
	numbers := make([]int, 2)
	for i, part := range parts[2:] {
		n, err := strconv.Atoi(part)
		if err != nil || n <= 0 {
			return gitPullRequestStatusRef{}, invalid
		}
		numbers[i] = n
	}
	return gitPullRequestStatusRef{project: parts[0], repo: parts[1], pullRequestID: numbers[0], statusID: numbers[1]}, nil
}

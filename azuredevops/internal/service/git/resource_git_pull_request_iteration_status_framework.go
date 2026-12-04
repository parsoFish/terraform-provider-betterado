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
	_ resource.Resource                = &gitPullRequestIterationStatusResource{}
	_ resource.ResourceWithConfigure   = &gitPullRequestIterationStatusResource{}
	_ resource.ResourceWithImportState = &gitPullRequestIterationStatusResource{}
)

// NewGitPullRequestIterationStatusResource is the factory function registered with the framework provider.
func NewGitPullRequestIterationStatusResource() resource.Resource {
	return &gitPullRequestIterationStatusResource{}
}

// gitPullRequestIterationStatusResource implements resource.Resource for betterado_git_pull_request_iteration_status.
type gitPullRequestIterationStatusResource struct {
	clients *client.AggregatedClient
}

func (r *gitPullRequestIterationStatusResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request_iteration_status"
}

func (r *gitPullRequestIterationStatusResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// gitPullRequestIterationStatusRef addresses one status of one iteration of one pull request.
type gitPullRequestIterationStatusRef struct {
	project       string
	repo          string
	pullRequestID int
	iterationID   int
	statusID      int
}

func (ref gitPullRequestIterationStatusRef) String() string {
	return fmt.Sprintf("%s/%s/%d/%d/%d", ref.project, ref.repo, ref.pullRequestID, ref.iterationID, ref.statusID)
}

func gitPullRequestIterationStatusRefOf(m gitPullRequestIterationStatusModel) (gitPullRequestIterationStatusRef, error) {
	for _, known := range []bool{
		!m.ProjectID.IsNull() && !m.ProjectID.IsUnknown(),
		!m.RepositoryID.IsNull() && !m.RepositoryID.IsUnknown(),
		!m.PullRequestID.IsNull() && !m.PullRequestID.IsUnknown(),
		!m.IterationID.IsNull() && !m.IterationID.IsUnknown(),
		!m.StatusID.IsNull() && !m.StatusID.IsUnknown(),
	} {
		if !known {
			return gitPullRequestIterationStatusRef{}, fmt.Errorf("the state has no project_id, repository_id, pull_request_id, iteration_id or status_id")
		}
	}
	return gitPullRequestIterationStatusRef{
		project:       m.ProjectID.ValueString(),
		repo:          m.RepositoryID.ValueString(),
		pullRequestID: int(m.PullRequestID.ValueInt64()),
		iterationID:   int(m.IterationID.ValueInt64()),
		statusID:      int(m.StatusID.ValueInt64()),
	}, nil
}

// gitPullRequestIterationStatusBody is the status a plan asks for.
func gitPullRequestIterationStatusBody(plan gitPullRequestIterationStatusModel) *git.GitPullRequestStatus {
	status := &git.GitPullRequestStatus{
		Context:     &git.GitStatusContext{Name: converter.String(plan.ContextName.ValueString())},
		State:       (*git.GitStatusState)(converter.String(plan.State.ValueString())),
		IterationId: converter.Int(int(plan.IterationID.ValueInt64())),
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
	return status
}

// gitPullRequestIterationStatusOptional is an optional attribute as the service reports it. The service
// reports one that was never set as absent or empty, and that stays null. In the answer to a write a value
// the answer leaves out keeps the planned one; in a read it means the service has none.
func gitPullRequestIterationStatusOptional(prev types.String, api *string, fromWrite bool) types.String {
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

// flattenGitPullRequestIterationStatus copies the status as the service reports it into the model; the
// attributes that address it and the spelling of the context stay as configured.
func flattenGitPullRequestIterationStatus(prev gitPullRequestIterationStatusModel, status *git.GitPullRequestStatus, fromWrite bool) gitPullRequestIterationStatusModel {
	next := prev
	if status.Id != nil {
		next.StatusID = types.Int64Value(int64(*status.Id))
	}
	if status.State != nil {
		next.State = types.StringValue(string(*status.State))
	}
	next.Description = gitPullRequestIterationStatusOptional(prev.Description, status.Description, fromWrite)
	next.TargetURL = gitPullRequestIterationStatusOptional(prev.TargetURL, status.TargetUrl, fromWrite)
	next.CreatedBy = gitPullRequestIdentity(status.CreatedBy)
	next.CreationDate = gitPullRequestTime(status.CreationDate)
	next.UpdatedDate = gitPullRequestTime(status.UpdatedDate)
	ref := gitPullRequestIterationStatusRef{
		project:       prev.ProjectID.ValueString(),
		repo:          prev.RepositoryID.ValueString(),
		pullRequestID: int(prev.PullRequestID.ValueInt64()),
		iterationID:   int(prev.IterationID.ValueInt64()),
		statusID:      int(next.StatusID.ValueInt64()),
	}
	next.ID = types.StringValue(ref.String())
	return next
}

// ---------- API calls --------------------------------------------------------

// postStatus creates the status, or updates the one of the same context: the service keys a status by its
// context, and has no route to patch the fields of one.
func (r *gitPullRequestIterationStatusResource) postStatus(ctx context.Context, plan gitPullRequestIterationStatusModel) (*git.GitPullRequestStatus, error) {
	return r.clients.GitReposClient.CreatePullRequestIterationStatus(ctx, git.CreatePullRequestIterationStatusArgs{
		Status:        gitPullRequestIterationStatusBody(plan),
		Project:       converter.String(plan.ProjectID.ValueString()),
		RepositoryId:  converter.String(plan.RepositoryID.ValueString()),
		PullRequestId: converter.Int(int(plan.PullRequestID.ValueInt64())),
		IterationId:   converter.Int(int(plan.IterationID.ValueInt64())),
	})
}

// ---------- Create / Update --------------------------------------------------

func (r *gitPullRequestIterationStatusResource) write(ctx context.Context, plan gitPullRequestIterationStatusModel, action string) (gitPullRequestIterationStatusModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	status, err := r.postStatus(ctx, plan)
	if err != nil {
		diags.AddError("Error "+action+" pull request iteration status",
			fmt.Sprintf("Writing status %q of iteration %d of pull request %d: %v", plan.ContextName.ValueString(), plan.IterationID.ValueInt64(), plan.PullRequestID.ValueInt64(), err))
		return plan, diags
	}
	// The state is built from the service's answer to the write, not from a read that may still show the
	// status as it was.
	if status == nil || status.Id == nil {
		diags.AddError("Error "+action+" pull request iteration status", "the service returned no status ID")
		return plan, diags
	}
	return flattenGitPullRequestIterationStatus(plan, status, true), diags
}

func (r *gitPullRequestIterationStatusResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitPullRequestIterationStatusModel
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

func (r *gitPullRequestIterationStatusResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state gitPullRequestIterationStatusModel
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
	// The service answers a write to an existing context with a new status. The old one is deleted when
	// the service has not already replaced it.
	if next.StatusID.ValueInt64() != state.StatusID.ValueInt64() {
		old, err := gitPullRequestIterationStatusRefOf(state)
		if err != nil {
			resp.Diagnostics.AddError("Error updating pull request iteration status", err.Error())
			return
		}
		if err := r.deleteStatus(ctx, old); err != nil {
			resp.Diagnostics.AddError("Error updating pull request iteration status", fmt.Sprintf("Removing the replaced status %s: %v", old, err))
		}
	}
}

// ---------- Read -------------------------------------------------------------

func (r *gitPullRequestIterationStatusResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gitPullRequestIterationStatusModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestIterationStatusRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request iteration status", err.Error())
		return
	}
	status, err := r.clients.GitReposClient.GetPullRequestIterationStatus(ctx, git.GetPullRequestIterationStatusArgs{
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		IterationId:   converter.Int(ref.iterationID),
		StatusId:      converter.Int(ref.statusID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading pull request iteration status", fmt.Sprintf("Reading status %s: %v", ref, err))
		return
	}
	if status == nil || status.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	next := flattenGitPullRequestIterationStatus(state, status, false)
	// The service reports the context of a status it holds; it is the identity of the status.
	if status.Context != nil {
		if status.Context.Name != nil {
			next.ContextName = types.StringValue(*status.Context.Name)
		}
		next.ContextGenre = gitPullRequestIterationStatusOptional(state.ContextGenre, status.Context.Genre, false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// ---------- Delete -----------------------------------------------------------

func (r *gitPullRequestIterationStatusResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gitPullRequestIterationStatusModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, err := gitPullRequestIterationStatusRefOf(state)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting pull request iteration status", err.Error())
		return
	}
	if err := r.deleteStatus(ctx, ref); err != nil {
		resp.Diagnostics.AddError("Error deleting pull request iteration status", fmt.Sprintf("Deleting status %s: %v", ref, err))
	}
}

// deleteStatus deletes the status; one that is already gone is deleted.
func (r *gitPullRequestIterationStatusResource) deleteStatus(ctx context.Context, ref gitPullRequestIterationStatusRef) error {
	err := r.clients.GitReposClient.DeletePullRequestIterationStatus(ctx, git.DeletePullRequestIterationStatusArgs{
		Project:       converter.String(ref.project),
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.pullRequestID),
		IterationId:   converter.Int(ref.iterationID),
		StatusId:      converter.Int(ref.statusID),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		return err
	}
	return nil
}

// ---------- ImportState ------------------------------------------------------

func (r *gitPullRequestIterationStatusResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ref, err := parseGitPullRequestIterationStatusImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ref.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), ref.project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("repository_id"), ref.repo)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pull_request_id"), int64(ref.pullRequestID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("iteration_id"), int64(ref.iterationID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_id"), int64(ref.statusID))...)
}

// parseGitPullRequestIterationStatusImportID reads
// `<project_id>/<repository_id>/<pull_request_id>/<iteration_id>/<status_id>`.
func parseGitPullRequestIterationStatusImportID(id string) (gitPullRequestIterationStatusRef, error) {
	invalid := fmt.Errorf("expected format '<project_id>/<repository_id>/<pull_request_id>/<iteration_id>/<status_id>', got: %q", id)
	parts := strings.Split(id, "/")
	if len(parts) != 5 || parts[0] == "" || parts[1] == "" {
		return gitPullRequestIterationStatusRef{}, invalid
	}
	numbers := make([]int, 3)
	for i, part := range parts[2:] {
		n, err := strconv.Atoi(part)
		if err != nil || n <= 0 {
			return gitPullRequestIterationStatusRef{}, invalid
		}
		numbers[i] = n
	}
	return gitPullRequestIterationStatusRef{
		project: parts[0], repo: parts[1], pullRequestID: numbers[0], iterationID: numbers[1], statusID: numbers[2],
	}, nil
}

package workitemtracking

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*BoardsGithubConnectionReposResource)(nil)
	_ resource.ResourceWithConfigure   = (*BoardsGithubConnectionReposResource)(nil)
	_ resource.ResourceWithImportState = (*BoardsGithubConnectionReposResource)(nil)
)

// BoardsGithubConnectionReposResource is the framework implementation of betterado_boards_github_connection_repos.
type BoardsGithubConnectionReposResource struct {
	client *client.AggregatedClient
}

// NewBoardsGithubConnectionReposResource returns a new resource.Resource for betterado_boards_github_connection_repos.
func NewBoardsGithubConnectionReposResource() resource.Resource {
	return &BoardsGithubConnectionReposResource{}
}

// boardsGithubConnectionReposModel is the Terraform state model of betterado_boards_github_connection_repos.
type boardsGithubConnectionReposModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	ConnectionID   types.String `tfsdk:"connection_id"`
	RepositoryURLs types.Set    `tfsdk:"repository_urls"`
}

func (r *BoardsGithubConnectionReposResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_boards_github_connection_repos"
}

func (r *BoardsGithubConnectionReposResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the set of GitHub repositories attached to an Azure Boards GitHub connection of a project. " +
			"The connection itself is made in Azure DevOps (project settings, GitHub connections) with the Azure Boards GitHub App or OAuth: it cannot be created through the API. " +
			"The resource attaches the repositories it lists and detaches them on destroy or when they leave the list; repositories attached to the connection by other means are left alone.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the resource: `<project_id>/<connection_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the connection belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"connection_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the Boards GitHub connection (see the `betterado_boards_github_connections` data source).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"repository_urls": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The web URLs of the repositories to attach, for example `https://github.com/octocat/hello-world`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(boardsGithubRepoURLRegexp, "value must be an https URL")),
				},
			},
		},
	}
}

func (r *BoardsGithubConnectionReposResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// boardsGithubStrings returns the elements of a set of strings.
func boardsGithubStrings(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	var out []string
	if set.IsNull() || set.IsUnknown() {
		return out, nil
	}
	diags := set.ElementsAs(ctx, &out, false)
	sort.Strings(out)
	return out, diags
}

// boardsGithubMissing returns the entries of want whose key is not in have.
func boardsGithubMissing(want, have []string) []string {
	seen := make(map[string]struct{}, len(have))
	for _, h := range have {
		seen[boardsGithubRepoKey(h)] = struct{}{}
	}
	var out []string
	for _, w := range want {
		if _, ok := seen[boardsGithubRepoKey(w)]; !ok {
			out = append(out, w)
		}
	}
	return out
}

func boardsGithubIDs(project, connection string) string {
	return project + "/" + connection
}

func (r *BoardsGithubConnectionReposResource) parseIDs(project, connection string) (uuid.UUID, error) {
	id, err := uuid.Parse(connection)
	if err != nil {
		return uuid.Nil, fmt.Errorf("the connection id %q of project %s is not a UUID: %w", connection, project, err)
	}
	return id, nil
}

// Create attaches the listed repositories that are not attached yet. The POST
// answer (one entry per repository, with its error) is the proof; state is the
// requested set once the service reported no error.
func (r *BoardsGithubConnectionReposResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boardsGithubConnectionReposModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()
	connection, err := r.parseIDs(project, plan.ConnectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error attaching repositories", err.Error())
		return
	}
	want, diags := boardsGithubStrings(ctx, plan.RepositoryURLs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	attached, err := boardsGithubListRepos(ctx, r.client.WorkItemTrackingClient, project, connection)
	if err != nil {
		resp.Diagnostics.AddError("Error attaching repositories", fmt.Sprintf("listing the repositories of connection %s: %v", connection, err))
		return
	}
	if err := boardsGithubApplyRepos(ctx, r.client.WorkItemTrackingClient, project, connection, boardsGithubOperationAdd, boardsGithubMissing(want, boardsGithubURLs(attached))); err != nil {
		resp.Diagnostics.AddError("Error attaching repositories", err.Error())
		return
	}

	plan.ID = types.StringValue(boardsGithubIDs(project, connection.String()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read keeps the managed URLs that are still attached. An imported resource
// (no URLs in state yet) takes every attached repository.
func (r *BoardsGithubConnectionReposResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boardsGithubConnectionReposModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := state.ProjectID.ValueString()
	connection, err := r.parseIDs(project, state.ConnectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading attached repositories", err.Error())
		return
	}
	attachedRepos, err := boardsGithubListRepos(ctx, r.client.WorkItemTrackingClient, project, connection)
	if err != nil {
		if boardsGithubConnectionGone(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading attached repositories", fmt.Sprintf("listing the repositories of connection %s: %v", connection, err))
		return
	}
	attached := boardsGithubURLs(attachedRepos)

	managed, diags := boardsGithubStrings(ctx, state.RepositoryURLs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	keep := attached
	if !state.RepositoryURLs.IsNull() {
		keep = boardsGithubIntersect(managed, attached)
	}
	set, diags := boardsGithubSet(keep)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.RepositoryURLs = set
	state.ID = types.StringValue(boardsGithubIDs(project, connection.String()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update attaches the added repositories and detaches the removed ones.
func (r *BoardsGithubConnectionReposResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boardsGithubConnectionReposModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()
	connection, err := r.parseIDs(project, plan.ConnectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error updating attached repositories", err.Error())
		return
	}
	want, diags := boardsGithubStrings(ctx, plan.RepositoryURLs)
	resp.Diagnostics.Append(diags...)
	had, diags := boardsGithubStrings(ctx, state.RepositoryURLs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Add first: a failed add leaves the old set in place.
	if err := boardsGithubApplyRepos(ctx, r.client.WorkItemTrackingClient, project, connection, boardsGithubOperationAdd, boardsGithubMissing(want, had)); err != nil {
		resp.Diagnostics.AddError("Error attaching repositories", err.Error())
		return
	}
	if err := boardsGithubApplyRepos(ctx, r.client.WorkItemTrackingClient, project, connection, boardsGithubOperationRemove, boardsGithubMissing(had, want)); err != nil {
		resp.Diagnostics.AddError("Error detaching repositories", err.Error())
		return
	}
	plan.ID = types.StringValue(boardsGithubIDs(project, connection.String()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete detaches the managed repositories that are still attached.
func (r *BoardsGithubConnectionReposResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boardsGithubConnectionReposModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := state.ProjectID.ValueString()
	connection, err := r.parseIDs(project, state.ConnectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error detaching repositories", err.Error())
		return
	}
	managed, diags := boardsGithubStrings(ctx, state.RepositoryURLs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	attachedRepos, err := boardsGithubListRepos(ctx, r.client.WorkItemTrackingClient, project, connection)
	if err != nil {
		if boardsGithubConnectionGone(err) {
			return
		}
		resp.Diagnostics.AddError("Error detaching repositories", fmt.Sprintf("listing the repositories of connection %s: %v", connection, err))
		return
	}
	stillAttached := boardsGithubIntersect(managed, boardsGithubURLs(attachedRepos))
	if err := boardsGithubApplyRepos(ctx, r.client.WorkItemTrackingClient, project, connection, boardsGithubOperationRemove, stillAttached); err != nil {
		resp.Diagnostics.AddError("Error detaching repositories", err.Error())
	}
}

// ImportState accepts "<project id>/<connection id>" and takes every repository attached to the connection.
func (r *BoardsGithubConnectionReposResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, connection, ok := strings.Cut(req.ID, "/")
	if !ok || !witMiscUUIDRegexp.MatchString(project) || !witMiscUUIDRegexp.MatchString(connection) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected \"<project id>/<connection id>\" with both IDs UUIDs, got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("connection_id"), connection)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// boardsGithubURLs lists the URLs of the repository models.
func boardsGithubURLs(repos []workitemtracking.GitHubConnectionRepoModel) []string {
	out := make([]string, 0, len(repos))
	for _, repo := range repos {
		if repo.GitHubRepositoryUrl != nil {
			out = append(out, *repo.GitHubRepositoryUrl)
		}
	}
	return out
}

// boardsGithubIntersect returns the entries of want whose key is in have, in want's spelling.
func boardsGithubIntersect(want, have []string) []string {
	seen := make(map[string]struct{}, len(have))
	for _, h := range have {
		seen[boardsGithubRepoKey(h)] = struct{}{}
	}
	out := []string{}
	for _, w := range want {
		if _, ok := seen[boardsGithubRepoKey(w)]; ok {
			out = append(out, w)
		}
	}
	return out
}

func boardsGithubSet(urls []string) (types.Set, diag.Diagnostics) {
	values := make([]attr.Value, 0, len(urls))
	for _, u := range urls {
		values = append(values, types.StringValue(u))
	}
	return types.SetValue(types.StringType, values)
}

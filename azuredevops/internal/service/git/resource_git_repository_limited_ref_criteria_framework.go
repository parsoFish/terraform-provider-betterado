package git

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gitextras"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &gitRepositoryLimitedRefCriteriaResource{}
	_ resource.ResourceWithConfigure   = &gitRepositoryLimitedRefCriteriaResource{}
	_ resource.ResourceWithImportState = &gitRepositoryLimitedRefCriteriaResource{}
)

// NewGitRepositoryLimitedRefCriteriaResource returns the framework resource betterado_git_repository_limited_ref_criteria.
func NewGitRepositoryLimitedRefCriteriaResource() resource.Resource {
	return &gitRepositoryLimitedRefCriteriaResource{}
}

type gitRepositoryLimitedRefCriteriaResource struct {
	client *client.AggregatedClient
}

type gitRepositoryLimitedRefCriteriaModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	RepositoryID    types.String `tfsdk:"repository_id"`
	RefExactMatches types.Set    `tfsdk:"ref_exact_matches"`
	RefNamespaces   types.Set    `tfsdk:"ref_namespaces"`
}

// gitLimitedRefNamespaceSuffix is what the service appends to a namespace that lacks it, so the
// schema requires it and a configured value is the value the service stores.
const gitLimitedRefNamespaceSuffix = "/"

var gitLimitedRefEndsWithSlash = regexp.MustCompile(`/$`)

// gitLimitedRefElementValidators validates every element of a ref list: non-empty, plus any extra checks.
func gitLimitedRefElementValidators(extra ...validator.String) []validator.Set {
	element := append([]validator.String{stringvalidator.LengthAtLeast(1)}, extra...)
	return []validator.Set{setvalidator.ValueStringsAre(element...)}
}

func (r *gitRepositoryLimitedRefCriteriaResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_limited_ref_criteria"
}

func (r *gitRepositoryLimitedRefCriteriaResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the ref visibility settings (limited ref criteria) of a Git repository in Azure DevOps: " +
			"the exact refs and ref namespaces a client that asks for limited refs is shown. " +
			"Destroying the resource clears both lists.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the repository the settings belong to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the repository belongs to. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"repository_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the Git repository. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"ref_exact_matches": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Full names of the refs to show, for example `refs/heads/main`.",
				Validators:  gitLimitedRefElementValidators(),
			},
			"ref_namespaces": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Ref prefixes to show, each ending in `/`, for example `refs/heads/release/`.",
				Validators: gitLimitedRefElementValidators(
					stringvalidator.RegexMatches(
						gitLimitedRefEndsWithSlash,
						"a ref namespace must end with \""+gitLimitedRefNamespaceSuffix+"\"",
					),
				),
			},
		},
	}
}

func (r *gitRepositoryLimitedRefCriteriaResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := gitCommitDataSourceClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *gitRepositoryLimitedRefCriteriaResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gitRepositoryLimitedRefCriteriaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, diags := r.apply(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *gitRepositoryLimitedRefCriteriaResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan gitRepositoryLimitedRefCriteriaModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, diags := r.apply(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// apply writes the planned lists and builds the state from the service's own answer to the write,
// which already carries the sorted, normalised values, instead of from a read that may be stale.
func (r *gitRepositoryLimitedRefCriteriaResource) apply(ctx context.Context, plan gitRepositoryLimitedRefCriteriaModel) (gitRepositoryLimitedRefCriteriaModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if r.client == nil {
		diags.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return plan, diags
	}
	exact, d := gitLimitedRefStrings(ctx, plan.RefExactMatches)
	diags.Append(d...)
	namespaces, d := gitLimitedRefStrings(ctx, plan.RefNamespaces)
	diags.Append(d...)
	if diags.HasError() {
		return plan, diags
	}
	repositoryID := plan.RepositoryID.ValueString()
	stored, err := r.client.GitExtrasClient.SetLimitedRefCriteria(ctx, gitextras.SetLimitedRefCriteriaArgs{
		Project:      converter.String(plan.ProjectID.ValueString()),
		RepositoryID: converter.String(repositoryID),
		Criteria:     &gitextras.LimitedRefCriteria{RefExactMatches: exact, RefNamespaces: namespaces},
	})
	if err != nil {
		diags.AddError("Error setting the ref visibility of the repository",
			fmt.Sprintf("Setting limited ref criteria of repository %s: %v", repositoryID, err))
		return plan, diags
	}
	state, d := gitLimitedRefFlatten(ctx, plan, stored)
	diags.Append(d...)
	return state, diags
}

func (r *gitRepositoryLimitedRefCriteriaResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var prior gitRepositoryLimitedRefCriteriaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repositoryID := prior.RepositoryID.ValueString()
	got, err := r.client.GitExtrasClient.GetLimitedRefCriteria(ctx, gitextras.GetLimitedRefCriteriaArgs{
		Project:      converter.String(prior.ProjectID.ValueString()),
		RepositoryID: converter.String(repositoryID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading the ref visibility of the repository",
			fmt.Sprintf("Reading limited ref criteria of repository %s: %v", repositoryID, err))
		return
	}
	state, diags := gitLimitedRefFlatten(ctx, prior, got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete clears both lists: the settings belong to the repository and cannot be removed on their own.
func (r *gitRepositoryLimitedRefCriteriaResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var state gitRepositoryLimitedRefCriteriaModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	repositoryID := state.RepositoryID.ValueString()
	_, err := r.client.GitExtrasClient.SetLimitedRefCriteria(ctx, gitextras.SetLimitedRefCriteriaArgs{
		Project:      converter.String(state.ProjectID.ValueString()),
		RepositoryID: converter.String(repositoryID),
		Criteria:     &gitextras.LimitedRefCriteria{},
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error clearing the ref visibility of the repository",
			fmt.Sprintf("Clearing limited ref criteria of repository %s: %v", repositoryID, err))
	}
}

// ImportState accepts `<project>/<repository>` or a bare repository ID and resolves the project of the
// repository, so the state always holds the project's ID.
func (r *gitRepositoryLimitedRefCriteriaResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	project, repository := "", req.ID
	if parts := strings.SplitN(req.ID, "/", 2); len(parts) == 2 {
		project, repository = parts[0], parts[1]
	}
	if repository == "" || (strings.Contains(req.ID, "/") && project == "") {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected `<project>/<repository>` or a repository ID, got %q.", req.ID))
		return
	}
	args := git.GetRepositoryArgs{RepositoryId: converter.String(repository)}
	if project != "" {
		args.Project = converter.String(project)
	}
	repo, err := r.client.GitReposClient.GetRepository(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error resolving the repository to import",
			fmt.Sprintf("Reading repository %q: %v", req.ID, err))
		return
	}
	if repo == nil || repo.Id == nil || repo.Project == nil || repo.Project.Id == nil {
		resp.Diagnostics.AddError("Error resolving the repository to import",
			fmt.Sprintf("The service returned no project or ID for repository %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), repo.Id.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("repository_id"), repo.Id.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), repo.Project.Id.String())...)
}

func gitLimitedRefStrings(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	out := []string{}
	if set.IsNull() || set.IsUnknown() {
		return out, nil
	}
	diags := set.ElementsAs(ctx, &out, false)
	return out, diags
}

// gitLimitedRefFlatten builds the model from what the service holds. A list the service holds empty
// stays null when the prior model had it null, so an omitted attribute does not show a diff.
func gitLimitedRefFlatten(ctx context.Context, prior gitRepositoryLimitedRefCriteriaModel, got *gitextras.LimitedRefCriteria) (gitRepositoryLimitedRefCriteriaModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if got == nil {
		diags.AddError("Error reading the ref visibility of the repository", "The service returned no settings.")
		return prior, diags
	}
	state := prior
	state.ID = types.StringValue(prior.RepositoryID.ValueString())
	var d diag.Diagnostics
	state.RefExactMatches, d = gitLimitedRefSet(ctx, prior.RefExactMatches, got.RefExactMatches)
	diags.Append(d...)
	state.RefNamespaces, d = gitLimitedRefSet(ctx, prior.RefNamespaces, got.RefNamespaces)
	diags.Append(d...)
	return state, diags
}

func gitLimitedRefSet(ctx context.Context, prior types.Set, values []string) (types.Set, diag.Diagnostics) {
	if len(values) == 0 && prior.IsNull() {
		return types.SetNull(types.StringType), nil
	}
	return types.SetValueFrom(ctx, types.StringType, values)
}

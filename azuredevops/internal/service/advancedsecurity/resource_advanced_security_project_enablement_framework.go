package advancedsecurity

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectEnablementResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectEnablementResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectEnablementResource)(nil)
)

// NewProjectEnablementResource is the constructor for the framework provider.
func NewProjectEnablementResource() resource.Resource {
	return &ProjectEnablementResource{}
}

// ProjectEnablementResource is the terraform-plugin-framework implementation of
// the betterado_advanced_security_project_enablement resource: what Advanced
// Security does for repositories created in one project from now on. The
// settings always exist, so the resource adopts them on create and switches both
// defaults off on destroy.
type ProjectEnablementResource struct {
	client *client.AggregatedClient
}

type projectEnablementModel struct {
	ID                             types.String `tfsdk:"id"`
	ProjectID                      types.String `tfsdk:"project_id"`
	EnableSecretProtectionOnCreate types.Bool   `tfsdk:"enable_secret_protection_on_create"`
	EnableCodeSecurityOnCreate     types.Bool   `tfsdk:"enable_code_security_on_create"`
	IsBundledSKU                   types.Bool   `tfsdk:"is_bundled_sku"`
	Repositories                   types.List   `tfsdk:"repositories"`
}

func (r *ProjectEnablementResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_advanced_security_project_enablement"
}

func (r *ProjectEnablementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := advsecScopeResourceAttributes()
	attributes["id"] = schema.StringAttribute{
		Computed:      true,
		Description:   "The `project_id` of the settings.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	attributes["project_id"] = schema.StringAttribute{
		Required:      true,
		Description:   "The ID or name of the project. Changing it forces a new resource.",
		Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
	resp.Schema = schema.Schema{
		Description: "Adopts the Advanced Security settings the project already has when it is created (recording the two on-create defaults) " +
			"and puts the recorded defaults back when it is destroyed; an imported resource has no recorded defaults, so destroy leaves them as they are. " +
			"The settings control whether Advanced Security (GitHub Secret Protection and GitHub Code Security) is enabled on repositories created in one project from now on. " +
			"Turning either on bills the organisation per active committer of each repository created afterwards, and needs an Azure subscription linked to it. " +
			"There is one set of settings per project. " +
			"Enabling the repositories that exist is done per repository with `betterado_advanced_security_repository_enablement`.",
		Attributes: attributes,
	}
}

func (r *ProjectEnablementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *ProjectEnablementResource) ops(project string) (advsecScopeOps, bool) {
	c := advsecClient(r.client)
	if c == nil {
		return advsecScopeOps{}, false
	}
	return advsecScopeOps{
		get: func(ctx context.Context) (*advancedsecurity.ScopeEnablement, error) {
			return c.GetProjectEnablement(ctx, project)
		},
		update: func(ctx context.Context, update advancedsecurity.ScopeEnablementUpdate) error {
			return c.UpdateProjectEnablement(ctx, project, update)
		},
	}, true
}

// projectEnablementFromAPI fills the model from a read. The project is kept as
// configured, since the service accepts a name where the read answers with IDs.
func projectEnablementFromAPI(ctx context.Context, project string, got *advancedsecurity.ScopeEnablement) (projectEnablementModel, error) {
	onCreate := advsecOnCreateFromAPI(got.EnablementOnCreateSettings)
	repositories, err := advsecRepositoriesList(ctx, got.ReposEnablementStatus)
	if err != nil {
		return projectEnablementModel{}, err
	}
	return projectEnablementModel{
		ID:                             types.StringValue(project),
		ProjectID:                      types.StringValue(project),
		EnableSecretProtectionOnCreate: onCreate.SecretProtection,
		EnableCodeSecurityOnCreate:     onCreate.CodeSecurity,
		IsBundledSKU:                   advsecBool(got.IsBundledSKU),
		Repositories:                   repositories,
	}, nil
}

// apply writes the planned defaults and builds the state from a read that shows them. afterWrite
// (which may be nil) runs once the write is accepted, before that read is waited for.
func (r *ProjectEnablementResource) apply(ctx context.Context, plan projectEnablementModel, afterWrite func()) (projectEnablementModel, error) {
	project := plan.ProjectID.ValueString()
	ops, ok := r.ops(project)
	if !ok {
		return plan, fmt.Errorf("the provider has not been configured")
	}
	settled, err := advsecScopeWrite(ctx, fmt.Sprintf("project %q", project), ops, plan.EnableSecretProtectionOnCreate, plan.EnableCodeSecurityOnCreate, afterWrite)
	if err != nil {
		return plan, err
	}
	state, err := projectEnablementFromAPI(ctx, project, settled)
	if err != nil {
		return plan, err
	}
	return state, nil
}

func (r *ProjectEnablementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectEnablementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()
	ops, ok := r.ops(project)
	if !ok {
		resp.Diagnostics.AddError("Error creating Advanced Security project enablement", "the provider has not been configured")
		return
	}
	// The project has these settings before Terraform manages them: record them so that
	// destroying the resource puts them back.
	resp.Diagnostics.Append(advsecScopeAdopt(ctx, fmt.Sprintf("project %q", project), ops, resp.Private)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan, func() {
		// The write is accepted: keep the state (and with it the record) before the wait for
		// the service to show it, which can still fail.
		kept := plan
		kept.ID = types.StringValue(project)
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating Advanced Security project enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ProjectEnablementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var current projectEnablementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &current)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := current.ProjectID.ValueString()
	ops, ok := r.ops(project)
	if !ok {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	got, err := ops.get(ctx)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading Advanced Security project enablement", err.Error())
		return
	}
	state, err := projectEnablementFromAPI(ctx, project, got)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security project enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ProjectEnablementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan projectEnablementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error updating Advanced Security project enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete puts back the on-create defaults the project had when the resource adopted them: the
// settings cannot be removed. A resource that was imported has no record and leaves them as they are.
func (r *ProjectEnablementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectEnablementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := state.ProjectID.ValueString()
	ops, ok := r.ops(project)
	if !ok {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	resp.Diagnostics.Append(advsecScopeRestore(ctx, fmt.Sprintf("project %q", project), ops, req.Private)...)
}

// ImportState imports the settings of a project by `project_id`.
func (r *ProjectEnablementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project := strings.TrimSpace(req.ID)
	if project == "" || strings.Contains(project, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected the import ID to be the project ID or name, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), project)...)
}

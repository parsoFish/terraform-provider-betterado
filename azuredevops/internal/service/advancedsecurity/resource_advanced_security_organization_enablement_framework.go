package advancedsecurity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*OrganizationEnablementResource)(nil)
	_ resource.ResourceWithConfigure   = (*OrganizationEnablementResource)(nil)
	_ resource.ResourceWithImportState = (*OrganizationEnablementResource)(nil)
)

// NewOrganizationEnablementResource is the constructor for the framework provider.
func NewOrganizationEnablementResource() resource.Resource {
	return &OrganizationEnablementResource{}
}

// OrganizationEnablementResource is the terraform-plugin-framework
// implementation of the betterado_advanced_security_organization_enablement
// resource: what Advanced Security does for repositories created in the
// organisation from now on. The settings always exist, so the resource adopts
// them on create and switches both defaults off on destroy.
type OrganizationEnablementResource struct {
	client *client.AggregatedClient
}

type organizationEnablementModel struct {
	ID                             types.String `tfsdk:"id"`
	EnableSecretProtectionOnCreate types.Bool   `tfsdk:"enable_secret_protection_on_create"`
	EnableCodeSecurityOnCreate     types.Bool   `tfsdk:"enable_code_security_on_create"`
	IsBundledSKU                   types.Bool   `tfsdk:"is_bundled_sku"`
	Repositories                   types.List   `tfsdk:"repositories"`
}

func (r *OrganizationEnablementResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_advanced_security_organization_enablement"
}

func (r *OrganizationEnablementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := advsecScopeResourceAttributes()
	attributes["id"] = schema.StringAttribute{
		Computed:      true,
		Description:   "The URL of the organisation.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	resp.Schema = schema.Schema{
		Description: "Manages whether Advanced Security (GitHub Secret Protection and GitHub Code Security) is enabled on repositories created in the organisation from now on. " +
			"Turning either on bills the organisation per active committer of each repository created afterwards, and needs an Azure subscription linked to it. " +
			"There is one set of settings per organisation. Destroying the resource switches both defaults off. " +
			"Enabling the repositories that exist is done per repository with `betterado_advanced_security_repository_enablement`.",
		Attributes: attributes,
	}
}

func (r *OrganizationEnablementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *OrganizationEnablementResource) ops() (advsecScopeOps, bool) {
	c := advsecClient(r.client)
	if c == nil {
		return advsecScopeOps{}, false
	}
	return advsecScopeOps{
		get: c.GetOrganizationEnablement,
		update: func(ctx context.Context, update advancedsecurity.ScopeEnablementUpdate) error {
			return c.UpdateOrganizationEnablement(ctx, update)
		},
	}, true
}

func organizationEnablementFromAPI(organizationURL string, got *advancedsecurity.ScopeEnablement) (organizationEnablementModel, error) {
	onCreate := advsecOnCreateFromAPI(got.EnablementOnCreateSettings)
	repositories, err := advsecRepositoriesList(got.ReposEnablementStatus)
	if err != nil {
		return organizationEnablementModel{}, err
	}
	return organizationEnablementModel{
		ID:                             types.StringValue(organizationURL),
		EnableSecretProtectionOnCreate: onCreate.SecretProtection,
		EnableCodeSecurityOnCreate:     onCreate.CodeSecurity,
		IsBundledSKU:                   advsecBool(got.IsBundledSKU),
		Repositories:                   repositories,
	}, nil
}

func (r *OrganizationEnablementResource) organizationURL() string {
	if r.client == nil {
		return ""
	}
	return r.client.OrganizationURL
}

func (r *OrganizationEnablementResource) apply(ctx context.Context, plan organizationEnablementModel) (organizationEnablementModel, error) {
	ops, ok := r.ops()
	if !ok {
		return plan, fmt.Errorf("the provider has not been configured")
	}
	settled, err := advsecScopeWrite(ctx, "the organisation", ops, plan.EnableSecretProtectionOnCreate, plan.EnableCodeSecurityOnCreate)
	if err != nil {
		return plan, err
	}
	state, err := organizationEnablementFromAPI(r.organizationURL(), settled)
	if err != nil {
		return plan, err
	}
	return state, nil
}

func (r *OrganizationEnablementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan organizationEnablementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error creating Advanced Security organization enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OrganizationEnablementResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	ops, ok := r.ops()
	if !ok {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	got, err := ops.get(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security organization enablement", err.Error())
		return
	}
	state, err := organizationEnablementFromAPI(r.organizationURL(), got)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Advanced Security organization enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OrganizationEnablementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan organizationEnablementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating Advanced Security organization enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete switches both on-create defaults off: the settings cannot be removed.
func (r *OrganizationEnablementResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	ops, ok := r.ops()
	if !ok {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	if err := advsecScopeDisable(ctx, ops); err != nil {
		resp.Diagnostics.AddError("Error disabling Advanced Security on create for the organization", err.Error())
	}
}

// ImportState imports the organisation's settings; the import ID is not used
// because the organisation is the one the provider is configured for.
func (r *OrganizationEnablementResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	organizationURL := r.organizationURL()
	if organizationURL == "" {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), organizationURL)...)
}

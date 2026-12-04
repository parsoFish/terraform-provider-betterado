package serviceendpoint

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthconfiguration"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointOAuthConfigurationResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointOAuthConfigurationResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointOAuthConfigurationResource)(nil)
)

// ServiceEndpointOAuthConfigurationResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_oauth_configuration: an
// organisation-level OAuth app registration that GitHub-style service
// connections reference through oauth_configuration_id.
type ServiceEndpointOAuthConfigurationResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointOAuthConfigurationResource returns a new resource.Resource.
func NewServiceEndpointOAuthConfigurationResource() resource.Resource {
	return &ServiceEndpointOAuthConfigurationResource{}
}

type serviceEndpointOAuthConfigurationModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	EndpointType types.String `tfsdk:"endpoint_type"`
	URL          types.String `tfsdk:"url"`
	ClientID     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
	CreatedBy    types.String `tfsdk:"created_by"`
	CreatedOn    types.String `tfsdk:"created_on"`
	ModifiedBy   types.String `tfsdk:"modified_by"`
	ModifiedOn   types.String `tfsdk:"modified_on"`
}

func (r *ServiceEndpointOAuthConfigurationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_oauth_configuration"
}

func (r *ServiceEndpointOAuthConfigurationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages an organisation-level OAuth configuration for service connections: the OAuth app " +
			"registration (client id and secret) that a GitHub or GitHub Enterprise service connection references " +
			"through `oauth_configuration_id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the OAuth configuration.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the OAuth configuration.",
				Validators:  nonEmpty,
			},
			"endpoint_type": schema.StringAttribute{
				Required:      true,
				Description:   "The service connection type the configuration is for, for example `github` or `githubenterprise`. Changing it replaces the configuration.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"url": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The URL of the OAuth provider, for example `https://github.com`. Changing it replaces the configuration.",
				Validators:    nonEmpty,
			},
			"client_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The client ID of the OAuth app. Changing it replaces the configuration.",
				Validators:    nonEmpty,
			},
			"client_secret": schema.StringAttribute{
				Required:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "The client secret of the OAuth app. The service never returns it, so it is kept from the configuration. Changing it replaces the configuration.",
				Validators:    nonEmpty,
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the identity that created the configuration.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "When the configuration was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that last modified the configuration.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the configuration was last modified (RFC 3339).",
			},
		},
	}
}

func (r *ServiceEndpointOAuthConfigurationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// serviceEndpointOAuthConfigurationUpdateParams builds the update request
// body. The service accepts only the name on update: the URL, client ID and
// client secret must be absent (changing any of them replaces the resource).
func serviceEndpointOAuthConfigurationUpdateParams(m serviceEndpointOAuthConfigurationModel) *serviceendpoint.OAuthConfigurationParams {
	return &serviceendpoint.OAuthConfigurationParams{
		Name:         converter.String(m.Name.ValueString()),
		EndpointType: converter.String(m.EndpointType.ValueString()),
	}
}

// serviceEndpointOAuthConfigurationParams builds the create request body from the plan.
func serviceEndpointOAuthConfigurationParams(m serviceEndpointOAuthConfigurationModel) *serviceendpoint.OAuthConfigurationParams {
	return &serviceendpoint.OAuthConfigurationParams{
		Name:         converter.String(m.Name.ValueString()),
		EndpointType: converter.String(m.EndpointType.ValueString()),
		Url:          converter.String(m.URL.ValueString()),
		ClientId:     converter.String(m.ClientID.ValueString()),
		ClientSecret: converter.String(m.ClientSecret.ValueString()),
	}
}

// serviceEndpointOAuthIdentityID returns the ID of an identity reference, empty when absent.
func serviceEndpointOAuthIdentityID(ref *webapi.IdentityRef) types.String {
	if ref == nil {
		return types.StringValue("")
	}
	return endpointString(ref.Id)
}

// serviceEndpointOAuthTimestamp formats a service timestamp as RFC 3339, empty when absent.
func serviceEndpointOAuthTimestamp(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringValue("")
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// applyServiceEndpointOAuthComputed copies the server-assigned attributes of a
// configuration into the model.
func applyServiceEndpointOAuthComputed(m *serviceEndpointOAuthConfigurationModel, cfg *serviceendpoint.OAuthConfiguration) {
	m.CreatedBy = serviceEndpointOAuthIdentityID(cfg.CreatedBy)
	m.ModifiedBy = serviceEndpointOAuthIdentityID(cfg.ModifiedBy)
	m.CreatedOn = serviceEndpointOAuthTimestamp(cfg.CreatedOn)
	m.ModifiedOn = serviceEndpointOAuthTimestamp(cfg.ModifiedOn)
}

func (r *ServiceEndpointOAuthConfigurationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointOAuthConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.OAuthConfigurationClient.CreateOAuthConfiguration(ctx, oauthconfiguration.CreateOAuthConfigurationArgs{
		ConfigurationParams: serviceEndpointOAuthConfigurationParams(plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating OAuth configuration", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating OAuth configuration", "the service returned no configuration ID")
		return
	}

	// State comes from the plan and the write's own response; a read straight
	// after the write could still be stale.
	plan.ID = types.StringValue(created.Id.String())
	applyServiceEndpointOAuthComputed(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointOAuthConfigurationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointOAuthConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid OAuth configuration ID", err.Error())
		return
	}
	cfg, err := r.client.OAuthConfigurationClient.GetOAuthConfiguration(ctx, oauthconfiguration.GetOAuthConfigurationArgs{ConfigurationId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading OAuth configuration", err.Error())
		return
	}
	if cfg == nil || cfg.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Name = endpointString(cfg.Name)
	state.EndpointType = endpointString(cfg.EndpointType)
	state.URL = endpointString(cfg.Url)
	state.ClientID = endpointString(cfg.ClientId)
	// client_secret is never returned: keep the state value.
	applyServiceEndpointOAuthComputed(&state, cfg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointOAuthConfigurationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointOAuthConfigurationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid OAuth configuration ID", err.Error())
		return
	}
	updated, err := r.client.OAuthConfigurationClient.UpdateOAuthConfiguration(ctx, oauthconfiguration.UpdateOAuthConfigurationArgs{
		ConfigurationId:     &id,
		ConfigurationParams: serviceEndpointOAuthConfigurationUpdateParams(plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating OAuth configuration", err.Error())
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating OAuth configuration", "the service returned no configuration")
		return
	}

	plan.ID = state.ID
	applyServiceEndpointOAuthComputed(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointOAuthConfigurationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointOAuthConfigurationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid OAuth configuration ID", err.Error())
		return
	}
	if _, err := r.client.OAuthConfigurationClient.DeleteOAuthConfiguration(ctx, oauthconfiguration.DeleteOAuthConfigurationArgs{ConfigurationId: &id}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting OAuth configuration", err.Error())
	}
}

// ImportState adopts an existing OAuth configuration by its ID. client_secret
// is never returned by the service and stays null until the configuration sets it.
func (r *ServiceEndpointOAuthConfigurationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := uuid.Parse(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("unexpected import ID %q, expected the OAuth configuration ID (a UUID)", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id.String())...)
}

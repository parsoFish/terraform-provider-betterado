package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointBitBucketResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointBitBucketResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointBitBucketResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointBitBucketResource)(nil)
)

// ── local plan modifier + default helpers ─────────────────────────────────────

type seBitBucketRequiresReplaceModifier struct{}

func seBitBucketRequiresReplace() planmodifier.String { return seBitBucketRequiresReplaceModifier{} }

func (m seBitBucketRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seBitBucketRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seBitBucketRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seBitBucketUseStateForUnknownModifier struct{}

func seBitBucketUseStateForUnknown() planmodifier.String {
	return seBitBucketUseStateForUnknownModifier{}
}

func (m seBitBucketUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seBitBucketUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seBitBucketUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type seBitBucketStringDefault struct{ value string }

func seBitBucketDefaultString(v string) defaults.String { return seBitBucketStringDefault{v} }
func (d seBitBucketStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seBitBucketStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seBitBucketStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointBitBucketResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_bitbucket.
type ServiceEndpointBitBucketResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointBitBucketResource returns a new resource.Resource.
func NewServiceEndpointBitBucketResource() resource.Resource {
	return &ServiceEndpointBitBucketResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_bitbucket"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Bitbucket Cloud Service Connection within Azure DevOps. Authenticate with an Atlassian " +
			"email and API token (`email`, `api_token`), with a Bitbucket OAuth configuration (`oauth_configuration_id`), " +
			"or with the legacy `username` and `password`, which Azure DevOps withdrew in June 2026. Set exactly one of the three.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seBitBucketUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seBitBucketRequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seBitBucketDefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "The Bitbucket username. Set together with `password`; this credential type is withdrawn by Azure DevOps (June 2026), prefer `email` and `api_token`.",
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The Bitbucket password. Set together with `username`.",
			},
			"email": schema.StringAttribute{
				Optional:    true,
				Description: "The Atlassian account email for the Token scheme. Set together with `api_token`.",
			},
			"api_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The Atlassian API token for the Token scheme. Set together with `email`. Write-only: the API never returns it.",
			},
			"oauth_configuration_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the Bitbucket OAuth configuration for the OAuth2 scheme.",
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the Bitbucket account owning the connection, as recorded by Azure DevOps. Empty when the service did not record one.",
				PlanModifiers: []planmodifier.String{
					seBitBucketUseStateForUnknown(),
				},
			},
			"avatar_url": schema.StringAttribute{
				Computed:    true,
				Description: "The avatar URL of the Bitbucket account owning the connection, as recorded by Azure DevOps. Empty when the service did not record one.",
				PlanModifiers: []planmodifier.String{
					seBitBucketUseStateForUnknown(),
				},
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

// ConfigValidators requires exactly one complete credential set.
func (r *ServiceEndpointBitBucketResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{seBitBucketCredentialsValidator{}}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── State model ───────────────────────────────────────────────────────────────

type serviceEndpointBitBucketModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	Username             types.String `tfsdk:"username"`
	Password             types.String `tfsdk:"password"`
	Email                types.String `tfsdk:"email"`
	APIToken             types.String `tfsdk:"api_token"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	DisplayName          types.String `tfsdk:"display_name"`
	AvatarURL            types.String `tfsdk:"avatar_url"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointBitBucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid project ID", err.Error())
		return
	}
	endpoint, err := seBitBucketEndpoint(&plan, nil, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid credentials", err.Error())
		return
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: endpoint,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}

	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating service endpoint", "The API returned no endpoint ID.")
		return
	}

	// State is built from the create response, never from a read issued straight after the write.
	plan.ID = types.StringValue(created.Id.String())
	plan.DisplayName, plan.AvatarURL = seBitBucketOwnerData(created)
	plan.Authorization = seBitBucketBuildAuthMap(ctx, seBitBucketScheme(&plan))

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointBitBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	projectID := state.ProjectID.ValueString()

	ep, err := r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	// The password and api_token are never returned by the API; they keep their state value.
	scheme := seBitBucketApplyRead(&state, ep)
	state.Authorization = seBitBucketBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointBitBucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state serviceEndpointBitBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid project ID", err.Error())
		return
	}
	endpoint, err := seBitBucketEndpoint(&plan, &endpointID, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid credentials", err.Error())
		return
	}

	_, err = r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	// State is the plan that was written; a read issued straight after the write can still
	// return the old values. The owner metadata is service-recorded and keeps its prior value.
	plan.ID = state.ID
	plan.DisplayName, plan.AvatarURL = state.DisplayName, state.AvatarURL
	plan.Authorization = seBitBucketBuildAuthMap(ctx, seBitBucketScheme(&plan))

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may
// be given by name). The password and api_token are never returned by the API, so they stay null
// after import and Read fills in everything else.
func (r *ServiceEndpointBitBucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointBitBucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointBitBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	projectID := state.ProjectID.ValueString()
	projectIDs := []string{projectID}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func seBitBucketBuildAuthMap(ctx context.Context, scheme string) types.Map {
	elems := map[string]string{"scheme": scheme}
	m, _ := types.MapValueFrom(ctx, types.StringType, elems)
	return m
}

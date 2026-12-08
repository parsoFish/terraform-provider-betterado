package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*ServiceEndpointExternalTFSResource)(nil)
	_ resource.ResourceWithConfigure      = (*ServiceEndpointExternalTFSResource)(nil)
	_ resource.ResourceWithImportState    = (*ServiceEndpointExternalTFSResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ServiceEndpointExternalTFSResource)(nil)
)

// Authentication schemes of an external TFS service connection, with the
// authorization parameter that carries each scheme's secret.
const (
	seExternalTFSType        = "externaltfs"
	seExternalTFSSchemeToken = "Token"
	seExternalTFSSchemeBasic = "UsernamePassword"
	seExternalTFSParamToken  = "apitoken"
	seExternalTFSParamUser   = "username"
	seExternalTFSParamSecret = "password"
	seExternalTFSBlockPAT    = "auth_personal"
	seExternalTFSBlockBasic  = "auth_basic"
)

// ── local plan modifier + default helpers ─────────────────────────────────────

type seExternalTFSRequiresReplaceModifier struct{}

func seExternalTFSRequiresReplace() planmodifier.String {
	return seExternalTFSRequiresReplaceModifier{}
}

func (m seExternalTFSRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seExternalTFSRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seExternalTFSRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seExternalTFSUseStateForUnknownModifier struct{}

func seExternalTFSUseStateForUnknown() planmodifier.String {
	return seExternalTFSUseStateForUnknownModifier{}
}

func (m seExternalTFSUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seExternalTFSUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seExternalTFSUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type seExternalTFSStringDefault struct{ value string }

func seExternalTFSDefaultString(v string) defaults.String { return seExternalTFSStringDefault{v} }
func (d seExternalTFSStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seExternalTFSStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seExternalTFSStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointExternalTFSResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_externaltfs.
type ServiceEndpointExternalTFSResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointExternalTFSResource returns a new resource.Resource.
func NewServiceEndpointExternalTFSResource() resource.Resource {
	return &ServiceEndpointExternalTFSResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_externaltfs"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an External TFS Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seExternalTFSUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seExternalTFSRequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seExternalTFSDefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"connection_url": schema.StringAttribute{
				Required:    true,
				Description: "URL of the Azure DevOps organization or the TFS Project Collection to connect to.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme and parameters.",
			},
		},
		Blocks: map[string]schema.Block{
			seExternalTFSBlockPAT: schema.ListNestedBlock{
				Description: "Personal access token authentication. Exactly one of auth_personal and auth_basic is required.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"personal_access_token": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Personal access tokens are applicable only for connections targeting Azure DevOps organization or TFS 2017 (and higher).",
						},
					},
				},
			},
			seExternalTFSBlockBasic: schema.ListNestedBlock{
				Description: "Username and password authentication. Exactly one of auth_personal and auth_basic is required.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"username": schema.StringAttribute{
							Required:    true,
							Description: "The user name used to connect to the Azure DevOps organization or TFS server.",
						},
						"password": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The password used to connect. The API never returns it, so it is not refreshed from the service.",
						},
					},
				},
			},
		},
	}
}

// ValidateConfig requires exactly one authentication block. An unknown block
// (a dynamic block whose count is not yet known) is validated at apply time.
func (r *ServiceEndpointExternalTFSResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var personal, basic types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(seExternalTFSBlockPAT), &personal)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(seExternalTFSBlockBasic), &basic)...)
	if resp.Diagnostics.HasError() || personal.IsUnknown() || basic.IsUnknown() {
		return
	}
	if n := len(personal.Elements()) + len(basic.Elements()); n != 1 {
		resp.Diagnostics.AddError(
			"Invalid authentication configuration",
			fmt.Sprintf("Exactly one of the %s and %s blocks must be set, got %d.", seExternalTFSBlockPAT, seExternalTFSBlockBasic, n),
		)
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

type serviceEndpointExternalTFSAuthPersonalModel struct {
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
}

type serviceEndpointExternalTFSAuthBasicModel struct {
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

type serviceEndpointExternalTFSModel struct {
	ID                  types.String                                  `tfsdk:"id"`
	ProjectID           types.String                                  `tfsdk:"project_id"`
	ServiceEndpointName types.String                                  `tfsdk:"service_endpoint_name"`
	Description         types.String                                  `tfsdk:"description"`
	ConnectionURL       types.String                                  `tfsdk:"connection_url"`
	AuthPersonal        []serviceEndpointExternalTFSAuthPersonalModel `tfsdk:"auth_personal"`
	AuthBasic           []serviceEndpointExternalTFSAuthBasicModel    `tfsdk:"auth_basic"`
	Authorization       types.Map                                     `tfsdk:"authorization"`
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointExternalTFSModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint, scheme, err := seExternalTFSBuildEndpoint(plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint configuration", err.Error())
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
		resp.Diagnostics.AddError("Error creating service endpoint", "The API returned no service endpoint ID.")
		return
	}

	// State is the plan plus the write's own response: no read is issued
	// straight after the write, so a stale read cannot overwrite it.
	plan.ID = types.StringValue(created.Id.String())
	plan.Authorization = seExternalTFSBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointExternalTFSModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", fmt.Sprintf("%q is not a UUID: %s", state.ID.ValueString(), err))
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

	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}
	if ep.Url != nil {
		state.ConnectionURL = types.StringValue(*ep.Url)
	}

	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
	}
	state.Authorization = seExternalTFSBuildAuthMap(ctx, scheme)
	seExternalTFSApplyAuth(&state, ep, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The secrets are never returned by the API, so after an import the auth block
// carries the user name only and the first plan shows the secret to be set.
func (r *ServiceEndpointExternalTFSResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointExternalTFSModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state serviceEndpointExternalTFSModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", fmt.Sprintf("%q is not a UUID: %s", state.ID.ValueString(), err))
		return
	}
	endpoint, scheme, err := seExternalTFSBuildEndpoint(plan, &endpointID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint configuration", err.Error())
		return
	}

	if _, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	}); err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	// State is the plan: no read is issued straight after the write.
	plan.ID = state.ID
	plan.Authorization = seExternalTFSBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointExternalTFSResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointExternalTFSModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", fmt.Sprintf("%q is not a UUID: %s", state.ID.ValueString(), err))
		return
	}
	projectIDs := []string{state.ProjectID.ValueString()}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

// seExternalTFSBuildEndpoint builds the API object for the planned
// configuration and returns it with the authentication scheme it uses. The
// ID is set for an update only.
func seExternalTFSBuildEndpoint(plan serviceEndpointExternalTFSModel, endpointID *uuid.UUID) (*serviceendpoint.ServiceEndpoint, string, error) {
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		return nil, "", fmt.Errorf("project_id %q is not a UUID: %w", plan.ProjectID.ValueString(), err)
	}

	var scheme string
	var params map[string]string
	switch {
	case len(plan.AuthPersonal) == 1 && len(plan.AuthBasic) == 0:
		scheme = seExternalTFSSchemeToken
		params = map[string]string{seExternalTFSParamToken: plan.AuthPersonal[0].PersonalAccessToken.ValueString()}
	case len(plan.AuthBasic) == 1 && len(plan.AuthPersonal) == 0:
		scheme = seExternalTFSSchemeBasic
		params = map[string]string{
			seExternalTFSParamUser:   plan.AuthBasic[0].Username.ValueString(),
			seExternalTFSParamSecret: plan.AuthBasic[0].Password.ValueString(),
		}
	default:
		return nil, "", fmt.Errorf("exactly one of the %s and %s blocks must be set", seExternalTFSBlockPAT, seExternalTFSBlockBasic)
	}

	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()
	return &serviceendpoint.ServiceEndpoint{
		Id:          endpointID,
		Name:        converter.String(name),
		Owner:       converter.String("library"),
		Description: converter.String(description),
		Type:        converter.String(seExternalTFSType),
		Url:         converter.String(plan.ConnectionURL.ValueString()),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Parameters: &params,
			Scheme:     converter.String(scheme),
		},
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}, scheme, nil
}

// seExternalTFSApplyAuth sets the auth blocks of the state from what the API
// reports. The secrets are never returned, so the state's own are kept; the
// user name is refreshed so a change made outside Terraform shows as drift.
func seExternalTFSApplyAuth(state *serviceEndpointExternalTFSModel, ep *serviceendpoint.ServiceEndpoint, scheme string) {
	switch scheme {
	case seExternalTFSSchemeBasic:
		password := types.StringNull()
		if len(state.AuthBasic) > 0 {
			password = state.AuthBasic[0].Password
		}
		username := types.StringNull()
		if ep.Authorization != nil && ep.Authorization.Parameters != nil {
			if u, ok := (*ep.Authorization.Parameters)[seExternalTFSParamUser]; ok {
				username = types.StringValue(u)
			}
		}
		state.AuthBasic = []serviceEndpointExternalTFSAuthBasicModel{{Username: username, Password: password}}
		state.AuthPersonal = []serviceEndpointExternalTFSAuthPersonalModel{}
	case seExternalTFSSchemeToken:
		if state.AuthPersonal == nil {
			state.AuthPersonal = []serviceEndpointExternalTFSAuthPersonalModel{}
		}
		state.AuthBasic = []serviceEndpointExternalTFSAuthBasicModel{}
	}
}

func seExternalTFSBuildAuthMap(ctx context.Context, scheme string) types.Map {
	elems := map[string]string{"scheme": scheme}
	m, _ := types.MapValueFrom(ctx, types.StringType, elems)
	return m
}

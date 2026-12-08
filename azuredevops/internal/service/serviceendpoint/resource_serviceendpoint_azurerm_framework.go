package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource               = (*ServiceEndpointAzureRMResource)(nil)
	_ resource.ResourceWithConfigure  = (*ServiceEndpointAzureRMResource)(nil)
	_ resource.ResourceWithModifyPlan = (*ServiceEndpointAzureRMResource)(nil)

	_ resource.ResourceWithImportState    = (*ServiceEndpointAzureRMResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ServiceEndpointAzureRMResource)(nil)
)

// NewServiceEndpointAzureRMResource is the constructor for the framework provider.
func NewServiceEndpointAzureRMResource() resource.Resource {
	return &ServiceEndpointAzureRMResource{}
}

// ServiceEndpointAzureRMResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_azurerm.
type ServiceEndpointAzureRMResource struct {
	client *client.AggregatedClient
}

// serviceEndpointAzureRMCredentialsModel maps the credentials block.
type serviceEndpointAzureRMCredentialsModel struct {
	ServicePrincipalID          types.String `tfsdk:"serviceprincipalid"`
	ServicePrincipalKey         types.String `tfsdk:"serviceprincipalkey"`
	ServicePrincipalCertificate types.String `tfsdk:"serviceprincipalcertificate"`
}

// serviceEndpointAzureRMFeaturesModel maps the features block.
type serviceEndpointAzureRMFeaturesModel struct {
	Validate types.Bool `tfsdk:"validate"`
}

// serviceEndpointAzureRMModel is the resource state model.
type serviceEndpointAzureRMModel struct {
	ID                                   types.String                             `tfsdk:"id"`
	ProjectID                            types.String                             `tfsdk:"project_id"`
	ServiceEndpointName                  types.String                             `tfsdk:"service_endpoint_name"`
	Description                          types.String                             `tfsdk:"description"`
	Authorization                        types.Map                                `tfsdk:"authorization"`
	AzureRMSpnTenantID                   types.String                             `tfsdk:"azurerm_spn_tenantid"`
	AzureRMSubscriptionID                types.String                             `tfsdk:"azurerm_subscription_id"`
	AzureRMSubscriptionName              types.String                             `tfsdk:"azurerm_subscription_name"`
	AzureRMManagementGroupID             types.String                             `tfsdk:"azurerm_management_group_id"`
	AzureRMManagementGroupName           types.String                             `tfsdk:"azurerm_management_group_name"`
	ResourceGroup                        types.String                             `tfsdk:"resource_group"`
	Environment                          types.String                             `tfsdk:"environment"`
	ServiceEndpointAuthenticationScheme  types.String                             `tfsdk:"service_endpoint_authentication_scheme"`
	ServerURL                            types.String                             `tfsdk:"server_url"`
	WorkloadIdentityFederationIssuer     types.String                             `tfsdk:"workload_identity_federation_issuer"`
	WorkloadIdentityFederationSubject    types.String                             `tfsdk:"workload_identity_federation_subject"`
	ServicePrincipalID                   types.String                             `tfsdk:"service_principal_id"`
	AzureRMMLWorkspaceName               types.String                             `tfsdk:"azurerm_ml_workspace_name"`
	AzureRMMLWorkspaceLocation           types.String                             `tfsdk:"azurerm_ml_workspace_location"`
	PublishProfile                       types.String                             `tfsdk:"publish_profile"`
	Role                                 types.String                             `tfsdk:"role"`
	AccessToken                          types.String                             `tfsdk:"access_token"`
	AccessTokenFetchingMethod            types.String                             `tfsdk:"access_token_fetching_method"`
	OBOAuthorization                     types.Bool                               `tfsdk:"obo_authorization"`
	AppObjectID                          types.String                             `tfsdk:"app_object_id"`
	SpnObjectID                          types.String                             `tfsdk:"spn_object_id"`
	AzSpnRoleAssignmentID                types.String                             `tfsdk:"az_spn_role_assignment_id"`
	AzSpnRolePermissions                 types.String                             `tfsdk:"az_spn_role_permissions"`
	ResourceID                           types.String                             `tfsdk:"resource_id"`
	IdentityType                         types.String                             `tfsdk:"identity_type"`
	ScopeLevel                           types.String                             `tfsdk:"scope_level"`
	CreationMode                         types.String                             `tfsdk:"creation_mode"`
	IsDraft                              types.Bool                               `tfsdk:"is_draft"`
	RevertSchemeDeadline                 types.String                             `tfsdk:"revert_scheme_deadline"`
	WorkloadIdentityFederationIssuerType types.String                             `tfsdk:"workload_identity_federation_issuer_type"`
	Credentials                          []serviceEndpointAzureRMCredentialsModel `tfsdk:"credentials"`
	Features                             []serviceEndpointAzureRMFeaturesModel    `tfsdk:"features"`
}

func (r *ServiceEndpointAzureRMResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azurerm"
}

// ModifyPlan propagates service_principal_id from credentials[0].serviceprincipalid
// when credentials are present, so the plan always carries the correct known value.
//
// Without this, UseStateForUnknown would freeze the old SPN-ID in the plan during
// Update, causing a "provider produced inconsistent result" panic when the API
// returns the newly configured SPN-ID. With this modifier:
//   - Create: credentials.serviceprincipalid is known → plan matches API response.
//   - Update (changed creds): new ID is known → plan matches new API response.
//   - Idempotency re-plan: ID unchanged → plan matches state → no diff.
//   - No credentials (Automatic/MSI/WIF): fall back to prior state value if known.
func (r *ServiceEndpointAzureRMResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Only act on create/update (plan is non-null).
	if req.Plan.Raw.IsNull() {
		return
	}

	var plan serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if len(plan.Credentials) > 0 {
		spID := plan.Credentials[0].ServicePrincipalID
		if !spID.IsNull() && !spID.IsUnknown() {
			// Credentials are explicitly configured — the API will store exactly this ID.
			plan.ServicePrincipalID = spID
			resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
			return
		}
	}

	// No credentials block (Automatic/MSI/WIF) or SPN-ID is unknown.
	// Fall back to prior state value when known, to avoid spurious diffs.
	if !req.State.Raw.IsNull() {
		var state serviceEndpointAzureRMModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if !state.ServicePrincipalID.IsNull() && !state.ServicePrincipalID.IsUnknown() {
			plan.ServicePrincipalID = state.ServicePrincipalID
			resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
		}
	}
}

func (r *ServiceEndpointAzureRMResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). Secrets are never returned by the service, so they stay unset; the attributes whose
// schema default is the empty string are recorded so the Read that follows leaves no spurious diff.
func (r *ServiceEndpointAzureRMResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, map[string]string{
		"azurerm_subscription_id":       "",
		"azurerm_subscription_name":     "",
		"azurerm_management_group_id":   "",
		"azurerm_management_group_name": "",
		"azurerm_ml_workspace_name":     "",
		"azurerm_ml_workspace_location": "",
		"resource_group":                "",
	})
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureRMResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString()); !projectIDParsed {
		return
	}

	ep, err := r.expandToServiceEndpoint(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: ep,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating service endpoint", "the service returned no endpoint ID")
		return
	}

	// State is built from the write's own response, never from a read issued after it.
	plan.ID = types.StringValue(created.Id.String())
	if err := r.flattenFromServiceEndpoint(ctx, created, &plan); err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint response", err.Error())
		return
	}

	// State is saved before the connection is validated: a failed validation leaves the
	// endpoint in state, tainted, so the next apply replaces it and destroy removes it.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.validateConnectionIfRequested(ctx, &plan, ep, &resp.Diagnostics)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureRMResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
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

	if err := r.flattenFromServiceEndpoint(ctx, ep, &state); err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint response", err.Error())
		return
	}
	recoverManualCredentials(&state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureRMResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}

	if _, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString()); !projectIDParsed {
		return
	}

	ep, err := r.expandToServiceEndpoint(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}
	ep.Id = &endpointID

	updated, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   ep,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}
	if updated == nil {
		resp.Diagnostics.AddError("Error updating service endpoint", "the service returned no endpoint")
		return
	}

	plan.ID = state.ID
	if err := r.flattenFromServiceEndpoint(ctx, updated, &plan); err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint response", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.validateConnectionIfRequested(ctx, &plan, ep, &resp.Diagnostics)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureRMResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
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

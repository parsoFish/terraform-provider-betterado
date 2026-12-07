package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*ServiceEndpointAzureCRResource)(nil)
	_ resource.ResourceWithConfigure      = (*ServiceEndpointAzureCRResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*ServiceEndpointAzureCRResource)(nil)
	_ resource.ResourceWithImportState    = (*ServiceEndpointAzureCRResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ServiceEndpointAzureCRResource)(nil)
)

// ── plan modifier helpers ─────────────────────────────────────────────────────

type seAzureCRRequiresReplaceModifier struct{}

func seAzureCRRequiresReplace() planmodifier.String { return seAzureCRRequiresReplaceModifier{} }
func (m seAzureCRRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seAzureCRRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seAzureCRRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// seAzureCRCredentialsReplaceModifier replaces the connection when a credentials
// block it already has changes or goes away: the service rejects an update of
// the authorization data of an Azure Container Registry connection. A block
// added to a connection that has none (after an import) is applied in place.
type seAzureCRCredentialsReplaceModifier struct{}

func seAzureCRCredentialsReplace() planmodifier.List { return seAzureCRCredentialsReplaceModifier{} }

func (m seAzureCRCredentialsReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when the credentials change"
}

func (m seAzureCRCredentialsReplaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m seAzureCRCredentialsReplaceModifier) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.StateValue.IsNull() || len(req.StateValue.Elements()) == 0 {
		return
	}
	if req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seAzureCRUseStateForUnknownModifier struct{}

func seAzureCRUseStateForUnknown() planmodifier.String { return seAzureCRUseStateForUnknownModifier{} }

func (m seAzureCRUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seAzureCRUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seAzureCRUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── default helpers ───────────────────────────────────────────────────────────

type seAzureCRStringDefault struct{ value string }

func seAzureCRDefaultString(v string) defaults.String { return seAzureCRStringDefault{v} }
func (d seAzureCRStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seAzureCRStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seAzureCRStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointAzureCRResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_azurecr.
type ServiceEndpointAzureCRResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAzureCRResource returns a new resource.Resource.
func NewServiceEndpointAzureCRResource() resource.Resource {
	return &ServiceEndpointAzureCRResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azurecr"
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── ModifyPlan ────────────────────────────────────────────────────────────────

// ModifyPlan resolves computed-only fields to known values when the plan would
// otherwise show them as unknown (causing non-empty re-plans): the service
// principal id follows the credentials block when there is one, every other
// computed value keeps the prior state.
func (r *ServiceEndpointAzureCRResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if len(plan.Credentials) > 0 {
		if id := plan.Credentials[0].ServicePrincipalID; !id.IsNull() && !id.IsUnknown() {
			// The service stores exactly the configured principal id.
			plan.ServicePrincipalID = id
		}
	}

	if !req.State.Raw.IsNull() {
		var state serviceEndpointAzureCRModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		// Preserve computed fields from prior state when plan shows unknown.
		if plan.ServicePrincipalID.IsUnknown() && !state.ServicePrincipalID.IsNull() {
			plan.ServicePrincipalID = state.ServicePrincipalID
		}
		if plan.WorkloadIdentityFederationIssuer.IsUnknown() && !state.WorkloadIdentityFederationIssuer.IsNull() {
			plan.WorkloadIdentityFederationIssuer = state.WorkloadIdentityFederationIssuer
		}
		// The subject is built from the name of the connection: a rename changes it.
		if plan.WorkloadIdentityFederationSubject.IsUnknown() && !state.WorkloadIdentityFederationSubject.IsNull() &&
			plan.ServiceEndpointName.Equal(state.ServiceEndpointName) {
			plan.WorkloadIdentityFederationSubject = state.WorkloadIdentityFederationSubject
		}
		if plan.AppObjectID.IsUnknown() && !state.AppObjectID.IsNull() {
			plan.AppObjectID = state.AppObjectID
		}
		if plan.SpnObjectID.IsUnknown() && !state.SpnObjectID.IsNull() {
			plan.SpnObjectID = state.SpnObjectID
		}
		if plan.AzSpnRoleAssignmentID.IsUnknown() && !state.AzSpnRoleAssignmentID.IsNull() {
			plan.AzSpnRoleAssignmentID = state.AzSpnRoleAssignmentID
		}
		if plan.AzSpnRolePermissions.IsUnknown() && !state.AzSpnRolePermissions.IsNull() {
			plan.AzSpnRolePermissions = state.AzSpnRolePermissions
		}
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The service never returns the secrets, so they stay out of the imported state
// (the credentials block, access_token); Read fills in everything else.
func (r *ServiceEndpointAzureCRResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
		return
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	endpoint, diags := seAzureCRBuildEndpoint(ctx, &plan, &projectID, name, description, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: endpoint,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating AzureCR service endpoint", err.Error())
		return
	}

	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating AzureCR service endpoint", "The service returned no endpoint.")
		return
	}
	plan.ID = types.StringValue(created.Id.String())
	resp.Diagnostics.Append(seAzureCRFlattenResponse(ctx, created, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID in state", err.Error())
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
		resp.Diagnostics.AddError("Error reading AzureCR service endpoint", err.Error())
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(seAzureCRFlattenResponse(ctx, ep, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID in state", err.Error())
		return
	}
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
		return
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	// Carry forward computed fields from state during update
	if plan.ServicePrincipalID.IsUnknown() || plan.ServicePrincipalID.IsNull() {
		plan.ServicePrincipalID = state.ServicePrincipalID
	}
	if plan.AppObjectID.IsUnknown() || plan.AppObjectID.IsNull() {
		plan.AppObjectID = state.AppObjectID
	}
	if plan.SpnObjectID.IsUnknown() || plan.SpnObjectID.IsNull() {
		plan.SpnObjectID = state.SpnObjectID
	}
	if plan.AzSpnRoleAssignmentID.IsUnknown() || plan.AzSpnRoleAssignmentID.IsNull() {
		plan.AzSpnRoleAssignmentID = state.AzSpnRoleAssignmentID
	}
	if plan.AzSpnRolePermissions.IsUnknown() || plan.AzSpnRolePermissions.IsNull() {
		plan.AzSpnRolePermissions = state.AzSpnRolePermissions
	}

	endpoint, diags := seAzureCRBuildEndpoint(ctx, &plan, &projectID, name, description, true)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint.Id = &endpointID

	updated, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating AzureCR service endpoint", err.Error())
		return
	}

	if updated == nil {
		resp.Diagnostics.AddError("Error updating AzureCR service endpoint", "The service returned no endpoint.")
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(seAzureCRFlattenResponse(ctx, updated, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID in state", err.Error())
		return
	}
	projectID := state.ProjectID.ValueString()
	projectIDs := []string{projectID}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting AzureCR service endpoint", err.Error())
	}
}

package memberentitlementmanagement

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// spePlanRequiresReplace marks the resource for replacement when the string
// attribute value changes.
type spePlanRequiresReplace struct{}

func speRequiresReplace() planmodifier.String { return spePlanRequiresReplace{} }
func (m spePlanRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m spePlanRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m spePlanRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// speUseStateForUnknown copies the prior state value when the plan value is
// unknown (prevents perpetual diffs for computed-only attributes).
type speUseStateForUnknown struct{}

func speStateForUnknown() planmodifier.String { return speUseStateForUnknown{} }
func (m speUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m speUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m speUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServicePrincipalEntitlementResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServicePrincipalEntitlementResource)(nil)
	_ resource.ResourceWithImportState = (*ServicePrincipalEntitlementResource)(nil)
)

// ServicePrincipalEntitlementResource is the terraform-plugin-framework implementation of
// betterado_service_principal_entitlement.
type ServicePrincipalEntitlementResource struct {
	client *client.AggregatedClient
}

// NewServicePrincipalEntitlementResource returns a new resource.Resource for betterado_service_principal_entitlement.
func NewServicePrincipalEntitlementResource() resource.Resource {
	return &ServicePrincipalEntitlementResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ServicePrincipalEntitlementResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_service_principal_entitlement"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ServicePrincipalEntitlementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = servicePrincipalEntitlementResourceSchema()
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ServicePrincipalEntitlementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *ServicePrincipalEntitlementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model servicePrincipalEntitlementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	want, diags := expandServicePrincipalEntitlementFramework(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	added, err := addServicePrincipalEntitlementFramework(ctx, r.client, want)
	if err != nil {
		resp.Diagnostics.AddError("Error creating service principal entitlement", err.Error())
		return
	}
	if added == nil || added.Id == nil {
		resp.Diagnostics.AddError("Error creating service principal entitlement", "the API returned no entitlement id")
		return
	}

	settled, err := servicePrincipalEntitlementSettle(ctx, r.client, *added.Id, want, added)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service principal entitlement after create", err.Error())
		return
	}

	model.ID = types.StringValue(added.Id.String())
	resp.Diagnostics.Append(flattenServicePrincipalEntitlementFramework(ctx, &model, settled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ServicePrincipalEntitlementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model servicePrincipalEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := servicePrincipalEntitlementID(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service principal entitlement ID", err.Error())
		return
	}

	spe, gone, err := servicePrincipalEntitlementFetch(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service principal entitlement", err.Error())
		return
	}
	if gone {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(flattenServicePrincipalEntitlementFramework(ctx, &model, spe)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ServicePrincipalEntitlementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan servicePrincipalEntitlementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state servicePrincipalEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := servicePrincipalEntitlementID(&state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service principal entitlement ID", err.Error())
		return
	}

	want, diags := expandServicePrincipalEntitlementFramework(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ops, diags := servicePrincipalEntitlementPatchOperations(ctx, &state, &plan, want)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var written *memberentitlementmanagement.ServicePrincipalEntitlement
	if len(ops) > 0 {
		patchResponse, err := r.client.MemberEntitleManagementClient.UpdateServicePrincipalEntitlement(ctx,
			memberentitlementmanagement.UpdateServicePrincipalEntitlementArgs{
				ServicePrincipalId: &id,
				Document:           &ops,
			})
		if err != nil {
			resp.Diagnostics.AddError("Error updating service principal entitlement", err.Error())
			return
		}
		if patchResponse != nil && patchResponse.IsSuccess != nil && !*patchResponse.IsSuccess {
			resp.Diagnostics.AddError("Error updating service principal entitlement",
				getServicePrincipalEntitlementAPIErrorMessage(patchResponse.OperationResults))
			return
		}
		if patchResponse != nil {
			written = patchResponse.ServicePrincipalEntitlement
		}
	}

	var settled *memberentitlementmanagement.ServicePrincipalEntitlement
	if len(ops) == 0 {
		// Nothing the API stores changed, so there is no write to wait for.
		current, gone, fetchErr := servicePrincipalEntitlementFetch(ctx, r.client, id)
		if fetchErr == nil && gone {
			fetchErr = fmt.Errorf("service principal entitlement %s no longer exists", id)
		}
		settled, err = current, fetchErr
	} else {
		settled, err = servicePrincipalEntitlementSettle(ctx, r.client, id, want, written)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading service principal entitlement after update", err.Error())
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(flattenServicePrincipalEntitlementFramework(ctx, &plan, settled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServicePrincipalEntitlementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model servicePrincipalEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		return
	}

	id, err := servicePrincipalEntitlementID(&model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service principal entitlement ID", err.Error())
		return
	}

	err = r.client.MemberEntitleManagementClient.DeleteServicePrincipalEntitlement(ctx,
		memberentitlementmanagement.DeleteServicePrincipalEntitlementArgs{
			ServicePrincipalId: &id,
		})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting service principal entitlement", err.Error())
		return
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *ServicePrincipalEntitlementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	importID := req.ID
	id, err := uuid.Parse(importID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Only UUID values can be used for import [%s]", importID),
		)
		return
	}

	spe, gone, err := servicePrincipalEntitlementFetch(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service principal entitlement on import", err.Error())
		return
	}
	if gone {
		resp.Diagnostics.AddError(
			"Cannot import non-existent remote object",
			fmt.Sprintf("No service principal entitlement with id %s exists in the organization.", importID),
		)
		return
	}

	model := servicePrincipalEntitlementModel{ID: types.StringValue(importID)}
	resp.Diagnostics.Append(flattenServicePrincipalEntitlementFramework(ctx, &model, spe)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func addServicePrincipalEntitlementFramework(ctx context.Context, clients *client.AggregatedClient, spe *memberentitlementmanagement.ServicePrincipalEntitlement) (*memberentitlementmanagement.ServicePrincipalEntitlement, error) {
	response, err := clients.MemberEntitleManagementClient.AddServicePrincipalEntitlement(ctx,
		memberentitlementmanagement.AddServicePrincipalEntitlementArgs{
			ServicePrincipalEntitlement: spe,
		})
	if err != nil {
		return nil, err
	}

	if response.IsSuccess != nil && !*response.IsSuccess {
		opResults := []memberentitlementmanagement.ServicePrincipalEntitlementOperationResult{}
		if response.OperationResult != nil {
			opResults = append(opResults, *response.OperationResult)
		}
		return nil, fmt.Errorf("adding service principal entitlement: %s", getServicePrincipalEntitlementAPIErrorMessage(&opResults))
	}

	return response.ServicePrincipalEntitlement, nil
}

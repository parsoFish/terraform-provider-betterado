package memberentitlementmanagement

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*UserEntitlementResource)(nil)
	_ resource.ResourceWithConfigure        = (*UserEntitlementResource)(nil)
	_ resource.ResourceWithImportState      = (*UserEntitlementResource)(nil)
	_ resource.ResourceWithConfigValidators = (*UserEntitlementResource)(nil)
)

// UserEntitlementResource is the terraform-plugin-framework implementation of
// betterado_user_entitlement.
type UserEntitlementResource struct {
	client *client.AggregatedClient
}

// NewUserEntitlementResource returns a new resource.Resource for betterado_user_entitlement.
func NewUserEntitlementResource() resource.Resource {
	return &UserEntitlementResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *UserEntitlementResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_user_entitlement"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *UserEntitlementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = userEntitlementResourceSchema()
}

// ── ConfigValidators ──────────────────────────────────────────────────────────

// ConfigValidators returns validators that enforce the
// mutual-exclusivity provider 2.0.2 enforced constraints on principal_name / origin_id / origin.
//
//   - principal_name and origin_id are mutually exclusive.
//   - origin_id and origin must be supplied together (required-together).
//   - At least one of principal_name or origin_id must be supplied.
func (r *UserEntitlementResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		&ueIdentityValidator{},
	}
}

// ueIdentityValidator enforces the identity-field constraints.
type ueIdentityValidator struct{}

func (v *ueIdentityValidator) Description(_ context.Context) string {
	return "Validates principal_name / origin_id / origin mutual-exclusivity and required-together constraints"
}

func (v *ueIdentityValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v *ueIdentityValidator) ValidateResource(_ context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model userEntitlementModel
	resp.Diagnostics.Append(req.Config.Get(context.Background(), &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasPrincipalName := !model.PrincipalName.IsNull() && !model.PrincipalName.IsUnknown() && model.PrincipalName.ValueString() != ""
	hasOriginID := !model.OriginID.IsNull() && !model.OriginID.IsUnknown() && model.OriginID.ValueString() != ""
	hasOrigin := !model.Origin.IsNull() && !model.Origin.IsUnknown() && model.Origin.ValueString() != ""

	// principal_name and origin_id are mutually exclusive
	if hasPrincipalName && hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"Exactly one of `principal_name` or `origin_id` must be set, not both.",
		)
	}

	// at least one identity field is required
	if !hasPrincipalName && !hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"At least one of `principal_name` or `origin_id` must be set.",
		)
	}

	// origin_id and origin must be set together
	if hasOriginID && !hasOrigin {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"`origin` must be set when `origin_id` is set.",
		)
	}
	if hasOrigin && !hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"`origin_id` must be set when `origin` is set.",
		)
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *UserEntitlementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *UserEntitlementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model userEntitlementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	want, diags := expandUserEntitlementFramework(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	added, err := addUserEntitlementFramework(r.client, want)
	if err != nil {
		resp.Diagnostics.AddError("Error creating user entitlement", err.Error())
		return
	}
	if added == nil || added.Id == nil {
		resp.Diagnostics.AddError("Error creating user entitlement", "the API returned no entitlement id")
		return
	}

	settled, err := userEntitlementSettle(ctx, r.client, *added.Id, want, added)
	if err != nil {
		resp.Diagnostics.AddError("Error reading user entitlement after create", err.Error())
		return
	}

	model.ID = types.StringValue(added.Id.String())
	resp.Diagnostics.Append(flattenUserEntitlementWithAccount(ctx, r.client, &model, settled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *UserEntitlementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model userEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid user entitlement ID", err.Error())
		return
	}

	ue, gone, err := userEntitlementFetch(r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading user entitlement", err.Error())
		return
	}
	if gone {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(flattenUserEntitlementWithAccount(ctx, r.client, &model, ue)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *UserEntitlementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan userEntitlementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state userEntitlementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid user entitlement ID", err.Error())
		return
	}

	want, diags := expandUserEntitlementFramework(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ops, diags := userEntitlementPatchOperations(ctx, &state, &plan, want)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var written *memberentitlementmanagement.UserEntitlement
	if len(ops) > 0 {
		patchResponse, err := r.client.MemberEntitleManagementClient.UpdateUserEntitlement(r.client.Ctx,
			memberentitlementmanagement.UpdateUserEntitlementArgs{
				UserId:   &id,
				Document: &ops,
			})
		if err != nil {
			resp.Diagnostics.AddError("Error updating user entitlement", err.Error())
			return
		}
		if patchResponse == nil || patchResponse.IsSuccess == nil || !*patchResponse.IsSuccess {
			var results *[]memberentitlementmanagement.UserEntitlementOperationResult
			if patchResponse != nil {
				results = patchResponse.OperationResults
			}
			resp.Diagnostics.AddError("Error updating user entitlement", getUserEntitlementAPIErrorMessage(results))
			return
		}
		written = patchResponse.UserEntitlement
	}

	var settled *memberentitlementmanagement.UserEntitlement
	if len(ops) == 0 {
		// Nothing the API stores changed, so there is no write to wait for.
		current, gone, fetchErr := userEntitlementFetch(r.client, id)
		if fetchErr == nil && gone {
			fetchErr = fmt.Errorf("user entitlement %s no longer exists", id)
		}
		settled, err = current, fetchErr
	} else {
		settled, err = userEntitlementSettle(ctx, r.client, id, want, written)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading user entitlement after update", err.Error())
		return
	}

	plan.ID = state.ID
	resp.Diagnostics.Append(flattenUserEntitlementWithAccount(ctx, r.client, &plan, settled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *UserEntitlementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model userEntitlementModel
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

	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid user entitlement ID", err.Error())
		return
	}

	err = r.client.MemberEntitleManagementClient.DeleteUserEntitlement(r.client.Ctx,
		memberentitlementmanagement.DeleteUserEntitlementArgs{
			UserId: &id,
		})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting user entitlement", err.Error())
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

var userEntitlementEmailRegexp = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$")

func (r *UserEntitlementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	importID := req.ID
	id, err := uuid.Parse(importID)
	if err != nil {
		// Try UPN (email address)
		upn := importID
		if !userEntitlementEmailRegexp.MatchString(upn) {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				fmt.Sprintf("Only UUID and UPN values can be used for import [%s]", upn),
			)
			return
		}

		result, err := r.client.IdentityClient.ReadIdentities(r.client.Ctx, identity.ReadIdentitiesArgs{
			SearchFilter: converter.String("General"),
			FilterValue:  &upn,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error resolving UPN for import", err.Error())
			return
		}
		if result == nil || len(*result) == 0 {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("No entitlement found for [%s]", upn))
			return
		}
		if len(*result) > 1 {
			resp.Diagnostics.AddError("Ambiguous", fmt.Sprintf("More than one entitlement found for [%s]", upn))
			return
		}
		if (*result)[0].Id == nil {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("The identity found for [%s] has no id", upn))
			return
		}
		id = *(*result)[0].Id
		importID = id.String()
	}

	ue, gone, err := userEntitlementFetch(r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading user entitlement on import", err.Error())
		return
	}
	if gone {
		resp.Diagnostics.AddError(
			"Cannot import non-existent remote object",
			fmt.Sprintf("No user entitlement with id %s exists in the organization.", importID),
		)
		return
	}

	model := userEntitlementModel{ID: types.StringValue(importID)}
	resp.Diagnostics.Append(flattenUserEntitlementWithAccount(ctx, r.client, &model, ue)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func addUserEntitlementFramework(clients *client.AggregatedClient, userEntitlement *memberentitlementmanagement.UserEntitlement) (*memberentitlementmanagement.UserEntitlement, error) {
	response, err := clients.MemberEntitleManagementClient.AddUserEntitlement(clients.Ctx,
		memberentitlementmanagement.AddUserEntitlementArgs{
			UserEntitlement: userEntitlement,
		})
	if err != nil {
		return nil, err
	}
	if response == nil || response.IsSuccess == nil || !*response.IsSuccess {
		opResults := []memberentitlementmanagement.UserEntitlementOperationResult{}
		if response != nil && response.OperationResult != nil {
			opResults = append(opResults, *response.OperationResult)
		}
		return nil, fmt.Errorf("adding user entitlement: %s", getUserEntitlementAPIErrorMessage(&opResults))
	}
	return response.UserEntitlement, nil
}

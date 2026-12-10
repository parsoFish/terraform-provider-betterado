package securityroles

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &securityRoleAssignmentFrameworkResource{}
	_ resource.ResourceWithImportState = &securityRoleAssignmentFrameworkResource{}
)

// securityRoleAssignmentFrameworkResource is the terraform-plugin-framework
// implementation of betterado_securityrole_assignment.
type securityRoleAssignmentFrameworkResource struct {
	client *client.AggregatedClient
}

// NewSecurityRoleAssignmentResource returns a new framework resource for
// betterado_securityrole_assignment.
func NewSecurityRoleAssignmentResource() resource.Resource {
	return &securityRoleAssignmentFrameworkResource{}
}

// ── Metadata / Configure ──────────────────────────────────────────────────────

func (r *securityRoleAssignmentFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_securityrole_assignment"
}

func (r *securityRoleAssignmentFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── helpers ───────────────────────────────────────────────────────────────────

func assignmentID(scope, resourceID string, identityID uuid.UUID) string {
	return fmt.Sprintf("%s/%s/%s", scope, resourceID, identityID.String())
}

// applyAssignment returns a copy of the model with the server-computed fields
// filled from the API assignment. identity_id keeps the configured value when
// the API returns the UUID in a different letter case (the API lower-cases it),
// so an upper-case configuration does not produce a perpetual diff. role_name
// is taken from the API: the API rejects a role name of the wrong case on
// assignment, so the configured and the returned name can only differ by
// content.
func applyAssignment(m securityRoleAssignmentModel, a *sdkroles.SecurityRoleAssignment) securityRoleAssignmentModel {
	out := m
	if a == nil {
		return out
	}
	if a.Identity != nil {
		out.IdentityDisplayName = types.StringPointerValue(a.Identity.DisplayName)
		out.IdentityUniqueName = types.StringPointerValue(a.Identity.UniqueName)
		if a.Identity.ID != nil && !strings.EqualFold(*a.Identity.ID, m.IdentityID.ValueString()) {
			out.IdentityID = types.StringValue(*a.Identity.ID)
		}
	}
	if a.Role != nil {
		if a.Role.Name != nil {
			out.RoleName = types.StringValue(*a.Role.Name)
		}
		out.RoleDisplayName = types.StringPointerValue(a.Role.DisplayName)
		out.RoleAllowPerms = intPointerValue(a.Role.AllowPermissions)
		out.RoleDenyPerms = intPointerValue(a.Role.DenyPermissions)
		out.RoleIdentifier = types.StringPointerValue(a.Role.Identifier)
		out.RoleDescription = types.StringPointerValue(a.Role.Description)
	}
	out.Access = types.StringPointerValue(a.Access)
	out.AccessDisplayName = types.StringPointerValue(a.AccessDisplayName)
	return out
}

func intPointerValue(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *securityRoleAssignmentFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan securityRoleAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured with valid credentials.")
		return
	}

	// This timeout is the length of the write-convergence wait, applied by the retry
	// helper under the request context. It is not a deadline on the whole operation:
	// that would end the wait with a context error instead of its "timed out" report.
	timeout, diags := plan.Timeouts.Create(ctx, defaultAssignmentTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	identityID, err := uuid.Parse(plan.IdentityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identity_id", fmt.Sprintf("Could not parse identity_id as UUID: %s", err))
		return
	}

	scope := plan.Scope.ValueString()
	resourceID := plan.ResourceID.ValueString()
	roleName := plan.RoleName.ValueString()

	if err := r.client.SecurityRolesClient.SetSecurityRoleAssignment(ctx, &sdkroles.SetSecurityRoleAssignmentArgs{
		Scope:      &scope,
		ResourceId: &resourceID,
		IdentityId: &identityID,
		RoleName:   &roleName,
	}); err != nil {
		resp.Diagnostics.AddError("Error creating security role assignment", err.Error())
		return
	}

	assignment, err := r.waitForAssignment(ctx, scope, resourceID, identityID, roleName, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Error waiting for security role assignment", err.Error())
		return
	}

	plan.ID = types.StringValue(assignmentID(scope, resourceID, identityID))
	resp.Diagnostics.Append(resp.State.Set(ctx, applyAssignment(plan, assignment))...)
}

func (r *securityRoleAssignmentFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state securityRoleAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured with valid credentials.")
		return
	}

	identityID, err := uuid.Parse(state.IdentityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identity_id", fmt.Sprintf("Could not parse identity_id as UUID: %s", err))
		return
	}

	scope := state.Scope.ValueString()
	resourceID := state.ResourceID.ValueString()

	assignment, err := r.client.SecurityRolesClient.GetSecurityRoleAssignment(ctx, &sdkroles.GetSecurityRoleAssignmentArgs{
		Scope:      &scope,
		ResourceId: &resourceID,
		IdentityId: &identityID,
	})
	if err != nil {
		if isAssignmentNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading security role assignment", err.Error())
		return
	}

	// No entry for the identity, or one the identity holds only through a
	// parent scope: the explicit assignment this resource manages is gone.
	if isAssignmentGone(assignment) || isInheritedAccess(assignment) {
		resp.State.RemoveResource(ctx)
		return
	}

	// Scope and resource_id are the resource's identity key and are never
	// overwritten from the API (Role.Scope is the role definition's own scope).
	resp.Diagnostics.Append(resp.State.Set(ctx, applyAssignment(state, assignment))...)
}

func (r *securityRoleAssignmentFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan securityRoleAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured with valid credentials.")
		return
	}

	timeout, diags := plan.Timeouts.Update(ctx, defaultAssignmentTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	identityID, err := uuid.Parse(plan.IdentityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identity_id", fmt.Sprintf("Could not parse identity_id as UUID: %s", err))
		return
	}

	scope := plan.Scope.ValueString()
	resourceID := plan.ResourceID.ValueString()
	roleName := plan.RoleName.ValueString()

	if err := r.client.SecurityRolesClient.SetSecurityRoleAssignment(ctx, &sdkroles.SetSecurityRoleAssignmentArgs{
		Scope:      &scope,
		ResourceId: &resourceID,
		IdentityId: &identityID,
		RoleName:   &roleName,
	}); err != nil {
		resp.Diagnostics.AddError("Error updating security role assignment", err.Error())
		return
	}

	assignment, err := r.waitForAssignment(ctx, scope, resourceID, identityID, roleName, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Error waiting for security role assignment update", err.Error())
		return
	}

	// Preserve existing ID on update.
	var state securityRoleAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	plan.ID = state.ID

	resp.Diagnostics.Append(resp.State.Set(ctx, applyAssignment(plan, assignment))...)
}

func (r *securityRoleAssignmentFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state securityRoleAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured with valid credentials.")
		return
	}

	timeout, diags := state.Timeouts.Delete(ctx, defaultAssignmentTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	identityID, err := uuid.Parse(state.IdentityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identity_id", fmt.Sprintf("Could not parse identity_id as UUID: %s", err))
		return
	}

	scope := state.Scope.ValueString()
	resourceID := state.ResourceID.ValueString()

	if err := r.client.SecurityRolesClient.DeleteSecurityRoleAssignment(ctx, &sdkroles.DeleteSecurityRoleAssignmentArgs{
		Scope:      &scope,
		ResourceId: &resourceID,
		IdentityId: &identityID,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting security role assignment", err.Error())
		return
	}

	// The security-roles API is eventually consistent: the PATCH delete can
	// return 200 before the assignment disappears from subsequent GETs.
	if err := r.waitForDeletion(ctx, scope, resourceID, identityID, timeout); err != nil {
		resp.Diagnostics.AddError("Error waiting for security role assignment deletion", err.Error())
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// parseAssignmentID splits `<scope>/<resource_id>/<identity_id>`. The scope
// holds no slash and the identity is a UUID, so everything between the first
// and the last slash is the resource_id (which may itself contain slashes).
func parseAssignmentID(id string) (scope, resourceID string, identityID uuid.UUID, err error) {
	first := strings.Index(id, "/")
	last := strings.LastIndex(id, "/")
	if first <= 0 || last <= first+1 || last == len(id)-1 {
		return "", "", uuid.Nil, fmt.Errorf("unexpected ID format (%q), expected: <scope>/<resource_id>/<identity_id>", id)
	}
	identityID, err = uuid.Parse(id[last+1:])
	if err != nil {
		return "", "", uuid.Nil, fmt.Errorf("the identity_id part of %q is not a UUID: %w", id, err)
	}
	return id[:first], id[first+1 : last], identityID, nil
}

func (r *securityRoleAssignmentFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	scope, resourceID, identityID, err := parseAssignmentID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), assignmentID(scope, resourceID, identityID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("scope"), scope)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("resource_id"), resourceID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identity_id"), identityID.String())...)
	// An imported resource has no timeouts block until the configuration adds one.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("timeouts"), nullTimeouts())...)
}

// nullTimeouts is the unset `timeouts` block value.
func nullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
		"delete": types.StringType,
	})}
}

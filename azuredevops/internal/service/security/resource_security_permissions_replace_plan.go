package security

// resource_security_permissions_replace_plan.go is the plan-time warning of betterado_security_permissions
// for its replace attribute. With replace = true the principal's entry on the token is rewritten from
// exactly the permissions map, so an allow or a deny the map does not name is cleared; a plan only shows
// the map. The words and the decisions of the warning are those of the permissions resources
// (replaceplan); this file reads the entry the way the resource itself does.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
)

var _ resource.ResourceWithModifyPlan = &securityPermissionsFrameworkResource{}

// securityPermissionsReplaceTypeName names the resource in its plan warnings.
const securityPermissionsReplaceTypeName = "betterado_security_permissions"

// ModifyPlan warns, on a plan that creates or updates the resource with replace = true, of the permissions
// the principal holds on the token that `permissions` does not name and the apply will clear. It adds
// nothing on a destroy, on a plan that changes nothing, with replace = false or while a value it needs is
// unknown, and a failed read is a warning that the check could not be made, never an error.
func (r *securityPermissionsFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.client == nil || !replaceplan.PlanChangesTheResource(req) {
		return
	}
	var model securityPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !replaceplan.CanCheck(model.Replace, model.Principal, model.Permissions, model.NamespaceID, model.Token) {
		return
	}
	resp.Diagnostics.Append(r.replaceWarnings(ctx, &model)...)
}

// replaceWarnings reads the principal's entry on the token and names what replace = true would clear.
func (r *securityPermissionsFrameworkResource) replaceWarnings(ctx context.Context, model *securityPermissionsModel) diag.Diagnostics {
	principal := model.Principal.ValueString()
	token := model.Token.ValueString()

	held, err := r.heldBy(ctx, model.NamespaceID.ValueString(), token, principal)
	if err != nil {
		return replaceplan.Unchecked(securityPermissionsReplaceTypeName, principal, err)
	}
	return replaceplan.Cleared(securityPermissionsReplaceTypeName, principal, token, held, model.Permissions.Elements())
}

// heldBy reads what the principal holds on the token: the actions it has allowed or denied, and the bits
// the namespace gives no action name. A principal the service does not know is a failed read here: the
// apply fails on it, so there is nothing to list.
func (r *securityPermissionsFrameworkResource) heldBy(ctx context.Context, namespace, token, principal string) (replaceplan.Held, error) {
	namespaceID, err := uuid.Parse(namespace)
	if err != nil {
		return replaceplan.Held{}, fmt.Errorf("invalid namespace_id: %w", err)
	}
	descriptor, err := resolveIdentityDescriptor(ctx, r.client, principal)
	if err != nil {
		return replaceplan.Held{}, err
	}
	actions, err := r.getActionMap(ctx, namespaceID)
	if err != nil {
		return replaceplan.Held{}, err
	}
	snap, err := r.readSnapshot(ctx, namespaceID, token, descriptor)
	if err != nil {
		return replaceplan.Held{}, fmt.Errorf("querying ACL: %w", err)
	}
	defined := make([]int, 0, len(actions))
	for _, bit := range actions {
		defined = append(defined, bit)
	}
	held := replaceplan.UnnamedBits(snap.Allow, snap.Deny, defined)
	for name := range securityPermissionsFromBits(snap.Allow, snap.Deny, actions) {
		held.Actions = append(held.Actions, name)
	}
	return held, nil
}

package permissions

// permissions_replace_plan_resources.go gives the scoped permissions resources their
// ModifyPlan (the typed ones built on aclPermissionsSpec have their own in acl_permissions_resource.go): it reads
// the plan attribute by attribute and hands it to the shared check, permissionsReplaceWarnings.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

var _ resource.ResourceWithModifyPlan = &scopedPermissionsResource{}

// permissionsNamespaceUnlessGone passes a namespace on, or reports "nothing to check" (a nil namespace)
// when opening it failed because the object the token hangs on does not exist yet.
func permissionsNamespaceUnlessGone(sn *securityhelper.SecurityNamespace, err error, gone func(error) bool) (*securityhelper.SecurityNamespace, error) {
	if err != nil && gone != nil && gone(err) {
		return nil, nil
	}
	return sn, err
}

// ModifyPlan of the environment and agent pool resources: their scope attributes are chosen by the
// spec, so the plan is read attribute by attribute rather than into a model.
func (r *scopedPermissionsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.client == nil || !replaceplan.PlanChangesTheResource(req) {
		return
	}
	var target permissionsReplaceTarget
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("principal"), &target.Principal)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("permissions"), &target.Permissions)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("replace"), &target.Replace)...)
	scope := make(map[string]string, len(r.spec.ScopeNames))
	for _, name := range r.spec.ScopeNames {
		var value types.String
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(name), &value)...)
		target.Scope = append(target.Scope, value)
		scope[name] = value.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(permissionsReplaceWarnings(ctx, "betterado_"+r.spec.TypeSuffix, target, func() (*securityhelper.SecurityNamespace, error) {
		token, err := r.spec.Token(scope)
		if err != nil {
			return nil, err
		}
		return scopedPermissionsTarget{Namespace: r.spec.Namespace, Token: token, Principal: target.Principal.ValueString()}.namespace(ctx, r.client)
	})...)
}

package permissions

// permissions_replace_plan.go holds what every betterado_*_permissions resource shares about
// its replace attribute: the words that describe it, and the plan-time warning that names the
// permissions an apply with replace = true will clear. With replace = true the principal's entry
// on the token is rewritten from nothing, so a permission the configuration does not name is
// cleared; that is invisible in a plan, which only shows the permissions map.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// permissionsReplaceDescription describes the replace attribute of a permissions resource whose
// permissions are held on subject; the words are shared with betterado_security_permissions.
func permissionsReplaceDescription(subject string) string {
	return replaceplan.Description(subject)
}

// permissionsReplaceTarget is what a resource hands the check from its plan.
type permissionsReplaceTarget struct {
	Principal   types.String
	Permissions types.Map
	Replace     types.Bool
	// Scope holds every attribute the token is built from; the token is not known while one is unknown.
	Scope []attr.Value
}

// permissionsNamespaceFunc opens the security namespace on the token of the plan. It returns a nil
// namespace and no error when the object the token hangs on does not exist yet: there is no entry to clear.
type permissionsNamespaceFunc func() (*securityhelper.SecurityNamespace, error)

// permissionsReplaceKnown reports whether the check can be made: replace is on, and the principal, the
// permissions and the scope are all known.
func permissionsReplaceKnown(t permissionsReplaceTarget) bool {
	return replaceplan.CanCheck(t.Replace, t.Principal, t.Permissions, t.Scope...)
}

// permissionsReplaceWarnings reads the principal's current entry on the token and, when it holds an allow
// or a deny for an action the permissions map does not name, returns a warning that names the resource, the
// principal and those actions. It returns nothing when replace is false or a value is unknown. A read that
// fails is a warning that the check could not be made, never an error: the check must not fail a plan.
func permissionsReplaceWarnings(_ context.Context, typeName string, target permissionsReplaceTarget, namespace permissionsNamespaceFunc) diag.Diagnostics {
	if !permissionsReplaceKnown(target) {
		return nil
	}
	principal := target.Principal.ValueString()
	named := target.Permissions.Elements()

	sn, err := namespace()
	if err != nil {
		return replaceplan.Unchecked(typeName, principal, err)
	}
	if sn == nil {
		return nil
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		return replaceplan.Unchecked(typeName, principal, err)
	}

	definitions, err := sn.GetActionDefinitions()
	if err != nil {
		return replaceplan.Unchecked(typeName, principal, err)
	}
	defined := make([]int, 0, len(*definitions))
	for _, definition := range *definitions {
		if definition.Bit != nil {
			defined = append(defined, *definition.Bit)
		}
	}
	held := replaceplan.UnnamedBits(details.ExplicitAllow, details.ExplicitDeny, defined)
	for action, value := range details.Explicit {
		if value != securityhelper.PermissionTypeValues.NotSet {
			held.Actions = append(held.Actions, string(action))
		}
	}
	return replaceplan.Cleared(typeName, principal, sn.GetToken(), held, named)
}

// permissionsModifyPlan is the ModifyPlan of every permissions resource: it adds the warning of
// permissionsReplaceWarnings to a plan that creates or updates the resource, and nothing to a plan that
// destroys it or changes nothing. target picks what the check needs out of the planned model, namespace opens the
// namespace on the token of the planned model.
func permissionsModifyPlan[M any](
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
	typeName string,
	c *client.AggregatedClient,
	target func(*M) permissionsReplaceTarget,
	namespace func(context.Context, *M) (*securityhelper.SecurityNamespace, error),
) {
	if c == nil || !replaceplan.PlanChangesTheResource(req) {
		return
	}
	var model M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(permissionsReplaceWarnings(ctx, typeName, target(&model), func() (*securityhelper.SecurityNamespace, error) {
		return namespace(ctx, &model)
	})...)
}

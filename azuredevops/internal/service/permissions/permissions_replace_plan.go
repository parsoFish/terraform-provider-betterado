package permissions

// permissions_replace_plan.go holds what every betterado_*_permissions resource shares about
// its replace attribute: the words that describe it, and the plan-time warning that names the
// permissions an apply with replace = true will clear. With replace = true the principal's entry
// on the token is rewritten from nothing, so a permission the configuration does not name is
// cleared; that is invisible in a plan, which only shows the permissions map.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// permissionsReplaceDescriptionFormat is the description of the replace attribute of every
// permissions resource; the placeholder is what the permissions are held on ("this token",
// "the variable group", ...).
const permissionsReplaceDescriptionFormat = "When true (the default) permissions the principal holds on %s that `permissions` does not name are cleared; when false they are kept and only the named ones change."

// permissionsReplaceDescription describes the replace attribute of a permissions resource whose
// permissions are held on subject.
func permissionsReplaceDescription(subject string) string {
	return fmt.Sprintf(permissionsReplaceDescriptionFormat, subject)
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
	if t.Replace.IsNull() || t.Replace.IsUnknown() || !t.Replace.ValueBool() {
		return false
	}
	if t.Principal.IsNull() || t.Principal.IsUnknown() || t.Permissions.IsNull() || t.Permissions.IsUnknown() {
		return false
	}
	for _, value := range t.Scope {
		if value.IsUnknown() {
			return false
		}
	}
	return true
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

	var diags diag.Diagnostics
	sn, err := namespace()
	if err != nil {
		diags.AddWarning(permissionsReplaceUncheckedSummary(typeName), permissionsReplaceUncheckedDetail(principal, err))
		return diags
	}
	if sn == nil {
		return nil
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		diags.AddWarning(permissionsReplaceUncheckedSummary(typeName), permissionsReplaceUncheckedDetail(principal, err))
		return diags
	}

	var cleared []string
	for action, held := range details.Explicit {
		if _, isNamed := named[string(action)]; !isNamed && held != securityhelper.PermissionTypeValues.NotSet {
			cleared = append(cleared, string(action))
		}
	}
	if len(cleared) == 0 {
		return nil
	}
	sort.Strings(cleared)
	diags.AddWarning(
		fmt.Sprintf("%s will clear permissions its configuration does not name", typeName),
		fmt.Sprintf("replace is true (the default), so applying this change clears what %s holds on %s that `permissions` does not name: %s. "+
			"Set replace = false to keep them, or name them in `permissions`.",
			principal, sn.GetToken(), strings.Join(cleared, ", ")),
	)
	return diags
}

func permissionsReplaceUncheckedSummary(typeName string) string {
	return fmt.Sprintf("Could not check what %s will clear", typeName)
}

func permissionsReplaceUncheckedDetail(principal string, err error) string {
	return fmt.Sprintf("replace is true (the default), so applying this change clears the permissions %s holds on the token that `permissions` does not name. "+
		"Reading the current entry failed, so they could not be listed here: %s. The plan is not affected.", principal, err)
}

// permissionsPlanChangesTheResource reports whether the plan creates or updates the resource: a plan that
// destroys it (no planned value) or leaves it as it is changes nothing the check is about.
func permissionsPlanChangesTheResource(req resource.ModifyPlanRequest) bool {
	if req.Plan.Raw.IsNull() {
		return false
	}
	return req.State.Raw.IsNull() || !req.Plan.Raw.Equal(req.State.Raw)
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
	if c == nil || !permissionsPlanChangesTheResource(req) {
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

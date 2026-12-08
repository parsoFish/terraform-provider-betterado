// Package replaceplan holds what every resource with a `replace` attribute over a principal's
// permissions on a token shares: the words that describe the attribute, the plan-time warning that
// names the permissions an apply with replace = true will clear, and the checks that decide whether
// the warning can be made. With replace = true the principal's entry on the token is rewritten from
// nothing, so a permission the configuration does not name is cleared; that is invisible in a plan,
// which only shows the permissions map. The twenty resources of the permissions package and
// betterado_security_permissions all warn through it, each reading the entry its own way.
package replaceplan

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// descriptionFormat is the description of the replace attribute; the placeholder is what the
// permissions are held on ("this token", "the variable group", ...).
const descriptionFormat = "When true (the default) permissions the principal holds on %s that `permissions` does not name are cleared; when false they are kept and only the named ones change."

// Description describes the replace attribute of a resource whose permissions are held on subject.
func Description(subject string) string {
	return fmt.Sprintf(descriptionFormat, subject)
}

// CanCheck reports whether the warning can be made: replace is on, and the principal, the permissions
// and every attribute the token is built from (scope) are known. A null scope attribute is known.
func CanCheck(replace types.Bool, principal types.String, permissions types.Map, scope ...attr.Value) bool {
	if replace.IsNull() || replace.IsUnknown() || !replace.ValueBool() {
		return false
	}
	if principal.IsNull() || principal.IsUnknown() || permissions.IsNull() || permissions.IsUnknown() {
		return false
	}
	for _, value := range scope {
		if value.IsUnknown() {
			return false
		}
	}
	return true
}

// PlanChangesTheResource reports whether the plan creates or updates the resource: a plan that
// destroys it (no planned value) or leaves it as it is changes nothing the warning is about.
func PlanChangesTheResource(req resource.ModifyPlanRequest) bool {
	if req.Plan.Raw.IsNull() {
		return false
	}
	return req.State.Raw.IsNull() || !req.Plan.Raw.Equal(req.State.Raw)
}

// Cleared returns the warning for the actions the principal holds on the token (held: every action
// with an allow or a deny) that the permissions map does not name, or nothing when it names them all.
// Naming an action as notset is naming it: the configuration then says what becomes of it.
func Cleared(typeName, principal, token string, held []string, named map[string]attr.Value) diag.Diagnostics {
	var cleared []string
	for _, action := range held {
		if _, isNamed := named[action]; !isNamed {
			cleared = append(cleared, action)
		}
	}
	if len(cleared) == 0 {
		return nil
	}
	sort.Strings(cleared)
	var diags diag.Diagnostics
	diags.AddWarning(
		fmt.Sprintf("%s will clear permissions its configuration does not name", typeName),
		fmt.Sprintf("replace is true (the default), so applying this change clears what %s holds on %s that `permissions` does not name: %s. "+
			"Set replace = false to keep them, or name them in `permissions`.",
			principal, token, strings.Join(cleared, ", ")),
	)
	return diags
}

// Unchecked returns the warning that the check could not be made because reading the principal's
// entry failed. It is never an error: the check must not fail a plan.
func Unchecked(typeName, principal string, err error) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.AddWarning(
		fmt.Sprintf("Could not check what %s will clear", typeName),
		fmt.Sprintf("replace is true (the default), so applying this change clears the permissions %s holds on the token that `permissions` does not name. "+
			"Reading the current entry failed, so they could not be listed here: %s. The plan is not affected.", principal, err),
	)
	return diags
}

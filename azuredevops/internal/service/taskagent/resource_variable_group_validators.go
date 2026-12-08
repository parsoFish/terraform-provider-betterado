package taskagent

// resource_variable_group_validators.go — plan-time validation for
// betterado_variable_group and its data source: the checks the SDKv2 resource
// carried and the framework migration dropped.

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.ResourceWithValidateConfig = (*VariableGroupResource)(nil)

	variableGroupUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	variableGroupBlankRegexp = regexp.MustCompile(`\S`)
)

// variableGroupUUIDValidator rejects a value that is not a canonical UUID at plan time.
func variableGroupUUIDValidator() validator.String {
	return validate.UUIDStringCanonical()
}

// variableGroupNonBlankValidator rejects an empty or whitespace-only value.
func variableGroupNonBlankValidator() validator.String {
	return stringvalidator.RegexMatches(variableGroupBlankRegexp, "must not be empty or blank")
}

// ValidateConfig enforces the cross-attribute variable rules at plan time:
//
//   - a Key Vault group takes its variables from the vault, so a variable in it
//     must not set value, secret_value, is_secret or is_read_only (they would be
//     silently ignored);
//   - an ordinary variable carries either a value, or is_secret = true together
//     with a secret_value, never both.
func (r *VariableGroupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var variables, keyVault types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("variable"), &variables)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("key_vault"), &keyVault)...)
	if resp.Diagnostics.HasError() || variables.IsNull() || variables.IsUnknown() {
		return
	}

	// Whether the group is Key Vault backed is only known once key_vault is.
	hasKeyVault := !keyVault.IsNull() && !keyVault.IsUnknown() && len(keyVault.Elements()) > 0
	keyVaultUnknown := keyVault.IsUnknown()

	for i, elem := range variables.Elements() {
		obj, ok := elem.(basetypes.ObjectValue)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		var v variableModel
		if d := obj.As(ctx, &v, basetypes.ObjectAsOptions{}); d.HasError() {
			resp.Diagnostics.Append(d...)
			continue
		}
		at := path.Root("variable").AtListIndex(i)
		if hasKeyVault {
			resp.Diagnostics.Append(keyVaultVariableConflicts(at, v)...)
			continue
		}
		if keyVaultUnknown {
			continue
		}
		resp.Diagnostics.Append(plainVariableConflicts(at, v)...)
	}
}

// keyVaultVariableConflicts reports every plain-variable attribute set on a
// variable of a Key Vault group.
func keyVaultVariableConflicts(at path.Path, v variableModel) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, a := range []struct {
		name string
		set  bool
	}{
		{"value", !v.Value.IsNull()},
		{"secret_value", !v.SecretValue.IsNull()},
		{"is_secret", !v.IsSecret.IsNull()},
		{"is_read_only", !v.IsReadOnly.IsNull()},
	} {
		if a.set {
			diags.AddAttributeError(at.AtName(a.name), "Conflicting configuration",
				fmt.Sprintf("%q cannot be set on a variable when key_vault is configured: the variables of a Key Vault group come from the vault.", a.name))
		}
	}
	return diags
}

// plainVariableConflicts rejects mixing value with is_secret / secret_value,
// and is_secret / secret_value without each other.
func plainVariableConflicts(at path.Path, v variableModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if v.Value.IsUnknown() || v.SecretValue.IsUnknown() || v.IsSecret.IsUnknown() {
		return diags
	}
	name := v.Name.ValueString()
	valueSet := !v.Value.IsNull()
	secretValueSet := !v.SecretValue.IsNull()
	isSecret := v.IsSecret.ValueBool()

	switch {
	case valueSet && (secretValueSet || isSecret):
		diags.AddAttributeError(at, "Conflicting configuration",
			fmt.Sprintf("variable %q can have either only `value`, or both `is_secret` and `secret_value`; `value` cannot be combined with `is_secret = true` or `secret_value`.", name))
	case secretValueSet != isSecret:
		diags.AddAttributeError(at, "Conflicting configuration",
			fmt.Sprintf("variable %q: `is_secret = true` and `secret_value` must be set together.", name))
	}
	return diags
}

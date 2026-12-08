package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// -------------------------------------------------------------------------
// Variables expand/flatten
// -------------------------------------------------------------------------

// expandVariablesFramework converts a types.Map (MapNestedAttribute) of variableValueModel into
// *map[string]releaseapi.ConfigurationVariableValue.
func expandVariablesFramework(ctx context.Context, m types.Map) (*map[string]releaseapi.ConfigurationVariableValue, error) {
	if m.IsNull() || m.IsUnknown() {
		return nil, nil
	}
	var models map[string]variableValueModel
	if d := m.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding variables: %s", d)
	}
	result := make(map[string]releaseapi.ConfigurationVariableValue, len(models))
	for name, v := range models {
		result[name] = releaseapi.ConfigurationVariableValue{
			Value:         converter.String(v.Value.ValueString()),
			IsSecret:      converter.Bool(v.IsSecret.ValueBool()),
			AllowOverride: converter.Bool(v.AllowOverride.ValueBool()),
		}
	}
	return &result, nil
}

// flattenVariablesFramework converts *map[string]releaseapi.ConfigurationVariableValue into a
// types.Map (MapNestedAttribute).
//
// existingVars is the prior/plan-time map (before being overwritten by this call).
// ADO never returns secret variable values; when is_secret=true and the API returns
// an empty value, we preserve the existing value from existingVars so the provider
// does not produce an inconsistent result (was <secret>, now "").
func flattenVariablesFramework(ctx context.Context, vars *map[string]releaseapi.ConfigurationVariableValue, existingVars types.Map) (types.Map, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: variableValueAttrTypes}
	if vars == nil || len(*vars) == 0 {
		empty, d := types.MapValue(elemType, map[string]attr.Value{})
		return empty, d
	}

	// Build a lookup of existing variable values keyed by variable name.
	existingValsByName := map[string]string{}
	if !existingVars.IsNull() && !existingVars.IsUnknown() {
		for k, v := range existingVars.Elements() {
			obj, ok := v.(types.Object)
			if !ok {
				continue
			}
			if valAttr, ok := obj.Attributes()["value"].(types.String); ok && !valAttr.IsNull() && !valAttr.IsUnknown() {
				existingValsByName[k] = valAttr.ValueString()
			}
		}
	}

	var diags diag.Diagnostics
	objs := make(map[string]attr.Value, len(*vars))
	for name, v := range *vars {
		apiVal := ""
		if v.Value != nil {
			apiVal = *v.Value
		}
		isSecret := false
		if v.IsSecret != nil {
			isSecret = *v.IsSecret
		}
		allowOverride := false
		if v.AllowOverride != nil {
			allowOverride = *v.AllowOverride
		}
		// The variable `value` attribute is unconditionally Sensitive (write-only):
		// the configured/planned value is the source of truth and the framework
		// requires the post-apply value to match the plan EXACTLY. ADO does not
		// faithfully echo variable values (it returns an empty value for secrets,
		// and may normalise non-secret values), so always preserve the prior/plan
		// value when this variable was present in config/state. Fall back to the
		// API value only when there is no prior value (e.g. import).
		val := apiVal
		if existingVal, ok := existingValsByName[name]; ok {
			val = existingVal
		}
		obj, d := types.ObjectValue(variableValueAttrTypes, map[string]attr.Value{
			"value":          types.StringValue(val),
			"is_secret":      types.BoolValue(isSecret),
			"allow_override": types.BoolValue(allowOverride),
		})
		diags.Append(d...)
		objs[name] = obj
	}
	result, d := types.MapValue(elemType, objs)
	diags.Append(d...)
	return result, diags
}

// expandVariableGroupsFramework converts types.List of Int64 into []int.
func expandVariableGroupsFramework(ctx context.Context, list types.List) ([]int, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var vals []types.Int64
	if d := list.ElementsAs(ctx, &vals, false); d.HasError() {
		return nil, fmt.Errorf("decoding variable_groups: %s", d)
	}
	result := make([]int, len(vals))
	for i, v := range vals {
		result[i] = int(v.ValueInt64())
	}
	return result, nil
}

// flattenVariableGroupsFramework converts *[]int into types.List.
func flattenVariableGroupsFramework(groups *[]int) (types.List, diag.Diagnostics) {
	if groups == nil || len(*groups) == 0 {
		return types.ListValueMust(types.Int64Type, []attr.Value{}), nil
	}
	vals := make([]attr.Value, len(*groups))
	for i, g := range *groups {
		vals[i] = types.Int64Value(int64(g))
	}
	return types.ListValue(types.Int64Type, vals)
}

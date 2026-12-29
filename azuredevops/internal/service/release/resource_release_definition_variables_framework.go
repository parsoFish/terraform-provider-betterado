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
//
// A secret whose value is "" is one Terraform does not know (see flattenVariablesFramework). It is sent without a
// value, as the service itself returns it, never as "", which would replace the stored secret with an empty one.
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
		variable := releaseapi.ConfigurationVariableValue{
			Value:         converter.String(v.Value.ValueString()),
			IsSecret:      converter.Bool(v.IsSecret.ValueBool()),
			AllowOverride: converter.Bool(v.AllowOverride.ValueBool()),
		}
		if v.IsSecret.ValueBool() && v.Value.ValueString() == "" {
			variable.Value = nil
		}
		result[name] = variable
	}
	return &result, nil
}

// releaseDefinitionVariableModels decodes a variables map. An entry that is not known yet is left out.
func releaseDefinitionVariableModels(vars types.Map) map[string]variableValueModel {
	models := map[string]variableValueModel{}
	for name, v := range vars.Elements() {
		obj, ok := v.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}
		attrs := obj.Attributes()
		value, okValue := attrs["value"].(types.String)
		isSecret, okSecret := attrs["is_secret"].(types.Bool)
		allowOverride, okOverride := attrs["allow_override"].(types.Bool)
		if okValue && okSecret && okOverride {
			models[name] = variableValueModel{Value: value, IsSecret: isSecret, AllowOverride: allowOverride}
		}
	}
	return models
}

// flattenVariablesFramework converts *map[string]releaseapi.ConfigurationVariableValue into a
// types.Map (MapNestedAttribute).
//
// The value of a plain variable is the one the service holds, so that an edit made outside
// Terraform shows in the plan. The service never returns the value of a secret: it is taken from
// existingVars (the prior state on a read, the plan after a write), and only when the variable was
// secret there too, because the value of a variable that has since become secret is not known.
// A secret with no known value is "". Create and Update keep the planned value whatever this
// returns (mergePlanComputed).
func flattenVariablesFramework(vars *map[string]releaseapi.ConfigurationVariableValue, existingVars types.Map) (types.Map, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: variableValueAttrTypes}
	if vars == nil || len(*vars) == 0 {
		empty, d := types.MapValue(elemType, map[string]attr.Value{})
		return empty, d
	}

	existing := releaseDefinitionVariableModels(existingVars)
	var diags diag.Diagnostics
	objs := make(map[string]attr.Value, len(*vars))
	for name, v := range *vars {
		isSecret := converter.ToBool(v.IsSecret, false)
		value := ""
		if !isSecret {
			value = converter.ToString(v.Value, "")
		} else if prior, ok := existing[name]; ok && prior.IsSecret.ValueBool() {
			value = prior.Value.ValueString()
		}
		obj, d := types.ObjectValue(variableValueAttrTypes, map[string]attr.Value{
			"value":          types.StringValue(value),
			"is_secret":      types.BoolValue(isSecret),
			"allow_override": types.BoolValue(converter.ToBool(v.AllowOverride, false)),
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

package taskagent

// resource_variable_group_convert.go — expand (plan model to API parameters),
// flatten (API variable group to state model) and the plan-order merge for
// betterado_variable_group.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── Expand / Flatten helpers ─────────────────────────────────────────────────

// expandToParams converts the Terraform plan model to an AzDO VariableGroupParameters.
//
// existingRefs are the project references the group already carries on the
// service (nil on create). References to projects other than the owning one are
// kept as they are, so an update never unshares a group that was shared out of band.
func (r *VariableGroupResource) expandToParams(ctx context.Context, plan *variableGroupModel, existingRefs []taskagent.VariableGroupProjectReference) (*taskagent.VariableGroupParameters, diag.Diagnostics) {
	var diags diag.Diagnostics

	projectID := plan.ProjectID.ValueString()
	name := plan.Name.ValueString()
	description := plan.Description.ValueString()

	projectUUID, err := uuid.Parse(projectID)
	if err != nil {
		diags.AddError("Invalid project_id", fmt.Sprintf("Cannot parse project_id %q as UUID: %v", projectID, err))
		return nil, diags
	}

	// Expand variables from list
	var variableElems []variableModel
	diags.Append(plan.Variable.ElementsAs(ctx, &variableElems, false)...)
	if diags.HasError() {
		return nil, diags
	}

	variableMap := make(map[string]interface{})
	for _, v := range variableElems {
		varName := v.Name.ValueString()
		isSecret := v.IsSecret.ValueBool()
		value := v.Value.ValueString()
		if isSecret {
			value = v.SecretValue.ValueString()
		}
		variableMap[varName] = taskagent.VariableValue{
			Value:      converter.String(value),
			IsSecret:   converter.Bool(isSecret),
			IsReadOnly: converter.Bool(v.IsReadOnly.ValueBool()),
		}
	}

	params := &taskagent.VariableGroupParameters{
		Name:                           &name,
		Description:                    &description,
		Variables:                      &variableMap,
		VariableGroupProjectReferences: mergeProjectReferences(existingRefs, projectUUID, name, description),
	}

	// Key vault
	if !plan.KeyVault.IsNull() && !plan.KeyVault.IsUnknown() {
		var kvElems []keyVaultModel
		diags.Append(plan.KeyVault.ElementsAs(ctx, &kvElems, false)...)
		if diags.HasError() {
			return nil, diags
		}
		if len(kvElems) == 1 {
			kv := kvElems[0]
			kvName := kv.Name.ValueString()
			seID := kv.ServiceEndpointID.ValueString()
			depth := int(kv.SearchDepth.ValueInt64())
			if depth == 0 {
				depth = 20
			}

			seUUID, err := uuid.Parse(seID)
			if err != nil {
				diags.AddError("Invalid service_endpoint_id", fmt.Sprintf("Cannot parse %q as UUID: %v", seID, err))
				return nil, diags
			}

			params.ProviderData = taskagent.AzureKeyVaultVariableGroupProviderData{
				ServiceEndpointId: &seUUID,
				Vault:             &kvName,
				LastRefreshedOn:   &azuredevops.Time{Time: time.Now()},
			}
			params.Type = converter.String(azureKeyVaultType)

			// searchAzureKVSecrets expects variables as []interface{} with a "name" key
			// in each element (the element format provider 2.0.2 used).
			kvVarList := make([]interface{}, 0, len(variableElems))
			for _, v := range variableElems {
				kvVarList = append(kvVarList, map[string]interface{}{
					"name": v.Name.ValueString(),
				})
			}
			kvSecrets, invalidSecrets, err := searchAzureKVSecrets(ctx, r.client, projectID, kvName, seID, kvVarList, depth)
			if err != nil {
				diags.AddError("Error fetching Key Vault secrets", err.Error())
				return nil, diags
			}
			if len(invalidSecrets) > 0 {
				diags.AddError("Invalid Key Vault secrets", fmt.Sprintf("Cannot find secrets %v in vault %s", invalidSecrets, kvName))
				return nil, diags
			}
			params.Variables = &kvSecrets
		}
	}

	return params, diags
}

// flattenToModel converts an AzDO VariableGroup into the Terraform state model.
//
// priorState is used to:
//   - recover secret_value (API never returns secret values), and
//   - determine the ordering of the variable list. Variables are emitted in
//     the same order as they appear in priorState (to avoid spurious list-
//     index diffs on subsequent plans); API variables not present in priorState
//     are appended alphabetically at the end.
//
// When priorState is nil (import) variables are returned sorted alphabetically.
func (r *VariableGroupResource) flattenToModel(ctx context.Context, vg *taskagent.VariableGroup, projectID string, priorState *variableGroupModel) (variableGroupModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	meta := flattenVariableGroupMeta(vg)
	model := variableGroupModel{
		ID:          types.StringValue(strconv.Itoa(*vg.Id)),
		ProjectID:   types.StringValue(projectID),
		Name:        types.StringValue(converter.ToString(vg.Name, "")),
		Description: types.StringValue(converter.ToString(vg.Description, "")),
		AllowAccess: types.BoolValue(false), // filled by caller
		Type:        types.StringValue(meta.Type),
		IsShared:    types.BoolValue(meta.IsShared),
		CreatedBy:   types.StringValue(meta.CreatedBy),
		CreatedOn:   types.StringValue(meta.CreatedOn),
		ModifiedBy:  types.StringValue(meta.ModifiedBy),
		ModifiedOn:  types.StringValue(meta.ModifiedOn),
	}

	// Build prior-state maps for secret recovery and ordering.
	priorSecrets := map[string]string{}
	priorOrder := []string{} // ordered names from prior state
	priorSet := map[string]bool{}
	if priorState != nil && !priorState.Variable.IsNull() {
		var priorVars []variableModel
		diags.Append(priorState.Variable.ElementsAs(ctx, &priorVars, false)...)
		if diags.HasError() {
			return model, diags
		}
		for _, pv := range priorVars {
			n := pv.Name.ValueString()
			priorSecrets[n] = pv.SecretValue.ValueString()
			priorOrder = append(priorOrder, n)
			priorSet[n] = true
		}
	}

	// Build the ordered variable name list:
	//   1. Names present in prior state, in prior state order (skip API-deleted ones).
	//   2. Names in the API result not present in prior state, alphabetically appended.
	apiVarSet := make(map[string]bool, len(*vg.Variables))
	for varName := range *vg.Variables {
		apiVarSet[varName] = true
	}

	varNames := make([]string, 0, len(*vg.Variables))
	for _, n := range priorOrder {
		if apiVarSet[n] {
			varNames = append(varNames, n)
		}
	}
	// Append new names (in API result but not prior state) alphabetically.
	newNames := make([]string, 0)
	for n := range apiVarSet {
		if !priorSet[n] {
			newNames = append(newNames, n)
		}
	}
	sort.Strings(newNames)
	varNames = append(varNames, newNames...)

	// Build variables list (sorted by name).
	isKeyVault := isKeyVaultVariableGroupType(vg.Type)
	varObjects := make([]attr.Value, 0, len(*vg.Variables))
	for _, varName := range varNames {
		varVal := (*vg.Variables)[varName]
		vm, err := flattenVariable(varName, varVal, isKeyVault, priorSecrets[varName])
		if err != nil {
			diags.AddError("Error reading variable", err.Error())
			return model, diags
		}

		obj, d := types.ObjectValueFrom(ctx, variableAttrTypes, vm)
		diags.Append(d...)
		if diags.HasError() {
			return model, diags
		}
		varObjects = append(varObjects, obj)
	}

	varList, d := types.ListValue(types.ObjectType{AttrTypes: variableAttrTypes}, varObjects)
	diags.Append(d...)
	if diags.HasError() {
		return model, diags
	}
	model.Variable = varList

	// Key vault block — return null when not a key-vault VG so that the planned
	// null matches the state null (returning an empty list would cause Terraform
	// to report "was null, but now cty.ListValEmpty(...)").
	if isKeyVault {
		providerDataJSON, err := json.Marshal(vg.ProviderData)
		if err != nil {
			diags.AddError("Error marshaling key vault provider data", err.Error())
			return model, diags
		}
		var pd taskagent.AzureKeyVaultVariableGroupProviderData
		if err := json.Unmarshal(providerDataJSON, &pd); err != nil {
			diags.AddError("Error unmarshaling key vault provider data", err.Error())
			return model, diags
		}
		seID := ""
		if pd.ServiceEndpointId != nil {
			seID = pd.ServiceEndpointId.String()
		}
		vaultName := converter.ToString(pd.Vault, "")

		// Recover search_depth from prior state
		searchDepth := int64(20)
		if priorState != nil && !priorState.KeyVault.IsNull() {
			var priorKV []keyVaultModel
			diags.Append(priorState.KeyVault.ElementsAs(ctx, &priorKV, false)...)
			if len(priorKV) == 1 {
				searchDepth = priorKV[0].SearchDepth.ValueInt64()
			}
		}

		kvObj, d := types.ObjectValueFrom(ctx, keyVaultAttrTypes, keyVaultModel{
			Name:              types.StringValue(vaultName),
			ServiceEndpointID: types.StringValue(seID),
			SearchDepth:       types.Int64Value(searchDepth),
			LastRefreshedOn:   types.StringValue(timeString(pd.LastRefreshedOn)),
		})
		diags.Append(d...)
		if diags.HasError() {
			return model, diags
		}
		kvList, d := types.ListValue(types.ObjectType{AttrTypes: keyVaultAttrTypes}, []attr.Value{kvObj})
		diags.Append(d...)
		if diags.HasError() {
			return model, diags
		}
		model.KeyVault = kvList
	} else {
		// Return null (not empty list) for key_vault when the VG is not a
		// key-vault type.  The schema marks key_vault as Optional (not
		// Computed), so the plan value is null when the user omits it; an
		// empty list would mismatch and trigger an "inconsistent result"
		// error from Terraform core.
		model.KeyVault = types.ListNull(types.ObjectType{AttrTypes: keyVaultAttrTypes})
	}

	return model, diags
}

// mergeVariableListWithPlan returns the API-derived list but re-ordered and
// re-valued to match the plan's variable list.  This is necessary for two
// reasons:
//
//  1. Plan order: the plan list is in user-config order; the API-derived list
//     is sorted alphabetically by name (flattenToModel's stable ordering).
//     Terraform's post-apply consistency check compares by list index, so the
//     orders must match.
//
//  2. Sensitive values: the API never returns secret values. flattenToModel
//     recovers them from priorState, but for Create the priorState is the
//     plan (secret_value is known in plan, unknown in "prior state").  By
//     copying plan elements for variables that exist in the plan, we ensure
//     the returned state has the exact sensitive values Terraform planned,
//     which satisfies the "inconsistent values for sensitive attribute" check.
func (r *VariableGroupResource) mergeVariableListWithPlan(ctx context.Context, apiList, planList types.List) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics

	var planVars []variableModel
	if d := planList.ElementsAs(ctx, &planVars, false); d.HasError() {
		diags.Append(d...)
		return apiList, diags
	}

	var apiVars []variableModel
	if d := apiList.ElementsAs(ctx, &apiVars, false); d.HasError() {
		diags.Append(d...)
		return apiList, diags
	}

	// Build name→apiVar lookup for computed fields (content_type, enabled, expires).
	apiByName := make(map[string]variableModel, len(apiVars))
	for _, v := range apiVars {
		apiByName[v.Name.ValueString()] = v
	}

	// Build result in plan order: prefer plan values for configured attributes,
	// take computed attributes from the API result.
	merged := make([]attr.Value, 0, len(planVars))
	for _, pv := range planVars {
		name := pv.Name.ValueString()
		av, inAPI := apiByName[name]

		m := variableModel{
			Name:        pv.Name,
			Value:       pv.Value,
			SecretValue: pv.SecretValue,
			IsSecret:    pv.IsSecret,
			IsReadOnly:  pv.IsReadOnly,
		}
		// Computed-only fields come from the API result when available.
		if inAPI {
			m.ContentType = av.ContentType
			m.Enabled = av.Enabled
			m.Expires = av.Expires
		} else {
			m.ContentType = types.StringValue("")
			m.Enabled = types.BoolValue(false)
			m.Expires = types.StringValue("")
		}

		obj, d := types.ObjectValueFrom(ctx, variableAttrTypes, m)
		if d.HasError() {
			diags.Append(d...)
			return apiList, diags
		}
		merged = append(merged, obj)
	}

	result, d := types.ListValue(types.ObjectType{AttrTypes: variableAttrTypes}, merged)
	if d.HasError() {
		diags.Append(d...)
		return apiList, diags
	}
	return result, diags
}

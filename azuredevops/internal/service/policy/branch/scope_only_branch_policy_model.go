package branch

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

// Policy type IDs of the two scope-only branch policies.
// https://learn.microsoft.com/en-us/rest/api/azure/devops/policy/types/list
var (
	// CopilotCodeReview is "Automatic Copilot code review".
	CopilotCodeReview = uuid.MustParse("6b227907-7d27-46ea-841a-7f6fe96eef5c")
	// ProofOfPresence is "Proof Of Presence".
	ProofOfPresence = uuid.MustParse("67ed70bd-2a6b-4006-af44-be590463f46d")
)

// scopeOnlyBranchPolicyKind names one branch policy type whose only setting is
// its scope: one resource and one data source are built from each kind.
type scopeOnlyBranchPolicyKind struct {
	// resourceSuffix follows the provider type name, e.g. "_branch_policy_copilot_code_review".
	resourceSuffix string
	typeID         uuid.UUID
	// label is the policy's display name, used in descriptions and diagnostics.
	label string
}

// scopeOnlyBranchPolicyModel is the state model shared by the resources and
// data sources of every scope-only branch policy.
type scopeOnlyBranchPolicyModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	Blocking  types.Bool   `tfsdk:"blocking"`
	Settings  types.List   `tfsdk:"settings"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

type scopeOnlyBranchPolicySettingsModel struct {
	Scope types.List `tfsdk:"scope"`
}

func scopeOnlyBranchPolicySettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"scope": types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

// expandScopeOnlyBranchPolicy builds the API configuration from the model.
func expandScopeOnlyBranchPolicy(ctx context.Context, kind scopeOnlyBranchPolicyKind, model *scopeOnlyBranchPolicyModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()

	var settingsList []scopeOnlyBranchPolicySettingsModel
	diags.Append(model.Settings.ElementsAs(ctx, &settingsList, false)...)
	if diags.HasError() {
		return nil, nil, diags
	}
	if len(settingsList) != 1 {
		diags.AddError("Invalid settings",
			fmt.Sprintf("exactly one settings block is required for a %s policy, got %d", kind.label, len(settingsList)))
		return nil, nil, diags
	}

	scopes, d := expandScopesFramework(ctx, settingsList[0].Scope)
	diags.Append(d...)
	if diags.HasError() {
		return nil, nil, diags
	}

	typeID := kind.typeID
	pc := &policy.PolicyConfiguration{
		IsEnabled:  boolPtr(model.Enabled.ValueBool()),
		IsBlocking: boolPtr(model.Blocking.ValueBool()),
		Type:       &policy.PolicyTypeRef{Id: &typeID},
		Settings:   map[string]interface{}{"scope": scopes},
	}
	if !model.IsEnterpriseManaged.IsNull() && !model.IsEnterpriseManaged.IsUnknown() {
		pc.IsEnterpriseManaged = boolPtr(model.IsEnterpriseManaged.ValueBool())
	}
	if !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != "" {
		id, err := strconv.Atoi(model.ID.ValueString())
		if err != nil {
			diags.AddError("Invalid policy ID", fmt.Sprintf("the policy configuration ID %q is not an integer", model.ID.ValueString()))
			return nil, nil, diags
		}
		pc.Id = &id
	}
	return pc, &projectID, diags
}

// flattenScopeOnlyBranchPolicy copies a configuration returned by the service
// into the model. It is used for the write responses as well as for reads, so
// no state is ever built from a read issued straight after a write.
func flattenScopeOnlyBranchPolicy(ctx context.Context, kind scopeOnlyBranchPolicyKind, model *scopeOnlyBranchPolicyModel, pc *policy.PolicyConfiguration, projectID string) diag.Diagnostics {
	var diags diag.Diagnostics
	if pc == nil || pc.Id == nil {
		diags.AddError("Invalid policy configuration", "the service returned a policy configuration without an id")
		return diags
	}
	if pc.Type == nil || pc.Type.Id == nil || *pc.Type.Id != kind.typeID {
		diags.AddError("Wrong policy type",
			fmt.Sprintf("policy configuration %d is not a %s policy (type %s)", *pc.Id, kind.label, kind.typeID))
		return diags
	}

	model.ProjectID = types.StringValue(projectID)
	model.ID = types.StringValue(strconv.Itoa(*pc.Id))
	model.Enabled = types.BoolValue(pc.IsEnabled != nil && *pc.IsEnabled)
	model.Blocking = types.BoolValue(pc.IsBlocking != nil && *pc.IsBlocking)
	model.IsEnterpriseManaged = types.BoolValue(pc.IsEnterpriseManaged != nil && *pc.IsEnterpriseManaged)
	model.Revision = types.Int64Null()
	if pc.Revision != nil {
		model.Revision = types.Int64Value(int64(*pc.Revision))
	}
	model.CreatedBy = types.StringValue("")
	if pc.CreatedBy != nil && pc.CreatedBy.DisplayName != nil {
		model.CreatedBy = types.StringValue(*pc.CreatedBy.DisplayName)
	}
	model.CreatedDate = types.StringValue("")
	if pc.CreatedDate != nil {
		model.CreatedDate = types.StringValue(pc.CreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}

	settingsJSON, err := json.Marshal(pc.Settings)
	if err != nil {
		diags.AddError("Failed to marshal policy settings", err.Error())
		return diags
	}
	var rawMap map[string]interface{}
	if err := json.Unmarshal(settingsJSON, &rawMap); err != nil {
		diags.AddError("Failed to unmarshal policy settings map", err.Error())
		return diags
	}
	scopeList, d := flattenScopesFramework(ctx, rawMap)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	settingsVal, d := types.ListValueFrom(ctx,
		types.ObjectType{AttrTypes: scopeOnlyBranchPolicySettingsAttrTypes()},
		[]scopeOnlyBranchPolicySettingsModel{{Scope: scopeList}})
	diags.Append(d...)
	model.Settings = settingsVal
	return diags
}

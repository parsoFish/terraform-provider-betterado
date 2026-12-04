package workitemtrackingprocess

// resource_system_control_convert.go — expand (model -> API) and flatten
// (API -> model) for betterado_workitemtrackingprocess_system_control.

import (
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// systemControlExpand builds the PATCH body from the planned model. Optional
// attributes are sent only when configured (or already known).
func systemControlExpand(model *systemControlResourceModel) *workitemtrackingprocess.Control {
	control := workitemtrackingprocess.Control{
		Visible: converter.Bool(model.Visible.ValueBool()),
	}
	if !model.Label.IsNull() && !model.Label.IsUnknown() {
		control.Label = converter.String(model.Label.ValueString())
	}
	if !model.Metadata.IsNull() && !model.Metadata.IsUnknown() {
		control.Metadata = converter.String(model.Metadata.ValueString())
	}
	if !model.Watermark.IsNull() && !model.Watermark.IsUnknown() {
		control.Watermark = converter.String(model.Watermark.ValueString())
	}
	return &control
}

// systemControlFlattenInto copies an API control onto the model. Attributes the
// API leaves out keep their prior known value; an attribute that would stay
// unknown after apply is settled to null.
func systemControlFlattenInto(model *systemControlResourceModel, c *workitemtrackingprocess.Control) error {
	if c.Label != nil {
		model.Label = types.StringValue(*c.Label)
	}
	if c.Visible != nil {
		model.Visible = types.BoolValue(*c.Visible)
	}
	if c.ControlType != nil {
		model.ControlType = types.StringValue(*c.ControlType)
	}
	if c.ReadOnly != nil {
		model.ReadOnly = types.BoolValue(*c.ReadOnly)
	}
	if c.Metadata != nil {
		model.Metadata = types.StringValue(*c.Metadata)
	}
	if c.Watermark != nil {
		model.Watermark = types.StringValue(*c.Watermark)
	}
	if c.Order != nil {
		model.Order = types.Int64Value(int64(*c.Order))
	}
	if c.Height != nil {
		model.Height = types.Int64Value(int64(*c.Height))
	}
	if c.Inherited != nil {
		model.Inherited = types.BoolValue(*c.Inherited)
	}
	if c.Overridden != nil {
		model.Overridden = types.BoolValue(*c.Overridden)
	}
	if c.IsContribution != nil {
		model.IsContribution = types.BoolValue(*c.IsContribution)
	}

	contribution, err := systemControlFlattenContribution(c.Contribution)
	if err != nil {
		return err
	}
	model.Contribution = contribution

	systemControlSettleUnknowns(model)
	return nil
}

func systemControlFlattenContribution(c *workitemtrackingprocess.WitContribution) (types.List, error) {
	if c == nil {
		return types.ListValueMust(controlContributionObjectType, []attr.Value{}), nil
	}

	inputs := map[string]attr.Value{}
	if c.Inputs != nil {
		for k, v := range *c.Inputs {
			if sv, ok := v.(string); ok {
				inputs[k] = types.StringValue(sv)
				continue
			}
			encoded, err := json.Marshal(v)
			if err != nil {
				return types.ListNull(controlContributionObjectType), fmt.Errorf("encoding contribution input %q: %w", k, err)
			}
			inputs[k] = types.StringValue(string(encoded))
		}
	}
	inputsMap, diags := types.MapValue(types.StringType, inputs)
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution inputs: %v", diags)
	}

	obj, diags := types.ObjectValue(controlContributionAttrTypes, map[string]attr.Value{
		"contribution_id":           types.StringValue(converter.ToString(c.ContributionId, "")),
		"height":                    types.Int64Value(int64(converter.ToInt(c.Height, 0))),
		"inputs":                    inputsMap,
		"show_on_deleted_work_item": types.BoolValue(converter.ToBool(c.ShowOnDeletedWorkItem, false)),
	})
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution object: %v", diags)
	}
	return types.ListValueMust(controlContributionObjectType, []attr.Value{obj}), nil
}

// systemControlSettleUnknowns turns any still-unknown computed attribute into
// null, so state never carries an unknown after apply.
func systemControlSettleUnknowns(model *systemControlResourceModel) {
	if model.Label.IsUnknown() {
		model.Label = types.StringNull()
	}
	if model.ControlType.IsUnknown() {
		model.ControlType = types.StringNull()
	}
	if model.ReadOnly.IsUnknown() {
		model.ReadOnly = types.BoolNull()
	}
	if model.Metadata.IsUnknown() {
		model.Metadata = types.StringNull()
	}
	if model.Watermark.IsUnknown() {
		model.Watermark = types.StringNull()
	}
	if model.Order.IsUnknown() {
		model.Order = types.Int64Null()
	}
	if model.Height.IsUnknown() {
		model.Height = types.Int64Null()
	}
	if model.Inherited.IsUnknown() {
		model.Inherited = types.BoolNull()
	}
	if model.Overridden.IsUnknown() {
		model.Overridden = types.BoolNull()
	}
	if model.IsContribution.IsUnknown() {
		model.IsContribution = types.BoolNull()
	}
}

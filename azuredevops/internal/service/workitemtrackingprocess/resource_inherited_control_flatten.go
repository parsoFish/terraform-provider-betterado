package workitemtrackingprocess

// resource_inherited_control_flatten.go — expand/flatten for
// betterado_workitemtrackingprocess_inherited_control.

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// expandInheritedControl builds the PATCH body from the configured values.
// Null and unknown attributes are left out, so the service keeps its own value.
//
// Only label and visible are sent. Live check (2026-12-04): a PATCH of an
// inherited control with readOnly, order, metadata and watermark returns 200
// and echoes them, but the layout read still shows no readOnly, metadata or
// watermark and order 0, so the service does not persist them for an inherited
// control; a resource attribute for them could never be read back.
func expandInheritedControl(model inheritedControlResourceModel) *workitemtrackingprocess.Control {
	control := workitemtrackingprocess.Control{}

	if !model.Visible.IsNull() && !model.Visible.IsUnknown() {
		control.Visible = converter.Bool(model.Visible.ValueBool())
	}
	if !model.Label.IsNull() && !model.Label.IsUnknown() {
		control.Label = converter.String(model.Label.ValueString())
	}
	return &control
}

// flattenInheritedControl sets every service-derived attribute of the model
// from a control. An attribute the service did not return becomes null, never
// left unknown.
func flattenInheritedControl(model *inheritedControlResourceModel, control *workitemtrackingprocess.Control) error {
	model.Label = inheritedControlString(control.Label)
	model.Visible = inheritedControlBool(control.Visible)
	model.ControlType = inheritedControlString(control.ControlType)
	model.Inherited = inheritedControlBool(control.Inherited)
	model.Overridden = inheritedControlBool(control.Overridden)
	model.IsContribution = inheritedControlBool(control.IsContribution)
	model.Height = inheritedControlInt(control.Height)

	contribution, err := flattenInheritedControlContribution(control.Contribution)
	if err != nil {
		return err
	}
	model.Contribution = contribution
	return nil
}

func inheritedControlString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func inheritedControlBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

func inheritedControlInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func flattenInheritedControlContribution(contrib *workitemtrackingprocess.WitContribution) (types.List, error) {
	if contrib == nil {
		return types.ListValueMust(controlContributionObjectType, []attr.Value{}), nil
	}

	inputs := map[string]attr.Value{}
	if contrib.Inputs != nil {
		for k, v := range *contrib.Inputs {
			if sv, ok := v.(string); ok {
				inputs[k] = types.StringValue(sv)
			}
		}
	}
	inputsMap, diags := types.MapValue(types.StringType, inputs)
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution inputs: %v", diags)
	}

	obj, diags := types.ObjectValue(controlContributionAttrTypes, map[string]attr.Value{
		"contribution_id":           inheritedControlString(contrib.ContributionId),
		"height":                    inheritedControlInt(contrib.Height),
		"inputs":                    inputsMap,
		"show_on_deleted_work_item": inheritedControlBool(contrib.ShowOnDeletedWorkItem),
	})
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution object: %v", diags)
	}
	return types.ListValueMust(controlContributionObjectType, []attr.Value{obj}), nil
}

// inheritedControlReflects reports whether got carries every value the plan
// asked for: an eventually consistent read that still shows the old values is
// not yet the write.
func inheritedControlReflects(want, got inheritedControlResourceModel) bool {
	known := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }
	if known(want.Label) && !want.Label.Equal(got.Label) {
		return false
	}
	if known(want.Visible) && !want.Visible.Equal(got.Visible) {
		return false
	}
	return true
}

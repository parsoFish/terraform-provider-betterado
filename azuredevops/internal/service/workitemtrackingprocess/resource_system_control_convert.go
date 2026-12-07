package workitemtrackingprocess

// resource_system_control_convert.go — expand (model -> API) and flatten
// (API -> model) for betterado_workitemtrackingprocess_system_control.

import (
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
func systemControlFlattenInto(model *systemControlResourceModel, c *workitemtrackingprocess.Control) {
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
	if c.IsContribution != nil {
		model.IsContribution = types.BoolValue(*c.IsContribution)
	}

	systemControlSettleUnknowns(model)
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
	if model.IsContribution.IsUnknown() {
		model.IsContribution = types.BoolNull()
	}
}

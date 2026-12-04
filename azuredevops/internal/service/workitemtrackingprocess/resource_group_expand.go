package workitemtrackingprocess

// resource_group_expand.go — write-side helpers for
// betterado_workitemtrackingprocess_group: state/plan model -> API request.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// expandGroupWrite builds the API group for a create or update from the plan,
// without its controls (controls are written only on create).
func expandGroupWrite(ctx context.Context, model groupResourceModel) (workitemtrackingprocess.Group, diag.Diagnostics) {
	var diags diag.Diagnostics

	group := workitemtrackingprocess.Group{
		Label:   converter.String(model.Label.ValueString()),
		Visible: converter.Bool(model.Visible.ValueBool()),
	}
	if !model.Order.IsNull() && !model.Order.IsUnknown() {
		order := int(model.Order.ValueInt64())
		group.Order = &order
	}
	if !model.IsContribution.IsNull() && !model.IsContribution.IsUnknown() {
		group.IsContribution = converter.Bool(model.IsContribution.ValueBool())
	}
	if !model.Height.IsNull() && !model.Height.IsUnknown() && model.Height.ValueInt64() != 0 {
		height := int(model.Height.ValueInt64())
		group.Height = &height
	}
	if !model.Contribution.IsNull() && !model.Contribution.IsUnknown() {
		var contribModels []groupContributionModel
		diags.Append(model.Contribution.ElementsAs(ctx, &contribModels, false)...)
		if diags.HasError() {
			return group, diags
		}
		if len(contribModels) > 0 {
			group.Contribution = expandGroupContribution(contribModels[0])
		}
	}
	return group, diags
}

// expandGroupControls builds the API controls of an inline control list.
// It returns nil when the list is null, unknown or empty.
func expandGroupControls(ctx context.Context, controls types.List) (*[]workitemtrackingprocess.Control, diag.Diagnostics) {
	var diags diag.Diagnostics
	if controls.IsNull() || controls.IsUnknown() {
		return nil, diags
	}
	var controlModels []groupControlModel
	diags.Append(controls.ElementsAs(ctx, &controlModels, false)...)
	if diags.HasError() || len(controlModels) == 0 {
		return nil, diags
	}

	out := make([]workitemtrackingprocess.Control, len(controlModels))
	for i, cm := range controlModels {
		c := workitemtrackingprocess.Control{
			Id:       converter.String(cm.ID.ValueString()),
			Visible:  converter.Bool(cm.Visible.ValueBool()),
			ReadOnly: converter.Bool(cm.ReadOnly.ValueBool()),
			Order:    converter.Int(i),
		}
		if !cm.Label.IsNull() && !cm.Label.IsUnknown() {
			c.Label = converter.String(cm.Label.ValueString())
		}
		if !cm.Metadata.IsNull() && !cm.Metadata.IsUnknown() {
			c.Metadata = converter.String(cm.Metadata.ValueString())
		}
		if !cm.Watermark.IsNull() && !cm.Watermark.IsUnknown() {
			c.Watermark = converter.String(cm.Watermark.ValueString())
		}
		if !cm.Height.IsNull() && !cm.Height.IsUnknown() && cm.Height.ValueInt64() != 0 {
			c.Height = converter.Int(int(cm.Height.ValueInt64()))
		}
		c.IsContribution = converter.Bool(cm.IsContribution.ValueBool())
		if !cm.Contribution.IsNull() && !cm.Contribution.IsUnknown() {
			var contribModels []groupContributionModel
			diags.Append(cm.Contribution.ElementsAs(ctx, &contribModels, false)...)
			if diags.HasError() {
				return nil, diags
			}
			if len(contribModels) > 0 {
				c.Contribution = expandGroupContribution(contribModels[0])
			}
		}
		out[i] = c
	}
	return &out, diags
}

func expandGroupContribution(m groupContributionModel) *workitemtrackingprocess.WitContribution {
	contrib := &workitemtrackingprocess.WitContribution{}

	if !m.ContributionID.IsNull() && !m.ContributionID.IsUnknown() {
		contrib.ContributionId = converter.String(m.ContributionID.ValueString())
	}
	if !m.Height.IsNull() && !m.Height.IsUnknown() && m.Height.ValueInt64() != 0 {
		h := int(m.Height.ValueInt64())
		contrib.Height = &h
	}
	if !m.ShowOnDeletedWorkItem.IsNull() && !m.ShowOnDeletedWorkItem.IsUnknown() {
		contrib.ShowOnDeletedWorkItem = converter.Bool(m.ShowOnDeletedWorkItem.ValueBool())
	}
	if !m.Inputs.IsNull() && !m.Inputs.IsUnknown() {
		inputMap := map[string]interface{}{}
		for k, v := range m.Inputs.Elements() {
			if sv, ok := v.(types.String); ok {
				inputMap[k] = sv.ValueString()
			}
		}
		if len(inputMap) > 0 {
			contrib.Inputs = &inputMap
		}
	}

	return contrib
}

package workitemtrackingprocess

// resource_control_convert.go — expand (model to API) and flatten (API to model)
// for betterado_workitemtrackingprocess_control.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// controlDefaultVisible and controlDefaultReadOnly are what the service means by
// an absent visible / readOnly property.
const (
	controlDefaultVisible  = true
	controlDefaultReadOnly = false
)

// expandControl builds the API control from the planned model. The control id is
// not set: Create sets it, Update addresses the control by route.
func expandControl(ctx context.Context, m controlResourceModel) (*workitemtrackingprocess.Control, diag.Diagnostics) {
	var diags diag.Diagnostics
	control := &workitemtrackingprocess.Control{
		Visible:        converter.Bool(m.Visible.ValueBool()),
		ReadOnly:       converter.Bool(m.ReadOnly.ValueBool()),
		IsContribution: converter.Bool(m.IsContribution.ValueBool()),
	}
	if !m.Label.IsNull() && !m.Label.IsUnknown() {
		control.Label = converter.String(m.Label.ValueString())
	}
	if !m.Order.IsNull() && !m.Order.IsUnknown() {
		order := int(m.Order.ValueInt64())
		control.Order = &order
	}
	if !m.Metadata.IsNull() && !m.Metadata.IsUnknown() {
		control.Metadata = converter.String(m.Metadata.ValueString())
	}
	if !m.Watermark.IsNull() && !m.Watermark.IsUnknown() {
		control.Watermark = converter.String(m.Watermark.ValueString())
	}
	// A zero height is the server's "not set"; only a positive height is sent.
	if !m.Height.IsNull() && !m.Height.IsUnknown() && m.Height.ValueInt64() > 0 {
		height := int(m.Height.ValueInt64())
		control.Height = &height
	}
	if !m.Contribution.IsNull() && !m.Contribution.IsUnknown() {
		var contribModels []controlContributionModel
		diags.Append(m.Contribution.ElementsAs(ctx, &contribModels, false)...)
		if diags.HasError() {
			return nil, diags
		}
		if len(contribModels) > 0 {
			control.Contribution = expandControlContribution(contribModels[0])
		}
	}
	return control, diags
}

func expandControlContribution(m controlContributionModel) *workitemtrackingprocess.WitContribution {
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

// controlInputString renders one contribution input value as the string the
// `inputs` map holds: a string stays as it is, a number or boolean takes its
// plain text form and an object or array its JSON text. Nothing is dropped.
func controlInputString(v interface{}) (string, error) {
	switch val := v.(type) {
	case nil:
		return "", nil
	case string:
		return val, nil
	case bool:
		return strconv.FormatBool(val), nil
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64), nil
	case json.Number:
		return val.String(), nil
	default:
		raw, err := json.Marshal(val)
		if err != nil {
			return "", fmt.Errorf("rendering contribution input of type %T: %w", v, err)
		}
		return string(raw), nil
	}
}

// flattenControlContribution maps the API contribution to the model list.
func flattenControlContribution(contrib *workitemtrackingprocess.WitContribution) (types.List, error) {
	if contrib == nil {
		return types.ListValueMust(controlContributionObjectType, []attr.Value{}), nil
	}
	inputAttrs := map[string]attr.Value{}
	if contrib.Inputs != nil {
		keys := make([]string, 0, len(*contrib.Inputs))
		for k := range *contrib.Inputs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			s, err := controlInputString((*contrib.Inputs)[k])
			if err != nil {
				return types.ListNull(controlContributionObjectType), fmt.Errorf("contribution input %q: %w", k, err)
			}
			inputAttrs[k] = types.StringValue(s)
		}
	}
	inputsMap, diags := types.MapValue(types.StringType, inputAttrs)
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution inputs: %s", diags.Errors()[0].Detail())
	}
	obj, diags := types.ObjectValue(controlContributionAttrTypes, map[string]attr.Value{
		"contribution_id":           types.StringValue(converter.ToString(contrib.ContributionId, "")),
		"height":                    types.Int64Value(int64(converter.ToInt(contrib.Height, 0))),
		"inputs":                    inputsMap,
		"show_on_deleted_work_item": types.BoolValue(converter.ToBool(contrib.ShowOnDeletedWorkItem, false)),
	})
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution object: %s", diags.Errors()[0].Detail())
	}
	return types.ListValueMust(controlContributionObjectType, []attr.Value{obj}), nil
}

// flattenControl writes an API control into the model. Every computed
// attribute ends up known: a property the service omits becomes its zero
// value, never an unknown left over from the plan.
func flattenControl(model *controlResourceModel, c *workitemtrackingprocess.Control) error {
	model.Label = types.StringValue(converter.ToString(c.Label, ""))
	model.Metadata = types.StringValue(converter.ToString(c.Metadata, ""))
	model.Watermark = types.StringValue(converter.ToString(c.Watermark, ""))
	model.ControlType = types.StringValue(converter.ToString(c.ControlType, ""))
	model.Visible = types.BoolValue(converter.ToBool(c.Visible, controlDefaultVisible))
	model.ReadOnly = types.BoolValue(converter.ToBool(c.ReadOnly, controlDefaultReadOnly))
	model.Inherited = types.BoolValue(converter.ToBool(c.Inherited, false))
	model.Overridden = types.BoolValue(converter.ToBool(c.Overridden, false))
	model.IsContribution = types.BoolValue(converter.ToBool(c.IsContribution, false))
	model.Height = types.Int64Value(int64(converter.ToInt(c.Height, 0)))
	if c.Order != nil {
		model.Order = types.Int64Value(int64(*c.Order))
	} else {
		model.Order = types.Int64Value(0)
	}

	contribution, err := flattenControlContribution(c.Contribution)
	if err != nil {
		return err
	}
	model.Contribution = contribution
	return nil
}

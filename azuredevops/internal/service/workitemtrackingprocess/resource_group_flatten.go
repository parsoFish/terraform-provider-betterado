package workitemtrackingprocess

// resource_group_flatten.go — read-side helpers for
// betterado_workitemtrackingprocess_group: layout lookup and API -> state mapping.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// errGroupNotFound means the group (or the process / work item type holding it)
// no longer exists. It is the only read error that removes the resource from state.
var errGroupNotFound = errors.New("group not found")

// readGroupIntoModel reads the group's work item type layout and flattens the
// group with model.ID into model. A missing group (or a 404 for the process or
// work item type) is reported as errGroupNotFound; every other failure is returned
// as is.
func (r *groupResource) readGroupIntoModel(ctx context.Context, model *groupResourceModel) error {
	processID, uuidErr := validate.ParseUUIDPtr("process_id", model.ProcessID.ValueString())
	if uuidErr != nil {
		return uuidErr
	}
	witRefName := model.WorkItemTypeID.ValueString()
	groupID := model.ID.ValueString()

	workItemType, err := r.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return fmt.Errorf("work item type %q: %w", witRefName, errGroupNotFound)
		}
		return fmt.Errorf("getting work item type %q: %w", witRefName, err)
	}
	if workItemType == nil {
		return fmt.Errorf("work item type %q: %w", witRefName, errGroupNotFound)
	}

	foundGroup := findGroupById(workItemType.Layout, groupID)
	if foundGroup == nil {
		return fmt.Errorf("group %q: %w", groupID, errGroupNotFound)
	}

	return flattenGroupIntoModel(*foundGroup, model)
}

// flattenGroupIntoModel maps an API group onto model.
func flattenGroupIntoModel(group workitemtrackingprocess.Group, model *groupResourceModel) error {
	if group.Label != nil {
		model.Label = types.StringValue(*group.Label)
	}
	if group.Visible != nil {
		model.Visible = types.BoolValue(*group.Visible)
	}
	if group.Order != nil {
		model.Order = types.Int64Value(int64(*group.Order))
	}
	model.Height = types.Int64Value(int64(converter.ToInt(group.Height, 0)))
	model.IsContribution = types.BoolValue(converter.ToBool(group.IsContribution, false))
	model.Inherited = types.BoolValue(converter.ToBool(group.Inherited, false))
	model.Overridden = types.BoolValue(converter.ToBool(group.Overridden, false))

	if group.Contribution != nil {
		contribList, err := flattenGroupContribution(group.Contribution)
		if err != nil {
			return fmt.Errorf("flattening group contribution: %w", err)
		}
		model.Contribution = contribList
	} else {
		model.Contribution = types.ListNull(groupContributionObjectType)
	}

	if group.Controls != nil && len(*group.Controls) > 0 {
		groupControls := slices.Clone(*group.Controls)
		slices.SortStableFunc(groupControls, func(a, b workitemtrackingprocess.Control) int {
			return cmp.Compare(converter.ToInt(a.Order, math.MaxInt), converter.ToInt(b.Order, math.MaxInt))
		})

		controlObjs := make([]attr.Value, len(groupControls))
		for i, c := range groupControls {
			controlObj, err := flattenGroupControl(c)
			if err != nil {
				return fmt.Errorf("flattening control: %w", err)
			}
			controlObjs[i] = controlObj
		}

		controlsList, diags := types.ListValue(groupControlObjectType, controlObjs)
		if diags.HasError() {
			return fmt.Errorf("building controls list: %v", diags)
		}
		model.Controls = controlsList
	} else {
		model.Controls = types.ListValueMust(groupControlObjectType, []attr.Value{})
	}

	return nil
}

// groupContributionInputString renders a contribution input value as a string.
// Strings pass through; any other JSON value (number, bool, object, array) is
// rendered as its JSON text, so it round-trips instead of being dropped.
func groupContributionInputString(v interface{}) (string, error) {
	if s, ok := v.(string); ok {
		return s, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encoding contribution input value: %w", err)
	}
	return string(b), nil
}

// flattenGroupContribution maps an API contribution onto a one-element contribution list.
func flattenGroupContribution(contrib *workitemtrackingprocess.WitContribution) (types.List, error) {
	inputAttrs := map[string]attr.Value{}
	if contrib.Inputs != nil {
		for k, v := range *contrib.Inputs {
			s, err := groupContributionInputString(v)
			if err != nil {
				return types.ListNull(groupContributionObjectType), fmt.Errorf("input %q: %w", k, err)
			}
			inputAttrs[k] = types.StringValue(s)
		}
	}
	// No inputs reads back as null, matching an omitted `inputs` in configuration.
	inputsMap := types.MapNull(types.StringType)
	if len(inputAttrs) > 0 {
		m, diags := types.MapValue(types.StringType, inputAttrs)
		if diags.HasError() {
			return types.ListNull(groupContributionObjectType), fmt.Errorf("building contribution inputs: %v", diags)
		}
		inputsMap = m
	}

	contribAttrs := map[string]attr.Value{
		"contribution_id":           types.StringValue(converter.ToString(contrib.ContributionId, "")),
		"height":                    types.Int64Value(int64(converter.ToInt(contrib.Height, 0))),
		"inputs":                    inputsMap,
		"show_on_deleted_work_item": types.BoolValue(converter.ToBool(contrib.ShowOnDeletedWorkItem, false)),
	}
	contribObj, diags := types.ObjectValue(groupContributionAttrTypes, contribAttrs)
	if diags.HasError() {
		return types.ListNull(groupContributionObjectType), fmt.Errorf("building contribution object: %v", diags)
	}
	return types.ListValueMust(groupContributionObjectType, []attr.Value{contribObj}), nil
}

func flattenGroupControl(c workitemtrackingprocess.Control) (attr.Value, error) {
	// No contribution reads back as null, matching an omitted `contribution` in configuration.
	contribList := types.ListNull(groupContributionObjectType)
	if c.Contribution != nil {
		l, err := flattenGroupContribution(c.Contribution)
		if err != nil {
			return nil, err
		}
		contribList = l
	}

	controlAttrs := map[string]attr.Value{
		"id":              types.StringValue(converter.ToString(c.Id, "")),
		"label":           types.StringValue(converter.ToString(c.Label, "")),
		"control_type":    types.StringValue(converter.ToString(c.ControlType, "")),
		"visible":         types.BoolValue(converter.ToBool(c.Visible, true)),
		"read_only":       types.BoolValue(converter.ToBool(c.ReadOnly, false)),
		"order":           types.Int64Value(int64(converter.ToInt(c.Order, 0))),
		"metadata":        types.StringValue(converter.ToString(c.Metadata, "")),
		"watermark":       types.StringValue(converter.ToString(c.Watermark, "")),
		"inherited":       types.BoolValue(converter.ToBool(c.Inherited, false)),
		"overridden":      types.BoolValue(converter.ToBool(c.Overridden, false)),
		"is_contribution": types.BoolValue(converter.ToBool(c.IsContribution, false)),
		"contribution":    contribList,
	}

	obj, diags := types.ObjectValue(groupControlAttrTypes, controlAttrs)
	if diags.HasError() {
		return nil, fmt.Errorf("building control object: %v", diags)
	}
	return obj, nil
}

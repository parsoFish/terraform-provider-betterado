package workitemtrackingprocess

// resource_page_helpers_framework.go — request building, reading and state
// flattening for betterado_workitemtrackingprocess_page.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// errPageNotFound means the page (or its work item type) no longer exists.
var errPageNotFound = errors.New("page not found")

var (
	// pageSettleTimeout bounds the wait for a written page to show in the layout; the
	// zero values are the retry package's defaults.
	pageSettleTimeout = 2 * time.Minute
	// pageSettleInterval is the pause between those reads.
	pageSettleInterval time.Duration
)

var pageGroupObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":              types.StringType,
	"label":           types.StringType,
	"order":           types.Int64Type,
	"visible":         types.BoolType,
	"height":          types.Int64Type,
	"inherited":       types.BoolType,
	"overridden":      types.BoolType,
	"is_contribution": types.BoolType,
}}

// sectionObjectType is the object type for the sections list elements.
var sectionObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":         types.StringType,
	"overridden": types.BoolType,
	"groups":     types.ListType{ElemType: pageGroupObjectType},
}}

// pageFromModel builds the write payload. A create always sends pageType custom.
func pageFromModel(ctx context.Context, model pageResourceModel, create bool) (workitemtrackingprocess.Page, diag.Diagnostics) {
	var diags diag.Diagnostics
	page := workitemtrackingprocess.Page{
		Label:   converter.String(model.Label.ValueString()),
		Visible: converter.Bool(model.Visible.ValueBool()),
	}
	if create {
		page.PageType = &workitemtrackingprocess.PageTypeValues.Custom
	}
	if !model.Order.IsNull() && !model.Order.IsUnknown() {
		order := int(model.Order.ValueInt64())
		page.Order = &order
	}
	if !model.IsContribution.IsNull() && !model.IsContribution.IsUnknown() {
		page.IsContribution = converter.Bool(model.IsContribution.ValueBool())
	}
	if !model.Contribution.IsNull() && !model.Contribution.IsUnknown() {
		var contribs []controlContributionModel
		diags.Append(model.Contribution.ElementsAs(ctx, &contribs, false)...)
		if len(contribs) > 0 {
			page.Contribution = expandControlContribution(contribs[0])
		}
	}
	return page, diags
}

// pageStateAfterWrite returns the state for a page the service just wrote. The
// write's own response is trusted when it carries the whole page (the service
// leaves order and sections out of some responses); otherwise the layout is
// polled until the page shows in it with the values that were written, because
// a read straight after a write can serve the layout as it was.
func (r *pageResource) pageStateAfterWrite(ctx context.Context, want pageResourceModel, written *workitemtrackingprocess.Page) (pageResourceModel, error) {
	if written != nil && written.Id != nil && written.Order != nil && written.Sections != nil {
		return flattenPageIntoModel(want, written)
	}

	var last string
	state, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("page %s to reach the written state", want.ID.ValueString()),
		Timeout:   pageSettleTimeout,
		Interval:  pageSettleInterval,
		Retryable: func(err error) bool { return errors.Is(err, errPageNotFound) },
	}, func(ctx context.Context) (pageResourceModel, bool, error) {
		state, err := r.readPage(ctx, want)
		switch {
		case err == nil && pageReflectsWrite(want, state):
			return state, true, nil
		case err == nil:
			last = fmt.Sprintf("page %s still shows its previous values", want.ID.ValueString())
		case errors.Is(err, errPageNotFound):
			last = fmt.Sprintf("page %s is not in the work item type layout yet", want.ID.ValueString())
		}
		return state, false, err
	})
	if err != nil {
		if retry.IsTimeout(err) {
			return pageResourceModel{}, fmt.Errorf("page %s did not reach the written state: %w (last: %s)", want.ID.ValueString(), err, last)
		}
		return pageResourceModel{}, err
	}
	return state, nil
}

// pageReflectsWrite reports whether the page read back carries every value the
// write set: the planned label and visibility, the order when one was planned,
// and the contribution flag.
func pageReflectsWrite(want, got pageResourceModel) bool {
	if !got.Label.Equal(want.Label) || !got.Visible.Equal(want.Visible) {
		return false
	}
	if !want.Order.IsNull() && !want.Order.IsUnknown() && !got.Order.Equal(want.Order) {
		return false
	}
	if !want.IsContribution.IsNull() && !want.IsContribution.IsUnknown() && !got.IsContribution.Equal(want.IsContribution) {
		return false
	}
	return true
}

// readPage fetches the work item type layout and returns the model for the page.
// It returns errPageNotFound only when the page or its work item type is gone;
// every other failure is returned as is.
func (r *pageResource) readPage(ctx context.Context, model pageResourceModel) (pageResourceModel, error) {
	processID, uuidErr := validate.ParseUUIDPtr("process_id", model.ProcessID.ValueString())
	if uuidErr != nil {
		return pageResourceModel{}, uuidErr
	}
	witRefName := model.WorkItemTypeID.ValueString()

	workItemType, err := r.client.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
		ProcessId:  processID,
		WitRefName: &witRefName,
		Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
	})
	if err != nil {
		if witNotFound(err) {
			return pageResourceModel{}, errPageNotFound
		}
		return pageResourceModel{}, fmt.Errorf("getting work item type %q: %w", witRefName, err)
	}
	if workItemType == nil {
		return pageResourceModel{}, errPageNotFound
	}

	page := findPageByIDFramework(workItemType.Layout, model.ID.ValueString())
	if page == nil {
		return pageResourceModel{}, errPageNotFound
	}
	return flattenPageIntoModel(model, page)
}

// flattenPageIntoModel returns a copy of model carrying the page's values.
func flattenPageIntoModel(model pageResourceModel, page *workitemtrackingprocess.Page) (pageResourceModel, error) {
	out := model
	if page.Id != nil {
		out.ID = types.StringValue(*page.Id)
	}
	if page.Label != nil {
		out.Label = types.StringValue(*page.Label)
	}
	if page.Order != nil {
		out.Order = types.Int64Value(int64(*page.Order))
	}
	out.Visible = types.BoolValue(converter.ToBool(page.Visible, true))
	out.PageType = types.StringValue(pageTypeString(page.PageType))
	out.Locked = types.BoolValue(converter.ToBool(page.Locked, false))
	out.Inherited = types.BoolValue(converter.ToBool(page.Inherited, false))
	out.Overridden = types.BoolValue(converter.ToBool(page.Overridden, false))
	out.IsContribution = types.BoolValue(converter.ToBool(page.IsContribution, false))

	contribution, err := flattenPageContribution(page.Contribution)
	if err != nil {
		return pageResourceModel{}, err
	}
	out.Contribution = contribution

	sections, err := flattenPageSections(page.Sections)
	if err != nil {
		return pageResourceModel{}, err
	}
	out.Sections = sections
	return out, nil
}

func pageTypeString(t *workitemtrackingprocess.PageType) string {
	if t == nil {
		return string(workitemtrackingprocess.PageTypeValues.Custom)
	}
	return string(*t)
}

func flattenPageContribution(contrib *workitemtrackingprocess.WitContribution) (types.List, error) {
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
			v := (*contrib.Inputs)[k]
			if sv, ok := v.(string); ok {
				inputAttrs[k] = types.StringValue(sv)
			} else if v != nil {
				inputAttrs[k] = types.StringValue(fmt.Sprint(v))
			}
		}
	}
	inputsMap, diags := types.MapValue(types.StringType, inputAttrs)
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution inputs: %s", diags)
	}
	obj, diags := types.ObjectValue(controlContributionAttrTypes, map[string]attr.Value{
		"contribution_id":           types.StringValue(converter.ToString(contrib.ContributionId, "")),
		"height":                    types.Int64Value(int64(converter.ToInt(contrib.Height, 0))),
		"inputs":                    inputsMap,
		"show_on_deleted_work_item": types.BoolValue(converter.ToBool(contrib.ShowOnDeletedWorkItem, false)),
	})
	if diags.HasError() {
		return types.ListNull(controlContributionObjectType), fmt.Errorf("building contribution object: %s", diags)
	}
	return types.ListValueMust(controlContributionObjectType, []attr.Value{obj}), nil
}

func flattenPageSections(sections *[]workitemtrackingprocess.Section) (types.List, error) {
	elems := []attr.Value{}
	if sections != nil {
		for _, s := range *sections {
			groups, err := flattenPageGroups(s.Groups)
			if err != nil {
				return types.ListNull(sectionObjectType), err
			}
			obj, diags := types.ObjectValue(sectionObjectType.AttrTypes, map[string]attr.Value{
				"id":         types.StringValue(converter.ToString(s.Id, "")),
				"overridden": types.BoolValue(converter.ToBool(s.Overridden, false)),
				"groups":     groups,
			})
			if diags.HasError() {
				return types.ListNull(sectionObjectType), fmt.Errorf("building sections object: %s", diags)
			}
			elems = append(elems, obj)
		}
	}
	list, diags := types.ListValue(sectionObjectType, elems)
	if diags.HasError() {
		return types.ListNull(sectionObjectType), fmt.Errorf("building sections list: %s", diags)
	}
	return list, nil
}

func flattenPageGroups(groups *[]workitemtrackingprocess.Group) (types.List, error) {
	elems := []attr.Value{}
	if groups != nil {
		for _, g := range *groups {
			obj, diags := types.ObjectValue(pageGroupObjectType.AttrTypes, map[string]attr.Value{
				"id":              types.StringValue(converter.ToString(g.Id, "")),
				"label":           types.StringValue(converter.ToString(g.Label, "")),
				"order":           types.Int64Value(int64(converter.ToInt(g.Order, 0))),
				"visible":         types.BoolValue(converter.ToBool(g.Visible, true)),
				"height":          types.Int64Value(int64(converter.ToInt(g.Height, 0))),
				"inherited":       types.BoolValue(converter.ToBool(g.Inherited, false)),
				"overridden":      types.BoolValue(converter.ToBool(g.Overridden, false)),
				"is_contribution": types.BoolValue(converter.ToBool(g.IsContribution, false)),
			})
			if diags.HasError() {
				return types.ListNull(pageGroupObjectType), fmt.Errorf("building group object: %s", diags)
			}
			elems = append(elems, obj)
		}
	}
	list, diags := types.ListValue(pageGroupObjectType, elems)
	if diags.HasError() {
		return types.ListNull(pageGroupObjectType), fmt.Errorf("building groups list: %s", diags)
	}
	return list, nil
}

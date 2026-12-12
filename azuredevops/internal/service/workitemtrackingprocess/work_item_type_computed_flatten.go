package workitemtrackingprocess

// work_item_type_computed_flatten.go — fetches a process work item type with every expansion and
// flattens behaviors, states and the form layout into the computed attributes described by
// work_item_type_computed_schema.go.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// witProcessWorkItemTypeNotFoundKey is the type key the service returns when the work item type
// does not exist in an existing process. It comes with HTTP 500 and the message "VS1640142: Work
// item type not found or you do not have permission in the process" (read live with a GET of a
// type that does not exist), which utils.ResponseWasNotFound does not recognise: that message
// cannot tell a missing type from a missing permission, so only the type key says "gone".
const witProcessWorkItemTypeNotFoundKey = "ProcessWorkItemTypeNotFoundException"

// witNotFound reports whether err means the work item type (or its process) no longer exists.
func witNotFound(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, witProcessWorkItemTypeNotFoundKey)
}

// witFetchAll reads the work item type once per expansion the API offers (it accepts one expand
// value per request) and returns the layout response with states and behaviors merged in. The
// returned error is the SDK error unwrapped, so callers can test it with witNotFound.
func witFetchAll(ctx context.Context, c *client.AggregatedClient, processID *uuid.UUID, referenceName string) (*workitemtrackingprocess.ProcessWorkItemType, error) {
	get := func(expand workitemtrackingprocess.GetWorkItemTypeExpand) (*workitemtrackingprocess.ProcessWorkItemType, error) {
		return c.WorkItemTrackingProcessClient.GetProcessWorkItemType(ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
			ProcessId:  processID,
			WitRefName: &referenceName,
			Expand:     &expand,
		})
	}

	wit, err := get(workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout)
	if err != nil {
		return nil, err
	}
	if wit == nil {
		return nil, fmt.Errorf("empty response for work item type %s", referenceName)
	}
	withStates, err := get(workitemtrackingprocess.GetWorkItemTypeExpandValues.States)
	if err != nil {
		return nil, err
	}
	withBehaviors, err := get(workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors)
	if err != nil {
		return nil, err
	}

	merged := *wit
	if withStates != nil {
		merged.States = withStates.States
	}
	if withBehaviors != nil {
		merged.Behaviors = withBehaviors.Behaviors
	}
	return &merged, nil
}

// ── Value builder ─────────────────────────────────────────────────────────────

// witBuilder builds attr values and collects the diagnostics, so the flatten code reads straight
// through and the caller checks once.
type witBuilder struct{ diags diag.Diagnostics }

func (b *witBuilder) object(objType types.ObjectType, attrs map[string]attr.Value) types.Object {
	obj, d := types.ObjectValue(objType.AttrTypes, attrs)
	b.diags.Append(d...)
	if d.HasError() {
		return types.ObjectNull(objType.AttrTypes)
	}
	return obj
}

func (b *witBuilder) list(elemType types.ObjectType, elems []attr.Value) types.List {
	list, d := types.ListValue(elemType, elems)
	b.diags.Append(d...)
	if d.HasError() {
		return types.ListNull(elemType)
	}
	return list
}

func witOptString(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

func witOptBool(p *bool) types.Bool {
	if p == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*p)
}

func witOptInt(p *int) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*p))
}

// ── Contribution / controls / groups / sections / pages ──────────────────────

var (
	witContributionType = witObjectType(witContributionFields)
	witControlType      = witObjectType(witControlFields)
	witGroupType        = witObjectType(witGroupFields)
	witSectionType      = witObjectType(witSectionFields)
	witPageType         = witObjectType(witPageFields)
	witExtensionType    = witObjectType(witExtensionFields)
	witBehaviorType     = witObjectType(witBehaviorsField.fields)
	witStateType        = witObjectType(witStatesField.fields)
	witResourceLayout   = witResourceLayoutField.attrType().(types.ObjectType)
	witDataSourceLayout = witDataSourceLayoutField.attrType().(types.ObjectType)
)

func (b *witBuilder) contribution(c *workitemtrackingprocess.WitContribution) types.Object {
	if c == nil {
		return types.ObjectNull(witContributionType.AttrTypes)
	}
	inputs := types.StringNull()
	if c.Inputs != nil {
		raw, err := json.Marshal(*c.Inputs)
		if err != nil {
			b.diags.AddError("Flatten error", fmt.Sprintf("encoding contribution inputs: %s", err))
		} else {
			inputs = types.StringValue(string(raw))
		}
	}
	return b.object(witContributionType, map[string]attr.Value{
		"contribution_id":           witOptString(c.ContributionId),
		"height":                    witOptInt(c.Height),
		"show_on_deleted_work_item": witOptBool(c.ShowOnDeletedWorkItem),
		"inputs_json":               inputs,
	})
}

func (b *witBuilder) controls(controls *[]workitemtrackingprocess.Control) types.List {
	elems := []attr.Value{}
	if controls != nil {
		for _, c := range *controls {
			elems = append(elems, b.object(witControlType, map[string]attr.Value{
				"id":              types.StringValue(witStrVal(c.Id)),
				"label":           witOptString(c.Label),
				"order":           witOptInt(c.Order),
				"visible":         witOptBool(c.Visible),
				"inherited":       witOptBool(c.Inherited),
				"overridden":      witOptBool(c.Overridden),
				"is_contribution": witOptBool(c.IsContribution),
				"contribution":    b.contribution(c.Contribution),
				"control_type":    witOptString(c.ControlType),
				"read_only":       witOptBool(c.ReadOnly),
				"metadata":        witOptString(c.Metadata),
				"watermark":       witOptString(c.Watermark),
				"height":          witOptInt(c.Height),
			}))
		}
	}
	return b.list(witControlType, elems)
}

func (b *witBuilder) groups(groups *[]workitemtrackingprocess.Group) types.List {
	elems := []attr.Value{}
	if groups != nil {
		for _, g := range *groups {
			elems = append(elems, b.object(witGroupType, map[string]attr.Value{
				"id":              types.StringValue(witStrVal(g.Id)),
				"label":           witOptString(g.Label),
				"order":           witOptInt(g.Order),
				"visible":         witOptBool(g.Visible),
				"inherited":       witOptBool(g.Inherited),
				"overridden":      witOptBool(g.Overridden),
				"is_contribution": witOptBool(g.IsContribution),
				"contribution":    b.contribution(g.Contribution),
				"height":          witOptInt(g.Height),
				"controls":        b.controls(g.Controls),
			}))
		}
	}
	return b.list(witGroupType, elems)
}

func (b *witBuilder) sections(sections *[]workitemtrackingprocess.Section) types.List {
	elems := []attr.Value{}
	if sections != nil {
		for _, s := range *sections {
			elems = append(elems, b.object(witSectionType, map[string]attr.Value{
				"id":         types.StringValue(witStrVal(s.Id)),
				"overridden": witOptBool(s.Overridden),
				"groups":     b.groups(s.Groups),
			}))
		}
	}
	return b.list(witSectionType, elems)
}

func (b *witBuilder) pages(pages *[]workitemtrackingprocess.Page) types.List {
	elems := []attr.Value{}
	if pages != nil {
		for _, p := range *pages {
			pageType := ""
			if p.PageType != nil {
				pageType = string(*p.PageType)
			}
			elems = append(elems, b.object(witPageType, map[string]attr.Value{
				"id":              types.StringValue(witStrVal(p.Id)),
				"page_type":       types.StringValue(pageType),
				"label":           witOptString(p.Label),
				"order":           witOptInt(p.Order),
				"visible":         witOptBool(p.Visible),
				"inherited":       witOptBool(p.Inherited),
				"overridden":      witOptBool(p.Overridden),
				"is_contribution": witOptBool(p.IsContribution),
				"contribution":    b.contribution(p.Contribution),
				"locked":          witOptBool(p.Locked),
				"sections":        b.sections(p.Sections),
			}))
		}
	}
	return b.list(witPageType, elems)
}

func (b *witBuilder) extensions(exts *[]workitemtrackingprocess.Extension) types.List {
	elems := []attr.Value{}
	if exts != nil {
		for _, e := range *exts {
			elems = append(elems, b.object(witExtensionType, map[string]attr.Value{
				"id": types.StringValue(witStrVal(e.Id)),
			}))
		}
	}
	return b.list(witExtensionType, elems)
}

// layoutExtras is the layout object of the resource: what its top-level pages attribute omits.
func (b *witBuilder) layoutExtras(layout *workitemtrackingprocess.FormLayout) types.Object {
	if layout == nil {
		layout = &workitemtrackingprocess.FormLayout{}
	}
	return b.object(witResourceLayout, map[string]attr.Value{
		"system_controls": b.controls(layout.SystemControls),
		"extensions":      b.extensions(layout.Extensions),
	})
}

// layoutFull is the layout object of the data source: pages, system controls and extensions.
func (b *witBuilder) layoutFull(layout *workitemtrackingprocess.FormLayout) types.Object {
	if layout == nil {
		layout = &workitemtrackingprocess.FormLayout{}
	}
	return b.object(witDataSourceLayout, map[string]attr.Value{
		"pages":           b.pages(layout.Pages),
		"system_controls": b.controls(layout.SystemControls),
		"extensions":      b.extensions(layout.Extensions),
	})
}

func (b *witBuilder) behaviors(behaviors *[]workitemtrackingprocess.WorkItemTypeBehavior) types.List {
	elems := []attr.Value{}
	if behaviors != nil {
		for _, wb := range *behaviors {
			var id, behaviorURL *string
			if wb.Behavior != nil {
				id, behaviorURL = wb.Behavior.Id, wb.Behavior.Url
			}
			elems = append(elems, b.object(witBehaviorType, map[string]attr.Value{
				"behavior_id":       witOptString(id),
				"behavior_url":      witOptString(behaviorURL),
				"is_default":        witOptBool(wb.IsDefault),
				"is_legacy_default": witOptBool(wb.IsLegacyDefault),
				"url":               witOptString(wb.Url),
			}))
		}
	}
	return b.list(witBehaviorType, elems)
}

func (b *witBuilder) states(states *[]workitemtrackingprocess.WorkItemStateResultModel) types.List {
	elems := []attr.Value{}
	if states != nil {
		for _, s := range *states {
			id := types.StringNull()
			if s.Id != nil {
				id = types.StringValue(s.Id.String())
			}
			customization := types.StringNull()
			if s.CustomizationType != nil {
				customization = types.StringValue(string(*s.CustomizationType))
			}
			elems = append(elems, b.object(witStateType, map[string]attr.Value{
				"id":             id,
				"name":           witOptString(s.Name),
				"color":          witOptString(s.Color),
				"state_category": witOptString(s.StateCategory),
				"order":          witOptInt(s.Order),
				// The service omits hidden for a visible state.
				"hidden":             types.BoolValue(s.Hidden != nil && *s.Hidden),
				"customization_type": customization,
				"url":                witOptString(s.Url),
			}))
		}
	}
	return b.list(witStateType, elems)
}

func witCustomization(c *workitemtrackingprocess.CustomizationType) types.String {
	if c == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*c))
}

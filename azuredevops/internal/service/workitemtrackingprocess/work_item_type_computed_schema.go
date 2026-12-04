package workitemtrackingprocess

// work_item_type_computed_schema.go — one description of the computed attributes the work item
// type resource and data source expose (customization aside): behaviors, states and the form
// layout. The resource schema, the data source schema and the attr.Type trees the flatten code
// builds values against are all derived from these specs, so they cannot drift apart.

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type witKind int

const (
	witString witKind = iota
	witBool
	witInt
	witObject
	witList // list of objects described by fields
)

type witField struct {
	name   string
	desc   string
	kind   witKind
	fields []witField
}

func (f witField) attrType() attr.Type {
	switch f.kind {
	case witString:
		return types.StringType
	case witBool:
		return types.BoolType
	case witInt:
		return types.Int64Type
	case witObject:
		return witObjectType(f.fields)
	case witList:
		return types.ListType{ElemType: witObjectType(f.fields)}
	}
	return nil
}

func witObjectType(fields []witField) types.ObjectType {
	attrTypes := make(map[string]attr.Type, len(fields))
	for _, f := range fields {
		attrTypes[f.name] = f.attrType()
	}
	return types.ObjectType{AttrTypes: attrTypes}
}

func witResourceAttributes(fields []witField) map[string]rschema.Attribute {
	out := make(map[string]rschema.Attribute, len(fields))
	for _, f := range fields {
		out[f.name] = f.resourceAttribute()
	}
	return out
}

func (f witField) resourceAttribute() rschema.Attribute {
	switch f.kind {
	case witString:
		return rschema.StringAttribute{Computed: true, Description: f.desc}
	case witBool:
		return rschema.BoolAttribute{Computed: true, Description: f.desc}
	case witInt:
		return rschema.Int64Attribute{Computed: true, Description: f.desc}
	case witObject:
		return rschema.SingleNestedAttribute{Computed: true, Description: f.desc, Attributes: witResourceAttributes(f.fields)}
	case witList:
		return rschema.ListNestedAttribute{
			Computed:     true,
			Description:  f.desc,
			NestedObject: rschema.NestedAttributeObject{Attributes: witResourceAttributes(f.fields)},
		}
	}
	return nil
}

func witDataSourceAttributes(fields []witField) map[string]dschema.Attribute {
	out := make(map[string]dschema.Attribute, len(fields))
	for _, f := range fields {
		out[f.name] = f.dataSourceAttribute()
	}
	return out
}

func (f witField) dataSourceAttribute() dschema.Attribute {
	switch f.kind {
	case witString:
		return dschema.StringAttribute{Computed: true, Description: f.desc}
	case witBool:
		return dschema.BoolAttribute{Computed: true, Description: f.desc}
	case witInt:
		return dschema.Int64Attribute{Computed: true, Description: f.desc}
	case witObject:
		return dschema.SingleNestedAttribute{Computed: true, Description: f.desc, Attributes: witDataSourceAttributes(f.fields)}
	case witList:
		return dschema.ListNestedAttribute{
			Computed:     true,
			Description:  f.desc,
			NestedObject: dschema.NestedAttributeObject{Attributes: witDataSourceAttributes(f.fields)},
		}
	}
	return nil
}

// ── Specs ─────────────────────────────────────────────────────────────────────

var witContributionFields = []witField{
	{name: "contribution_id", desc: "The id of the contribution.", kind: witString},
	{name: "height", desc: "The height of the contribution.", kind: witInt},
	{name: "show_on_deleted_work_item", desc: "Whether the contribution is shown on a deleted work item.", kind: witBool},
	{name: "inputs_json", desc: "The contribution inputs, JSON encoded.", kind: witString},
}

// layoutNodeFlags are the fields every layout node (page, group, control) shares.
func witLayoutNodeFlags() []witField {
	return []witField{
		{name: "label", desc: "The label of the node.", kind: witString},
		{name: "order", desc: "The order in which the node appears in its parent.", kind: witInt},
		{name: "visible", desc: "Whether the node is visible.", kind: witBool},
		{name: "inherited", desc: "Whether the node is inherited from a parent layout.", kind: witBool},
		{name: "overridden", desc: "Whether the node is overridden by a child layout.", kind: witBool},
		{name: "is_contribution", desc: "Whether the node is a contribution.", kind: witBool},
		{name: "contribution", desc: "The contribution of the node.", kind: witObject, fields: witContributionFields},
	}
}

func witConcat(parts ...[]witField) []witField {
	var out []witField
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var witControlFields = witConcat(
	[]witField{{name: "id", desc: "The ID of the control.", kind: witString}},
	witLayoutNodeFlags(),
	[]witField{
		{name: "control_type", desc: "The type of the control.", kind: witString},
		{name: "read_only", desc: "Whether the control is read only.", kind: witBool},
		{name: "metadata", desc: "The inner text of the control.", kind: witString},
		{name: "watermark", desc: "The watermark text of the control.", kind: witString},
		{name: "height", desc: "The height of the control, for html controls.", kind: witInt},
	},
)

var witGroupFields = witConcat(
	[]witField{{name: "id", desc: "The ID of the group.", kind: witString}},
	witLayoutNodeFlags(),
	[]witField{
		{name: "height", desc: "The height of the contribution.", kind: witInt},
		{name: "controls", desc: "List of controls in the group.", kind: witList, fields: witControlFields},
	},
)

var witSectionFields = []witField{
	{name: "id", desc: "The ID of the section.", kind: witString},
	{name: "overridden", desc: "Whether the section is overridden by a child layout.", kind: witBool},
	{name: "groups", desc: "List of groups in the section.", kind: witList, fields: witGroupFields},
}

var witPageFields = witConcat(
	[]witField{
		{name: "id", desc: "The ID of the page.", kind: witString},
		{name: "page_type", desc: "The type of the page.", kind: witString},
	},
	witLayoutNodeFlags(),
	[]witField{
		{name: "locked", desc: "Whether user operations on the page and its contents are blocked.", kind: witBool},
		{name: "sections", desc: "List of sections in the page.", kind: witList, fields: witSectionFields},
	},
)

var witExtensionFields = []witField{
	{name: "id", desc: "The ID of the extension.", kind: witString},
}

var witSystemControlsField = witField{
	name: "system_controls", desc: "The header (system) controls of the layout, such as Title and State.",
	kind: witList, fields: witControlFields,
}

var witExtensionsField = witField{
	name: "extensions", desc: "The extensions installed on the form layout.",
	kind: witList, fields: witExtensionFields,
}

var witPagesField = witField{
	name: "pages", desc: "List of pages for the work item type.",
	kind: witList, fields: witPageFields,
}

// Resource: the pages stay a top-level attribute, so the layout object carries what pages does not.
var witResourceLayoutField = witField{
	name: "layout", desc: "The form layout of the work item type, beyond its pages.",
	kind: witObject, fields: []witField{witSystemControlsField, witExtensionsField},
}

// Data source: the complete form layout, pages included.
var witDataSourceLayoutField = witField{
	name: "layout", desc: "The form layout of the work item type.",
	kind: witObject, fields: []witField{witPagesField, witSystemControlsField, witExtensionsField},
}

var witBehaviorsField = witField{
	name: "behaviors", desc: "The backlog behaviors the work item type is associated with.",
	kind: witList,
	fields: []witField{
		{name: "behavior_id", desc: "The ID of the behavior.", kind: witString},
		{name: "behavior_url", desc: "The URL of the behavior.", kind: witString},
		{name: "is_default", desc: "Whether the work item type is the default work item type of the behavior.", kind: witBool},
		{name: "is_legacy_default", desc: "Whether the work item type is the default work item type of the parent behavior.", kind: witBool},
		{name: "url", desc: "The URL of the work item type behavior.", kind: witString},
	},
}

var witStatesField = witField{
	name: "states", desc: "The states of the work item type.",
	kind: witList,
	fields: []witField{
		{name: "id", desc: "The ID of the state.", kind: witString},
		{name: "name", desc: "The name of the state.", kind: witString},
		{name: "color", desc: "The color of the state.", kind: witString},
		{name: "state_category", desc: "The state category.", kind: witString},
		{name: "order", desc: "The order of the state.", kind: witInt},
		{name: "hidden", desc: "Whether the state is hidden.", kind: witBool},
		{name: "customization_type", desc: "The customization type of the state (system, inherited or custom).", kind: witString},
		{name: "url", desc: "The URL of the state.", kind: witString},
	},
}

package work

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// deliveryPlanTagColorSetting is the one style a tag rule carries. The service
// keeps no other key of a tag rule's settings, and no filter or clauses: a tag
// rule written with them reads back without.
const deliveryPlanTagColorSetting = "background-color"

// deliveryPlanTagRuleModel is one entry of tag_style_settings: how a tag is coloured.
type deliveryPlanTagRuleModel struct {
	Name      types.String `tfsdk:"name"`
	IsEnabled types.Bool   `tfsdk:"is_enabled"`
	Settings  types.Map    `tfsdk:"settings"`
}

var (
	deliveryPlanTagRuleAttrTypes = map[string]attr.Type{
		"name":       types.StringType,
		"is_enabled": types.BoolType,
		"settings":   types.MapType{ElemType: types.StringType},
	}
	deliveryPlanTagRuleObjectType = types.ObjectType{AttrTypes: deliveryPlanTagRuleAttrTypes}
)

// deliveryPlanTagStyleSettingsAttribute is tag_style_settings: the tag colours.
func deliveryPlanTagStyleSettingsAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional: true,
		Computed: true,
		Description: "The tag style rules of the plan (how tags are coloured), in order. An empty list removes them. " +
			"Unlike a card style rule, a tag rule has no filter or clauses: the service keeps neither.",
		PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:    true,
					Description: "The name of the rule: the tag it colours.",
					Validators:  []validator.String{deliveryPlanNonBlankValidator()},
				},
				"is_enabled": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Default:     booldefault.StaticBool(true),
					Description: "Whether the rule is applied. Defaults to `true`.",
				},
				"settings": schema.MapAttribute{
					Required:    true,
					ElementType: types.StringType,
					Description: "The style the rule applies. The service refuses a rule without one and keeps one key only, `" + deliveryPlanTagColorSetting + "`, for example `#ff0000`.",
					Validators: []validator.Map{
						mapvalidator.SizeAtLeast(1),
						mapvalidator.KeysAre(stringvalidator.OneOf(deliveryPlanTagColorSetting)),
						mapvalidator.ValueStringsAre(deliveryPlanNonBlankValidator()),
					},
				},
			},
		},
	}
}

// deliveryPlanExpandTagRules turns the planned tag_style_settings into the API
// list. It returns nil when the list carries no value.
func deliveryPlanExpandTagRules(ctx context.Context, list types.List) (*[]deliveryPlanStyleRule, diag.Diagnostics) {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return nil, diags
	}
	var elems []deliveryPlanTagRuleModel
	diags.Append(list.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]deliveryPlanStyleRule, 0, len(elems))
	for _, e := range elems {
		enabled := deliveryPlanFlexBool(true)
		if !e.IsEnabled.IsNull() && !e.IsEnabled.IsUnknown() {
			enabled = deliveryPlanFlexBool(e.IsEnabled.ValueBool())
		}
		settings := map[string]string{}
		if !e.Settings.IsNull() && !e.Settings.IsUnknown() {
			diags.Append(e.Settings.ElementsAs(ctx, &settings, false)...)
		}
		out = append(out, deliveryPlanStyleRule{
			Name:      deliveryPlanStringPtr(e.Name),
			IsEnabled: &enabled,
			Settings:  &settings,
		})
	}
	return &out, diags
}

// deliveryPlanFlattenTagRules turns API tag rules into a list; none is an empty
// list, never null.
func deliveryPlanFlattenTagRules(ctx context.Context, rules *[]deliveryPlanStyleRule) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make([]deliveryPlanTagRuleModel, 0)
	if rules != nil {
		for _, r := range *rules {
			e := deliveryPlanTagRuleModel{Name: deliveryPlanString(r.Name), IsEnabled: types.BoolNull(), Settings: types.MapNull(types.StringType)}
			if r.IsEnabled != nil {
				e.IsEnabled = types.BoolValue(bool(*r.IsEnabled))
			}
			if r.Settings != nil {
				var d diag.Diagnostics
				e.Settings, d = types.MapValueFrom(ctx, types.StringType, *r.Settings)
				diags.Append(d...)
			}
			elems = append(elems, e)
		}
	}
	if diags.HasError() {
		return types.ListNull(deliveryPlanTagRuleObjectType), diags
	}
	list, d := types.ListValueFrom(ctx, deliveryPlanTagRuleObjectType, elems)
	diags.Append(d...)
	return list, diags
}

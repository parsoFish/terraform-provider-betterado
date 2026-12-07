package work

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// deliveryPlanEmptyClausesDefault is the default of a style rule's clauses: none.
type deliveryPlanEmptyClausesDefault struct{}

func (deliveryPlanEmptyClausesDefault) Description(context.Context) string {
	return "no clauses"
}

func (d deliveryPlanEmptyClausesDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (deliveryPlanEmptyClausesDefault) DefaultList(_ context.Context, _ defaults.ListRequest, resp *defaults.ListResponse) {
	resp.PlanValue = types.ListValueMust(deliveryPlanClauseObjectType, []attr.Value{})
}

// deliveryPlanIdentityAttribute is created_by or modified_by: the identity
// the service names, read-only. created_by never changes, so its plan keeps the
// known value; modified_by changes with every update.
func deliveryPlanIdentityAttribute(description, role string) schema.SingleNestedAttribute {
	attribute := schema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the " + role + "."},
			"id":           schema.StringAttribute{Computed: true, Description: "The ID of the " + role + "."},
		},
	}
	if role == "creator" {
		attribute.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	}
	return attribute
}

// deliveryPlanClauseAttributes are the attributes of one filter clause, of
// criteria or of a style rule.
func deliveryPlanClauseAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"field_name": schema.StringAttribute{
			Required:    true,
			Description: "The reference name of the field compared, for example `System.Tags`.",
			Validators:  []validator.String{deliveryPlanNonBlankValidator()},
		},
		"index": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Description: "The position of the clause. Defaults to the position in the list.",
		},
		"logical_operator": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(""),
			Description: "How the clause joins the one before it: `AND` or `OR`. Empty (the default) for the first clause.",
		},
		"operator": schema.StringAttribute{
			Required:    true,
			Description: "The comparison operator, for example `=`.",
			Validators:  []validator.String{deliveryPlanNonBlankValidator()},
		},
		"value": schema.StringAttribute{
			Required:    true,
			Description: "The value compared against.",
		},
	}
}

// deliveryPlanCriteriaAttribute is criteria: the field filter of the plan.
func deliveryPlanCriteriaAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   "The field criteria that select the work items the plan shows, in order. An empty list removes them.",
		PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		NestedObject:  schema.NestedAttributeObject{Attributes: deliveryPlanClauseAttributes()},
	}
}

// deliveryPlanMarkersAttribute is markers: dated labels on the timeline.
func deliveryPlanMarkersAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   "The markers shown on the timeline, in order. An empty list removes them.",
		PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"color": schema.StringAttribute{
					Required:    true,
					Description: "The color of the marker, for example `#ff0000`.",
					Validators:  []validator.String{deliveryPlanNonBlankValidator()},
				},
				"date": schema.StringAttribute{
					Required:    true,
					Description: "Where the marker sits on the timeline, as an RFC 3339 timestamp, for example `2030-01-31T00:00:00Z`.",
					Validators:  []validator.String{deliveryPlanRFC3339Validator()},
				},
				"label": schema.StringAttribute{
					Required:    true,
					Description: "The label of the marker.",
					Validators:  []validator.String{deliveryPlanNonBlankValidator()},
				},
			},
		},
	}
}

// deliveryPlanStyleSettingsAttribute is style_settings: the card style rules.
func deliveryPlanStyleSettingsAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   "The card style rules of the plan, in order. An empty list removes them.",
		PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:    true,
					Description: "The name of the rule.",
					Validators:  []validator.String{deliveryPlanNonBlankValidator()},
				},
				"is_enabled": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Default:     booldefault.StaticBool(true),
					Description: "Whether the rule is applied. Defaults to `true`.",
				},
				"filter": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Default:     stringdefault.StaticString(""),
					Description: "The filter that selects the cards the rule applies to, for example `[System.Tags] Contains 'urgent'`. The service does not check it against `clauses`. Empty (the default) matches every card.",
				},
				"clauses": schema.ListNestedAttribute{
					Optional:     true,
					Computed:     true,
					Default:      deliveryPlanEmptyClausesDefault{},
					Description:  "The comparisons the rule matches on, in order. The service does not derive them from `filter`: write both. Empty by default.",
					NestedObject: schema.NestedAttributeObject{Attributes: deliveryPlanClauseAttributes()},
				},
				"settings": schema.MapAttribute{
					Optional:    true,
					ElementType: types.StringType,
					Description: "The style the rule applies, for example `background-color` and `title-color`.",
				},
			},
		},
	}
}

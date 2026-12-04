package notification

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// notificationEventTypeScopesAttribute is a computed list of scope names.
func notificationEventTypeScopesAttribute(desc string) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
}

// notificationEventTypeComputedString is a computed string attribute.
func notificationEventTypeComputedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

// notificationEventTypeAttributes returns the attribute set of the data source.
func notificationEventTypeAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"event_type": schema.StringAttribute{
			Required:    true,
			Description: "The ID of the event type to look up, e.g. `ms.vss-work.workitem-changed-event`.",
		},
		"id":    notificationEventTypeComputedString("The unique identifier of the event type."),
		"name":  notificationEventTypeComputedString("The display name of the event type."),
		"color": notificationEventTypeComputedString("The colour representing the event type, e.g. `#009CCC`."),
		"icon":  notificationEventTypeComputedString("The icon representing the event type: a URL or a CSS class."),
		"custom_subscriptions_allowed": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether custom subscriptions may be created for this event type.",
		},
		"has_initiator": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether events of this type carry an initiator.",
		},
		"supported_scopes": notificationEventTypeScopesAttribute("The scopes this event type supports."),
		"category": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The category the event type is grouped under.",
			Attributes: map[string]schema.Attribute{
				"id":   notificationEventTypeComputedString("The unique identifier of the category."),
				"name": notificationEventTypeComputedString("The friendly name of the category."),
			},
		},
		"roles": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The roles of the event, used for role based subscriptions.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":   notificationEventTypeComputedString("The role id used by the event."),
				"name": notificationEventTypeComputedString("The role name shown in the UI."),
				"supports_groups": schema.BoolAttribute{
					Computed:    true,
					Description: "Whether the role may be a group rather than only an individual user.",
				},
			}},
		},
		"event_publisher": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The publisher of the event type.",
			Attributes: map[string]schema.Attribute{
				"id": notificationEventTypeComputedString("The unique identifier of the publisher."),
				"subscription_management_info": schema.SingleNestedAttribute{
					Computed:    true,
					Description: "Where subscriptions to this publisher are managed.",
					Attributes: map[string]schema.Attribute{
						"service_instance_type": notificationEventTypeComputedString("The service instance type GUID."),
						"url":                   notificationEventTypeComputedString("The subscription management URL."),
					},
				},
			},
		},
		"fields": schema.MapNestedAttribute{
			Computed:     true,
			Description:  "The fields subscription filters may use, keyed by field key. The service may return none.",
			NestedObject: schema.NestedAttributeObject{Attributes: notificationEventTypeFieldAttributes()},
		},
	}
}

func notificationEventTypeFieldAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":               notificationEventTypeComputedString("The unique identifier of the field."),
		"name":             notificationEventTypeComputedString("The name of the field."),
		"path":             notificationEventTypeComputedString("The JSON path or XPath to the field in the event object."),
		"supported_scopes": notificationEventTypeScopesAttribute("The scopes the field supports; the event type scopes apply when empty."),
		"field_type": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The data type of the field.",
			Attributes: map[string]schema.Attribute{
				"id":                      notificationEventTypeComputedString("The unique identifier of the field type."),
				"subscription_field_type": notificationEventTypeComputedString("The subscription field type, e.g. `string`, `integer`, `dateTime`."),
				"operators": schema.ListNestedAttribute{
					Computed:    true,
					Description: "The operators the field type supports.",
					NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
						"id":           notificationEventTypeComputedString("The operator id."),
						"display_name": notificationEventTypeComputedString("The display name of the operator."),
					}},
				},
				"operator_constraints": schema.ListNestedAttribute{
					Computed:    true,
					Description: "The scopes in which each operator is supported.",
					NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
						"operator":         notificationEventTypeComputedString("The operator the constraint applies to."),
						"supported_scopes": notificationEventTypeScopesAttribute("The scopes in which the operator is supported."),
					}},
				},
				"value": schema.SingleNestedAttribute{
					Computed:    true,
					Description: "How the values of the field are defined.",
					Attributes: map[string]schema.Attribute{
						"end_point":       notificationEventTypeComputedString("The REST endpoint the values come from."),
						"result_template": notificationEventTypeComputedString("The result template."),
						"data_source": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The static values of the field.",
							NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
								"value":         notificationEventTypeComputedString("The value to store."),
								"display_value": notificationEventTypeComputedString("The text shown for the value."),
								"data": schema.MapAttribute{
									Computed:    true,
									ElementType: types.StringType,
									Description: "Other data about the value; non-string entries are JSON encoded.",
								},
							}},
						},
					},
				},
			},
		},
	}
}

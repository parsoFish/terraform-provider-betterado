package notification

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// notificationSubscriptionTemplatesString is a computed string attribute.
func notificationSubscriptionTemplatesComputedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

// notificationSubscriptionTemplatesStrings is a computed list of strings.
func notificationSubscriptionTemplatesComputedStrings(desc string) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
}

// notificationSubscriptionTemplatesAttributes returns the attribute set of the data source.
func notificationSubscriptionTemplatesAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": notificationSubscriptionTemplatesComputedString("A fixed identifier for the data source; the service has one set of templates per organisation."),
		"templates": schema.ListNestedAttribute{
			Computed:     true,
			Description:  "The subscription templates the service defines, ordered by template id.",
			NestedObject: schema.NestedAttributeObject{Attributes: notificationSubscriptionTemplateAttributes()},
		},
	}
}

// notificationSubscriptionTemplateAttributes returns the attributes of one template.
func notificationSubscriptionTemplateAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":          notificationSubscriptionTemplatesComputedString("The unique identifier of the template, e.g. `ms.vss-build.build-fails-subscription-template`."),
		"description": notificationSubscriptionTemplatesComputedString("The description of the template, e.g. `A build fails`."),
		"type":        notificationSubscriptionTemplatesComputedString("Who the template is for: `user`, `team`, `both` or `none`."),
		"filter": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The filter a subscription created from the template carries.",
			Attributes: map[string]schema.Attribute{
				"type":       notificationSubscriptionTemplatesComputedString("The filter type, e.g. `Expression`."),
				"event_type": notificationSubscriptionTemplatesComputedString("The event type the filter matches, e.g. `ms.vss-build.build-completed-event`."),
				"criteria":   notificationSubscriptionTemplatesComputedString("The expression criteria as a JSON string (clauses, groups, maxGroupLevel), in the form the `filter_criteria` attribute of `betterado_notification_subscription` accepts. Null when the template has none."),
			},
		},
		"notification_event_information": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The event type the template subscribes to.",
			Attributes:  notificationSubscriptionTemplateEventAttributes(),
		},
	}
}

// notificationSubscriptionTemplateEventAttributes returns the attributes of the event type a template embeds.
func notificationSubscriptionTemplateEventAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":    notificationSubscriptionTemplatesComputedString("The unique identifier of the event type."),
		"name":  notificationSubscriptionTemplatesComputedString("The display name of the event type."),
		"color": notificationSubscriptionTemplatesComputedString("The colour representing the event type, e.g. `#009CCC`."),
		"icon":  notificationSubscriptionTemplatesComputedString("The icon representing the event type: a URL or a CSS class."),
		"custom_subscriptions_allowed": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether custom subscriptions may be created for this event type.",
		},
		"has_initiator": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether events of this type carry an initiator.",
		},
		"supported_scopes": notificationSubscriptionTemplatesComputedStrings("The scopes this event type supports."),
		"category": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The category the event type is grouped under.",
			Attributes: map[string]schema.Attribute{
				"id":   notificationSubscriptionTemplatesComputedString("The unique identifier of the category."),
				"name": notificationSubscriptionTemplatesComputedString("The friendly name of the category."),
			},
		},
		"roles": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The roles of the event, used for role based subscriptions.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":   notificationSubscriptionTemplatesComputedString("The role id used by the event."),
				"name": notificationSubscriptionTemplatesComputedString("The role name shown in the UI."),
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
				"id": notificationSubscriptionTemplatesComputedString("The unique identifier of the publisher."),
				"subscription_management_info": schema.SingleNestedAttribute{
					Computed:    true,
					Description: "Where subscriptions to this publisher are managed.",
					Attributes: map[string]schema.Attribute{
						"service_instance_type": notificationSubscriptionTemplatesComputedString("The service instance type GUID."),
						"url":                   notificationSubscriptionTemplatesComputedString("The subscription management URL."),
					},
				},
			},
		},
		"fields": schema.MapNestedAttribute{
			Computed:     true,
			Description:  "The fields subscription filters may use, keyed by field key. The service may return none.",
			NestedObject: schema.NestedAttributeObject{Attributes: notificationSubscriptionTemplateFieldAttributes()},
		},
	}
}

// notificationSubscriptionTemplateFieldAttributes returns the attributes of one event field.
func notificationSubscriptionTemplateFieldAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":               notificationSubscriptionTemplatesComputedString("The unique identifier of the field."),
		"name":             notificationSubscriptionTemplatesComputedString("The name of the field."),
		"path":             notificationSubscriptionTemplatesComputedString("The JSON path or XPath to the field in the event object."),
		"supported_scopes": notificationSubscriptionTemplatesComputedStrings("The scopes the field supports; the event type scopes apply when empty."),
		"field_type": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The data type of the field.",
			Attributes: map[string]schema.Attribute{
				"id":                      notificationSubscriptionTemplatesComputedString("The unique identifier of the field type."),
				"subscription_field_type": notificationSubscriptionTemplatesComputedString("The subscription field type, e.g. `string`, `integer`, `dateTime`."),
				"operators": schema.ListNestedAttribute{
					Computed:    true,
					Description: "The operators the field type supports.",
					NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
						"id":           notificationSubscriptionTemplatesComputedString("The operator id."),
						"display_name": notificationSubscriptionTemplatesComputedString("The display name of the operator."),
					}},
				},
				"operator_constraints": schema.ListNestedAttribute{
					Computed:    true,
					Description: "The scopes in which each operator is supported.",
					NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
						"operator":         notificationSubscriptionTemplatesComputedString("The operator the constraint applies to."),
						"supported_scopes": notificationSubscriptionTemplatesComputedStrings("The scopes in which the operator is supported."),
					}},
				},
				"value": schema.SingleNestedAttribute{
					Computed:    true,
					Description: "How the values of the field are defined.",
					Attributes: map[string]schema.Attribute{
						"end_point":       notificationSubscriptionTemplatesComputedString("The REST endpoint the values come from."),
						"result_template": notificationSubscriptionTemplatesComputedString("The result template."),
						"data_source": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The static values of the field.",
							NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
								"value":         notificationSubscriptionTemplatesComputedString("The value to store."),
								"display_value": notificationSubscriptionTemplatesComputedString("The text shown for the value."),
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

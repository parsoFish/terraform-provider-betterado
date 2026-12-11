package notification

import (
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// notificationSubscriptionTemplatesCriteriaDefaultOperator is the operator the service fills in
// when a clause carries none.
const notificationSubscriptionTemplatesCriteriaDefaultOperator = "="

// notificationSubscriptionTemplatesModel is the Terraform state model of the
// betterado_notification_subscription_templates data source. Collections are never null (empty
// when the service returns none); single nested objects are null when the service omits them.
type notificationSubscriptionTemplatesModel struct {
	ID        types.String                            `tfsdk:"id"`
	Templates []notificationSubscriptionTemplateModel `tfsdk:"templates"`
}

type notificationSubscriptionTemplateModel struct {
	ID                           types.String                                 `tfsdk:"id"`
	Description                  types.String                                 `tfsdk:"description"`
	Type                         types.String                                 `tfsdk:"type"`
	Filter                       *notificationSubscriptionTemplateFilterModel `tfsdk:"filter"`
	NotificationEventInformation *notificationSubscriptionTemplateEventModel  `tfsdk:"notification_event_information"`
}

type notificationSubscriptionTemplateFilterModel struct {
	Type      types.String `tfsdk:"type"`
	EventType types.String `tfsdk:"event_type"`
	Criteria  types.String `tfsdk:"criteria"`
}

type notificationSubscriptionTemplateEventModel struct {
	ID                         types.String                                    `tfsdk:"id"`
	Name                       types.String                                    `tfsdk:"name"`
	Color                      types.String                                    `tfsdk:"color"`
	Icon                       types.String                                    `tfsdk:"icon"`
	CustomSubscriptionsAllowed types.Bool                                      `tfsdk:"custom_subscriptions_allowed"`
	HasInitiator               types.Bool                                      `tfsdk:"has_initiator"`
	SupportedScopes            []types.String                                  `tfsdk:"supported_scopes"`
	Category                   *notificationSubscriptionTemplateCategoryModel  `tfsdk:"category"`
	Roles                      []notificationSubscriptionTemplateRoleModel     `tfsdk:"roles"`
	EventPublisher             *notificationSubscriptionTemplatePublisherModel `tfsdk:"event_publisher"`
	Fields                     map[string]notificationEventTypeFieldModel      `tfsdk:"fields"`
}

type notificationSubscriptionTemplateCategoryModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

type notificationSubscriptionTemplateRoleModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	SupportsGroups types.Bool   `tfsdk:"supports_groups"`
}

type notificationSubscriptionTemplatePublisherModel struct {
	ID                         types.String                                     `tfsdk:"id"`
	SubscriptionManagementInfo *notificationSubscriptionTemplateManagementModel `tfsdk:"subscription_management_info"`
}

type notificationSubscriptionTemplateManagementModel struct {
	ServiceInstanceType types.String `tfsdk:"service_instance_type"`
	URL                 types.String `tfsdk:"url"`
}

// flattenNotificationSubscriptionTemplate maps one API template to its state model.
func flattenNotificationSubscriptionTemplate(t notificationapi.NotificationSubscriptionTemplate) (notificationSubscriptionTemplateModel, error) {
	out := notificationSubscriptionTemplateModel{
		ID:          notificationSubscriptionTemplatesString(t.Id),
		Description: notificationSubscriptionTemplatesString(t.Description),
		Type:        types.StringNull(),
	}
	if t.Type != nil {
		out.Type = types.StringValue(string(*t.Type))
	}
	if t.Filter != nil {
		out.Filter = &notificationSubscriptionTemplateFilterModel{
			Type:      notificationSubscriptionTemplatesString(t.Filter.Type),
			EventType: notificationSubscriptionTemplatesString(t.Filter.EventType),
			Criteria:  types.StringNull(),
		}
		if t.Filter.Criteria != nil {
			raw, err := notificationSubscriptionTemplatesCriteriaJSON(t.Filter.Criteria)
			if err != nil {
				return out, fmt.Errorf("template %q: %w", notificationSubscriptionTemplatesStringOrEmpty(t.Id), err)
			}
			out.Filter.Criteria = types.StringValue(raw)
		}
	}
	if t.NotificationEventInformation != nil {
		out.NotificationEventInformation = flattenNotificationSubscriptionTemplateEvent(t.NotificationEventInformation)
	}
	return out, nil
}

func flattenNotificationSubscriptionTemplateEvent(et *notificationapi.NotificationEventType) *notificationSubscriptionTemplateEventModel {
	ev := &notificationSubscriptionTemplateEventModel{
		ID:                         notificationSubscriptionTemplatesString(et.Id),
		Name:                       notificationSubscriptionTemplatesString(et.Name),
		Color:                      notificationSubscriptionTemplatesString(et.Color),
		Icon:                       notificationSubscriptionTemplatesString(et.Icon),
		CustomSubscriptionsAllowed: notificationSubscriptionTemplatesBoolValue(et.CustomSubscriptionsAllowed),
		HasInitiator:               notificationSubscriptionTemplatesBoolValue(et.HasInitiator),
		SupportedScopes:            notificationSubscriptionTemplatesStringList(et.SupportedScopes),
		Roles:                      []notificationSubscriptionTemplateRoleModel{},
		Fields:                     map[string]notificationEventTypeFieldModel{},
	}
	if et.Category != nil {
		ev.Category = &notificationSubscriptionTemplateCategoryModel{
			ID:   notificationSubscriptionTemplatesString(et.Category.Id),
			Name: notificationSubscriptionTemplatesString(et.Category.Name),
		}
	}
	if et.Roles != nil {
		for _, r := range *et.Roles {
			ev.Roles = append(ev.Roles, notificationSubscriptionTemplateRoleModel{
				ID:             notificationSubscriptionTemplatesString(r.Id),
				Name:           notificationSubscriptionTemplatesString(r.Name),
				SupportsGroups: notificationSubscriptionTemplatesBoolValue(r.SupportsGroups),
			})
		}
	}
	if et.EventPublisher != nil {
		pub := &notificationSubscriptionTemplatePublisherModel{ID: notificationSubscriptionTemplatesString(et.EventPublisher.Id)}
		if info := et.EventPublisher.SubscriptionManagementInfo; info != nil {
			infoModel := &notificationSubscriptionTemplateManagementModel{
				ServiceInstanceType: types.StringNull(),
				URL:                 notificationSubscriptionTemplatesString(info.Url),
			}
			if info.ServiceInstanceType != nil {
				infoModel.ServiceInstanceType = types.StringValue(info.ServiceInstanceType.String())
			}
			pub.SubscriptionManagementInfo = infoModel
		}
		ev.EventPublisher = pub
	}
	if et.Fields != nil {
		for key, f := range *et.Fields {
			ev.Fields[key] = flattenNotificationEventTypeField(f)
		}
	}
	return ev
}

func notificationSubscriptionTemplatesString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func notificationSubscriptionTemplatesBoolValue(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func notificationSubscriptionTemplatesStringList(in *[]string) []types.String {
	out := []types.String{}
	if in == nil {
		return out
	}
	for _, s := range *in {
		out = append(out, types.StringValue(s))
	}
	return out
}

// notificationSubscriptionTemplatesDataString renders one free-form InputValue.Data entry as a
// string: strings verbatim, anything else as its JSON encoding.
func notificationSubscriptionTemplatesDataString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

type notificationSubscriptionTemplatesCriteriaClause struct {
	LogicalOperator string `json:"logicalOperator"`
	FieldName       string `json:"fieldName"`
	Operator        string `json:"operator"`
	Value           string `json:"value"`
	Index           int    `json:"index"`
}

type notificationSubscriptionTemplatesCriteriaGroup struct {
	Start int `json:"start"`
	End   int `json:"end"`
	Level int `json:"level"`
}

type notificationSubscriptionTemplatesCriteria struct {
	Clauses       []notificationSubscriptionTemplatesCriteriaClause `json:"clauses"`
	Groups        []notificationSubscriptionTemplatesCriteriaGroup  `json:"groups"`
	MaxGroupLevel int                                               `json:"maxGroupLevel"`
}

// notificationSubscriptionTemplatesCriteriaJSON renders criteria as stable JSON with every
// defaulted field filled (operator "=", index = position), the form the filter_criteria attribute
// of betterado_notification_subscription accepts.
func notificationSubscriptionTemplatesCriteriaJSON(model *notificationapi.ExpressionFilterModel) (string, error) {
	out := notificationSubscriptionTemplatesCriteria{
		Clauses: []notificationSubscriptionTemplatesCriteriaClause{},
		Groups:  []notificationSubscriptionTemplatesCriteriaGroup{},
	}
	if model != nil {
		if model.Clauses != nil {
			for i, c := range *model.Clauses {
				clause := notificationSubscriptionTemplatesCriteriaClause{
					LogicalOperator: notificationSubscriptionTemplatesStringOrEmpty(c.LogicalOperator),
					FieldName:       notificationSubscriptionTemplatesStringOrEmpty(c.FieldName),
					Operator:        notificationSubscriptionTemplatesStringOrEmpty(c.Operator),
					Value:           notificationSubscriptionTemplatesStringOrEmpty(c.Value),
					Index:           i + 1,
				}
				if c.Index != nil {
					clause.Index = *c.Index
				}
				if clause.Operator == "" {
					clause.Operator = notificationSubscriptionTemplatesCriteriaDefaultOperator
				}
				out.Clauses = append(out.Clauses, clause)
			}
		}
		if model.Groups != nil {
			for _, g := range *model.Groups {
				out.Groups = append(out.Groups, notificationSubscriptionTemplatesCriteriaGroup{
					Start: notificationSubscriptionTemplatesIntOrZero(g.Start),
					End:   notificationSubscriptionTemplatesIntOrZero(g.End),
					Level: notificationSubscriptionTemplatesIntOrZero(g.Level),
				})
			}
		}
		out.MaxGroupLevel = notificationSubscriptionTemplatesIntOrZero(model.MaxGroupLevel)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", fmt.Errorf("encoding template filter criteria: %w", err)
	}
	return string(b), nil
}

func notificationSubscriptionTemplatesStringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func notificationSubscriptionTemplatesIntOrZero(i *int) int {
	if i == nil {
		return 0
	}
	return *i
}

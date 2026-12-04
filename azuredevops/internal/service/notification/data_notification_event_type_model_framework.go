package notification

import (
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

// notificationEventTypeModel is the Terraform state model of the
// betterado_notification_event_type data source. Collections are never null
// (empty when the service returns none); single nested objects are null when
// the service omits them.
type notificationEventTypeModel struct {
	EventType                  types.String                               `tfsdk:"event_type"`
	ID                         types.String                               `tfsdk:"id"`
	Name                       types.String                               `tfsdk:"name"`
	Color                      types.String                               `tfsdk:"color"`
	Icon                       types.String                               `tfsdk:"icon"`
	CustomSubscriptionsAllowed types.Bool                                 `tfsdk:"custom_subscriptions_allowed"`
	HasInitiator               types.Bool                                 `tfsdk:"has_initiator"`
	SupportedScopes            []types.String                             `tfsdk:"supported_scopes"`
	Category                   *notificationEventTypeCategoryModel        `tfsdk:"category"`
	Roles                      []notificationEventTypeRoleModel           `tfsdk:"roles"`
	EventPublisher             *notificationEventTypePublisherModel       `tfsdk:"event_publisher"`
	Fields                     map[string]notificationEventTypeFieldModel `tfsdk:"fields"`
}

type notificationEventTypeCategoryModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

type notificationEventTypeRoleModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	SupportsGroups types.Bool   `tfsdk:"supports_groups"`
}

type notificationEventTypePublisherModel struct {
	ID                         types.String                              `tfsdk:"id"`
	SubscriptionManagementInfo *notificationEventTypeManagementInfoModel `tfsdk:"subscription_management_info"`
}

type notificationEventTypeManagementInfoModel struct {
	ServiceInstanceType types.String `tfsdk:"service_instance_type"`
	URL                 types.String `tfsdk:"url"`
}

type notificationEventTypeFieldModel struct {
	ID              types.String                         `tfsdk:"id"`
	Name            types.String                         `tfsdk:"name"`
	Path            types.String                         `tfsdk:"path"`
	SupportedScopes []types.String                       `tfsdk:"supported_scopes"`
	FieldType       *notificationEventTypeFieldTypeModel `tfsdk:"field_type"`
}

type notificationEventTypeFieldTypeModel struct {
	ID                    types.String                           `tfsdk:"id"`
	SubscriptionFieldType types.String                           `tfsdk:"subscription_field_type"`
	Operators             []notificationEventTypeOperatorModel   `tfsdk:"operators"`
	OperatorConstraints   []notificationEventTypeConstraintModel `tfsdk:"operator_constraints"`
	Value                 *notificationEventTypeValueModel       `tfsdk:"value"`
}

type notificationEventTypeOperatorModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
}

type notificationEventTypeConstraintModel struct {
	Operator        types.String   `tfsdk:"operator"`
	SupportedScopes []types.String `tfsdk:"supported_scopes"`
}

type notificationEventTypeValueModel struct {
	EndPoint       types.String                           `tfsdk:"end_point"`
	ResultTemplate types.String                           `tfsdk:"result_template"`
	DataSource     []notificationEventTypeInputValueModel `tfsdk:"data_source"`
}

type notificationEventTypeInputValueModel struct {
	Value        types.String      `tfsdk:"value"`
	DisplayValue types.String      `tfsdk:"display_value"`
	Data         map[string]string `tfsdk:"data"`
}

// flattenNotificationEventType maps the API event type to the data source
// model. requested is the event type id the caller asked for; it is echoed in
// event_type, and id falls back to it when the response omits one.
func flattenNotificationEventType(requested string, et *notificationapi.NotificationEventType) notificationEventTypeModel {
	model := notificationEventTypeModel{
		EventType:       types.StringValue(requested),
		ID:              types.StringValue(requested),
		Roles:           []notificationEventTypeRoleModel{},
		SupportedScopes: []types.String{},
		Fields:          map[string]notificationEventTypeFieldModel{},
	}
	if et == nil {
		return model
	}
	if et.Id != nil {
		model.ID = types.StringValue(*et.Id)
	}
	model.Name = notificationEventTypeString(et.Name)
	model.Color = notificationEventTypeString(et.Color)
	model.Icon = notificationEventTypeString(et.Icon)
	model.CustomSubscriptionsAllowed = notificationEventTypeBool(et.CustomSubscriptionsAllowed)
	model.HasInitiator = notificationEventTypeBool(et.HasInitiator)
	model.SupportedScopes = notificationEventTypeStrings(et.SupportedScopes)

	if et.Category != nil {
		model.Category = &notificationEventTypeCategoryModel{
			ID:   notificationEventTypeString(et.Category.Id),
			Name: notificationEventTypeString(et.Category.Name),
		}
	}
	if et.Roles != nil {
		for _, r := range *et.Roles {
			model.Roles = append(model.Roles, notificationEventTypeRoleModel{
				ID:             notificationEventTypeString(r.Id),
				Name:           notificationEventTypeString(r.Name),
				SupportsGroups: notificationEventTypeBool(r.SupportsGroups),
			})
		}
	}
	if et.EventPublisher != nil {
		pub := &notificationEventTypePublisherModel{ID: notificationEventTypeString(et.EventPublisher.Id)}
		if info := et.EventPublisher.SubscriptionManagementInfo; info != nil {
			infoModel := &notificationEventTypeManagementInfoModel{URL: notificationEventTypeString(info.Url)}
			if info.ServiceInstanceType != nil {
				infoModel.ServiceInstanceType = types.StringValue(info.ServiceInstanceType.String())
			} else {
				infoModel.ServiceInstanceType = types.StringNull()
			}
			pub.SubscriptionManagementInfo = infoModel
		}
		model.EventPublisher = pub
	}
	if et.Fields != nil {
		for key, f := range *et.Fields {
			model.Fields[key] = flattenNotificationEventTypeField(f)
		}
	}
	return model
}

func flattenNotificationEventTypeField(f notificationapi.NotificationEventField) notificationEventTypeFieldModel {
	out := notificationEventTypeFieldModel{
		ID:              notificationEventTypeString(f.Id),
		Name:            notificationEventTypeString(f.Name),
		Path:            notificationEventTypeString(f.Path),
		SupportedScopes: notificationEventTypeStrings(f.SupportedScopes),
	}
	ft := f.FieldType
	if ft == nil {
		return out
	}
	typeModel := &notificationEventTypeFieldTypeModel{
		ID:                    notificationEventTypeString(ft.Id),
		SubscriptionFieldType: types.StringNull(),
		Operators:             []notificationEventTypeOperatorModel{},
		OperatorConstraints:   []notificationEventTypeConstraintModel{},
	}
	if ft.SubscriptionFieldType != nil {
		typeModel.SubscriptionFieldType = types.StringValue(string(*ft.SubscriptionFieldType))
	}
	if ft.Operators != nil {
		for _, op := range *ft.Operators {
			typeModel.Operators = append(typeModel.Operators, notificationEventTypeOperatorModel{
				ID:          notificationEventTypeString(op.Id),
				DisplayName: notificationEventTypeString(op.DisplayName),
			})
		}
	}
	if ft.OperatorConstraints != nil {
		for _, c := range *ft.OperatorConstraints {
			typeModel.OperatorConstraints = append(typeModel.OperatorConstraints, notificationEventTypeConstraintModel{
				Operator:        notificationEventTypeString(c.Operator),
				SupportedScopes: notificationEventTypeStrings(c.SupportedScopes),
			})
		}
	}
	if v := ft.Value; v != nil {
		valueModel := &notificationEventTypeValueModel{
			EndPoint:       notificationEventTypeString(v.EndPoint),
			ResultTemplate: notificationEventTypeString(v.ResultTemplate),
			DataSource:     []notificationEventTypeInputValueModel{},
		}
		if v.DataSource != nil {
			for _, iv := range *v.DataSource {
				item := notificationEventTypeInputValueModel{
					Value:        notificationEventTypeString(iv.Value),
					DisplayValue: notificationEventTypeString(iv.DisplayValue),
					Data:         map[string]string{},
				}
				if iv.Data != nil {
					for k, raw := range *iv.Data {
						item.Data[k] = notificationEventTypeDataString(raw)
					}
				}
				valueModel.DataSource = append(valueModel.DataSource, item)
			}
		}
		typeModel.Value = valueModel
	}
	out.FieldType = typeModel
	return out
}

func notificationEventTypeString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func notificationEventTypeBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func notificationEventTypeStrings(in *[]string) []types.String {
	out := []types.String{}
	if in == nil {
		return out
	}
	for _, s := range *in {
		out = append(out, types.StringValue(s))
	}
	return out
}

// notificationEventTypeDataString renders one free-form InputValue.Data entry
// as a string: strings verbatim, anything else as its JSON encoding.
func notificationEventTypeDataString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

//go:build all || data_notification_event_type

package notification

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func notificationEventTypeStrPtr(s string) *string { return &s }
func notificationEventTypeBoolPtr(b bool) *bool    { return &b }

// notificationEventTypeFixture returns an API object with every attribute set,
// including the nested field/operator/value structures the live service leaves empty.
func notificationEventTypeFixture() *notificationapi.NotificationEventType {
	instance := uuid.MustParse("00025394-6065-48ca-87d9-7f5672854ef7")
	fieldType := notificationapi.SubscriptionFieldTypeValues.String
	data := map[string]interface{}{"icon": "bowtie", "weight": 3}
	fields := map[string]notificationapi.NotificationEventField{
		"System.State": {
			Id:              notificationEventTypeStrPtr("System.State"),
			Name:            notificationEventTypeStrPtr("State"),
			Path:            notificationEventTypeStrPtr("$.fields.state"),
			SupportedScopes: &[]string{"project"},
			FieldType: &notificationapi.NotificationEventFieldType{
				Id:                    notificationEventTypeStrPtr("string"),
				SubscriptionFieldType: &fieldType,
				Operators: &[]notificationapi.NotificationEventFieldOperator{
					{Id: notificationEventTypeStrPtr("="), DisplayName: notificationEventTypeStrPtr("equals")},
					{Id: notificationEventTypeStrPtr("<>"), DisplayName: notificationEventTypeStrPtr("not equals")},
				},
				OperatorConstraints: &[]notificationapi.OperatorConstraint{
					{Operator: notificationEventTypeStrPtr("="), SupportedScopes: &[]string{"project", "collection"}},
				},
				Value: &notificationapi.ValueDefinition{
					EndPoint:       notificationEventTypeStrPtr("/_apis/wit/states"),
					ResultTemplate: notificationEventTypeStrPtr("{{value}}"),
					DataSource: &[]forminput.InputValue{
						{Value: notificationEventTypeStrPtr("Active"), DisplayValue: notificationEventTypeStrPtr("Active state"), Data: &data},
						{Value: notificationEventTypeStrPtr("Closed")},
					},
				},
			},
		},
	}
	return &notificationapi.NotificationEventType{
		Id:    notificationEventTypeStrPtr("ms.vss-work.workitem-changed-event"),
		Name:  notificationEventTypeStrPtr("Work item"),
		Color: notificationEventTypeStrPtr("#009CCC"),
		Icon:  notificationEventTypeStrPtr("bowtie-work-item"),
		Category: &notificationapi.NotificationEventTypeCategory{
			Id:   notificationEventTypeStrPtr("ms.vss-work.work-event-category"),
			Name: notificationEventTypeStrPtr("Work"),
		},
		CustomSubscriptionsAllowed: notificationEventTypeBoolPtr(true),
		HasInitiator:               notificationEventTypeBoolPtr(false),
		SupportedScopes:            &[]string{"project", "collection"},
		Roles: &[]notificationapi.NotificationEventRole{
			{Id: notificationEventTypeStrPtr("System.AssignedTo"), Name: notificationEventTypeStrPtr("Assigned to"), SupportsGroups: notificationEventTypeBoolPtr(false)},
			{Id: notificationEventTypeStrPtr("System.Team"), Name: notificationEventTypeStrPtr("Team"), SupportsGroups: notificationEventTypeBoolPtr(true)},
		},
		EventPublisher: &notificationapi.NotificationEventPublisher{
			Id: notificationEventTypeStrPtr("ms.vss-work.work-event-publisher"),
			SubscriptionManagementInfo: &notificationapi.SubscriptionManagement{
				ServiceInstanceType: &instance,
				Url:                 notificationEventTypeStrPtr("https://example.invalid/manage"),
			},
		},
		Fields: &fields,
	}
}

func TestNotificationEventTypeFlatten_AllAttributes(t *testing.T) {
	model := flattenNotificationEventType("ms.vss-work.workitem-changed-event", notificationEventTypeFixture())

	assert.Equal(t, "ms.vss-work.workitem-changed-event", model.EventType.ValueString())
	assert.Equal(t, "ms.vss-work.workitem-changed-event", model.ID.ValueString())
	assert.Equal(t, "Work item", model.Name.ValueString())
	assert.Equal(t, "#009CCC", model.Color.ValueString())
	assert.Equal(t, "bowtie-work-item", model.Icon.ValueString())
	assert.True(t, model.CustomSubscriptionsAllowed.ValueBool())
	assert.False(t, model.HasInitiator.IsNull())
	assert.False(t, model.HasInitiator.ValueBool())
	require.Len(t, model.SupportedScopes, 2)
	assert.Equal(t, "project", model.SupportedScopes[0].ValueString())
	assert.Equal(t, "collection", model.SupportedScopes[1].ValueString())

	require.NotNil(t, model.Category)
	assert.Equal(t, "ms.vss-work.work-event-category", model.Category.ID.ValueString())
	assert.Equal(t, "Work", model.Category.Name.ValueString())

	require.Len(t, model.Roles, 2)
	assert.Equal(t, "System.AssignedTo", model.Roles[0].ID.ValueString())
	assert.Equal(t, "Assigned to", model.Roles[0].Name.ValueString())
	assert.False(t, model.Roles[0].SupportsGroups.ValueBool())
	assert.True(t, model.Roles[1].SupportsGroups.ValueBool())

	require.NotNil(t, model.EventPublisher)
	assert.Equal(t, "ms.vss-work.work-event-publisher", model.EventPublisher.ID.ValueString())
	require.NotNil(t, model.EventPublisher.SubscriptionManagementInfo)
	assert.Equal(t, "00025394-6065-48ca-87d9-7f5672854ef7", model.EventPublisher.SubscriptionManagementInfo.ServiceInstanceType.ValueString())
	assert.Equal(t, "https://example.invalid/manage", model.EventPublisher.SubscriptionManagementInfo.URL.ValueString())

	require.Len(t, model.Fields, 1)
	f := model.Fields["System.State"]
	assert.Equal(t, "System.State", f.ID.ValueString())
	assert.Equal(t, "State", f.Name.ValueString())
	assert.Equal(t, "$.fields.state", f.Path.ValueString())
	require.Len(t, f.SupportedScopes, 1)
	assert.Equal(t, "project", f.SupportedScopes[0].ValueString())

	require.NotNil(t, f.FieldType)
	assert.Equal(t, "string", f.FieldType.ID.ValueString())
	assert.Equal(t, "string", f.FieldType.SubscriptionFieldType.ValueString())
	require.Len(t, f.FieldType.Operators, 2)
	assert.Equal(t, "=", f.FieldType.Operators[0].ID.ValueString())
	assert.Equal(t, "equals", f.FieldType.Operators[0].DisplayName.ValueString())
	require.Len(t, f.FieldType.OperatorConstraints, 1)
	assert.Equal(t, "=", f.FieldType.OperatorConstraints[0].Operator.ValueString())
	require.Len(t, f.FieldType.OperatorConstraints[0].SupportedScopes, 2)

	require.NotNil(t, f.FieldType.Value)
	assert.Equal(t, "/_apis/wit/states", f.FieldType.Value.EndPoint.ValueString())
	assert.Equal(t, "{{value}}", f.FieldType.Value.ResultTemplate.ValueString())
	require.Len(t, f.FieldType.Value.DataSource, 2)
	assert.Equal(t, "Active", f.FieldType.Value.DataSource[0].Value.ValueString())
	assert.Equal(t, "Active state", f.FieldType.Value.DataSource[0].DisplayValue.ValueString())
	// non-string data values are JSON encoded
	assert.Equal(t, map[string]string{"icon": "bowtie", "weight": "3"}, f.FieldType.Value.DataSource[0].Data)
	assert.Equal(t, "Closed", f.FieldType.Value.DataSource[1].Value.ValueString())
	assert.True(t, f.FieldType.Value.DataSource[1].DisplayValue.IsNull())
	assert.NotNil(t, f.FieldType.Value.DataSource[1].Data, "data is an empty map, never null")
	assert.Empty(t, f.FieldType.Value.DataSource[1].Data)
}

// The live service returns neither fields nor most nested objects; the model
// must degrade to empty collections and null objects, never panic.
func TestNotificationEventTypeFlatten_Sparse(t *testing.T) {
	sparse := &notificationapi.NotificationEventType{Id: notificationEventTypeStrPtr("ms.vss-build.build-completed-event")}
	model := flattenNotificationEventType("ms.vss-build.build-completed-event", sparse)

	assert.Equal(t, "ms.vss-build.build-completed-event", model.ID.ValueString())
	assert.True(t, model.Name.IsNull())
	assert.True(t, model.HasInitiator.IsNull())
	assert.Nil(t, model.Category)
	assert.Nil(t, model.EventPublisher)
	assert.NotNil(t, model.Roles)
	assert.Empty(t, model.Roles)
	assert.NotNil(t, model.Fields)
	assert.Empty(t, model.Fields)
	assert.NotNil(t, model.SupportedScopes)
}

func TestNotificationEventTypeFlatten_FieldWithoutType(t *testing.T) {
	et := &notificationapi.NotificationEventType{
		Id: notificationEventTypeStrPtr("x"),
		Fields: &map[string]notificationapi.NotificationEventField{
			"a": {Id: notificationEventTypeStrPtr("a")},
			"b": {Id: notificationEventTypeStrPtr("b"), FieldType: &notificationapi.NotificationEventFieldType{}},
		},
	}
	model := flattenNotificationEventType("x", et)
	require.Len(t, model.Fields, 2)
	assert.Nil(t, model.Fields["a"].FieldType)
	require.NotNil(t, model.Fields["b"].FieldType)
	assert.Nil(t, model.Fields["b"].FieldType.Value)
	assert.True(t, model.Fields["b"].FieldType.SubscriptionFieldType.IsNull())
}

func notificationEventTypeReadHarness(t *testing.T, id string, mockSetup func(*azdosdkmocks.MockNotificationClient)) (*datasource.ReadResponse, *notificationEventTypeDataSource, datasource.ReadRequest) {
	t.Helper()
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)
	ctx := context.Background()
	mockClient := azdosdkmocks.NewMockNotificationClient(ctrl)
	mockSetup(mockClient)

	ds := &notificationEventTypeDataSource{client: &client.AggregatedClient{NotificationClient: mockClient, Ctx: ctx}}
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	values["event_type"] = tftypes.NewValue(tftypes.String, id)
	raw := tftypes.NewValue(objType, values)

	req := datasource.ReadRequest{Config: tfsdk.Config{Raw: raw, Schema: schemaResp.Schema}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Raw: tftypes.NewValue(objType, nil), Schema: schemaResp.Schema}}
	return resp, ds, req
}

func TestNotificationEventTypeSchema_Valid(t *testing.T) {
	ds := &notificationEventTypeDataSource{}
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.Empty(t, resp.Schema.ValidateImplementation(context.Background()))

	assert.True(t, resp.Schema.Attributes["event_type"].IsRequired())
	for _, name := range []string{"id", "name", "color", "icon", "category", "roles", "fields", "event_publisher", "supported_scopes", "has_initiator", "custom_subscriptions_allowed"} {
		attr, ok := resp.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, attr.IsComputed(), name)
	}
}

func TestNotificationEventTypeRead_PopulatesState(t *testing.T) {
	id := "ms.vss-work.workitem-changed-event"
	resp, ds, req := notificationEventTypeReadHarness(t, id, func(m *azdosdkmocks.MockNotificationClient) {
		m.EXPECT().GetEventType(gomock.Any(), notificationapi.GetEventTypeArgs{EventType: &id}).
			Return(notificationEventTypeFixture(), nil).Times(1)
	})
	ds.Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model notificationEventTypeModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, id, model.ID.ValueString())
	assert.Equal(t, "Work item", model.Name.ValueString())
	require.Len(t, model.Fields, 1)
	require.NotNil(t, model.Fields["System.State"].FieldType.Value)
	assert.Equal(t, "3", model.Fields["System.State"].FieldType.Value.DataSource[0].Data["weight"])
}

func TestNotificationEventTypeRead_NotFoundIsAnError(t *testing.T) {
	id := "np.nope"
	status := http.StatusNotFound
	resp, ds, req := notificationEventTypeReadHarness(t, id, func(m *azdosdkmocks.MockNotificationClient) {
		m.EXPECT().GetEventType(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status}).Times(1)
	})
	ds.Read(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), id)
}

func TestNotificationEventTypeRead_ApiErrorIsReturned(t *testing.T) {
	status := http.StatusInternalServerError
	resp, ds, req := notificationEventTypeReadHarness(t, "x", func(m *azdosdkmocks.MockNotificationClient) {
		m.EXPECT().GetEventType(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status}).Times(1)
	})
	ds.Read(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestNotificationEventTypeRead_NilResponseIsAnError(t *testing.T) {
	resp, ds, req := notificationEventTypeReadHarness(t, "x", func(m *azdosdkmocks.MockNotificationClient) {
		m.EXPECT().GetEventType(gomock.Any(), gomock.Any()).Return(nil, nil).Times(1)
	})
	ds.Read(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
}

// The live service sends subscriptionFieldType as an enum number (always 0 on
// every field of every event type), while the API spec documents a name.
// Decoding must accept both, or reading any event type with fields fails.
func TestNotificationEventTypeDecode_SubscriptionFieldTypeNumberAndName(t *testing.T) {
	body := `{"id":"e","fields":{
	  "a":{"id":"a","fieldType":{"id":"t","subscriptionFieldType":0,"operators":[],"operatorConstraints":[],"value":{"endPoint":"x","dataSource":null,"resultTemplate":""}}},
	  "b":{"id":"b","fieldType":{"id":"t","subscriptionFieldType":"dateTime"}},
	  "c":{"id":"c","fieldType":{"id":"t","subscriptionFieldType":null}}}}`
	var et notificationapi.NotificationEventType
	require.NoError(t, json.Unmarshal([]byte(body), &et))

	model := flattenNotificationEventType("e", &et)
	assert.Equal(t, "0", model.Fields["a"].FieldType.SubscriptionFieldType.ValueString())
	assert.Equal(t, "dateTime", model.Fields["b"].FieldType.SubscriptionFieldType.ValueString())
	assert.True(t, model.Fields["c"].FieldType.SubscriptionFieldType.IsNull())
}

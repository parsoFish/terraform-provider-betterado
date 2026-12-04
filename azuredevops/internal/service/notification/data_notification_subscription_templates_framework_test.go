//go:build all || data_notification_subscription_templates

package notification

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func notificationSubscriptionTemplatesStr(s string) *string { return &s }
func notificationSubscriptionTemplatesBool(b bool) *bool    { return &b }
func notificationSubscriptionTemplatesInt(i int) *int       { return &i }

// notificationSubscriptionTemplatesFixture is a template that exercises every attribute.
func notificationSubscriptionTemplatesFixture() notificationapi.NotificationSubscriptionTemplate {
	instance := uuid.MustParse("00025394-6065-48ca-87d9-7f5672854ef7")
	templateType := notificationapi.SubscriptionTemplateTypeValues.Both
	fieldKind := notificationapi.SubscriptionFieldType("string")
	data := map[string]interface{}{"plain": "text", "count": float64(3)}
	return notificationapi.NotificationSubscriptionTemplate{
		Id:          notificationSubscriptionTemplatesStr("ms.vss-build.build-fails-subscription-template"),
		Description: notificationSubscriptionTemplatesStr("A build fails"),
		Type:        &templateType,
		Filter: &notificationapi.ISubscriptionFilter{
			Type:      notificationSubscriptionTemplatesStr("Expression"),
			EventType: notificationSubscriptionTemplatesStr("ms.vss-build.build-completed-event"),
			Criteria: &notificationapi.ExpressionFilterModel{
				Clauses: &[]notificationapi.ExpressionFilterClause{
					{FieldName: notificationSubscriptionTemplatesStr("Status"), Operator: notificationSubscriptionTemplatesStr("="), Value: notificationSubscriptionTemplatesStr("Failed"), Index: notificationSubscriptionTemplatesInt(1)},
					{LogicalOperator: notificationSubscriptionTemplatesStr("Or"), FieldName: notificationSubscriptionTemplatesStr("Status"), Value: notificationSubscriptionTemplatesStr("Stopped")},
				},
				Groups:        &[]notificationapi.ExpressionFilterGroup{},
				MaxGroupLevel: notificationSubscriptionTemplatesInt(0),
			},
		},
		NotificationEventInformation: &notificationapi.NotificationEventType{
			Id:                         notificationSubscriptionTemplatesStr("ms.vss-build.build-completed-event"),
			Name:                       notificationSubscriptionTemplatesStr("Build completed"),
			Color:                      notificationSubscriptionTemplatesStr("#748189"),
			Icon:                       notificationSubscriptionTemplatesStr("bowtie-build"),
			CustomSubscriptionsAllowed: notificationSubscriptionTemplatesBool(true),
			HasInitiator:               notificationSubscriptionTemplatesBool(false),
			SupportedScopes:            &[]string{"project", "collection"},
			Category: &notificationapi.NotificationEventTypeCategory{
				Id:   notificationSubscriptionTemplatesStr("ms.vss-build.build-and-release-event-category"),
				Name: notificationSubscriptionTemplatesStr("Build"),
			},
			Roles: &[]notificationapi.NotificationEventRole{
				{Id: notificationSubscriptionTemplatesStr("requestedBy"), Name: notificationSubscriptionTemplatesStr("Requested by"), SupportsGroups: notificationSubscriptionTemplatesBool(true)},
			},
			EventPublisher: &notificationapi.NotificationEventPublisher{
				Id: notificationSubscriptionTemplatesStr("ms.vss-build.build-event-publisher"),
				SubscriptionManagementInfo: &notificationapi.SubscriptionManagement{
					ServiceInstanceType: &instance,
					Url:                 notificationSubscriptionTemplatesStr("https://example.invalid/manage"),
				},
				Url: notificationSubscriptionTemplatesStr("https://example.invalid/publisher"),
			},
			Fields: &map[string]notificationapi.NotificationEventField{
				"status": {
					Id:              notificationSubscriptionTemplatesStr("status"),
					Name:            notificationSubscriptionTemplatesStr("Status"),
					Path:            notificationSubscriptionTemplatesStr("$.status"),
					SupportedScopes: &[]string{"project"},
					FieldType: &notificationapi.NotificationEventFieldType{
						Id:                    notificationSubscriptionTemplatesStr("string-type"),
						SubscriptionFieldType: &fieldKind,
						Operators: &[]notificationapi.NotificationEventFieldOperator{
							{Id: notificationSubscriptionTemplatesStr("="), DisplayName: notificationSubscriptionTemplatesStr("equals")},
						},
						OperatorConstraints: &[]notificationapi.OperatorConstraint{
							{Operator: notificationSubscriptionTemplatesStr("="), SupportedScopes: &[]string{"collection"}},
						},
						Value: &notificationapi.ValueDefinition{
							EndPoint:       notificationSubscriptionTemplatesStr("https://example.invalid/values"),
							ResultTemplate: notificationSubscriptionTemplatesStr("{{x}}"),
							DataSource: &[]forminput.InputValue{
								{Value: notificationSubscriptionTemplatesStr("Failed"), DisplayValue: notificationSubscriptionTemplatesStr("Failed"), Data: &data},
							},
						},
					},
				},
			},
		},
	}
}

func TestNotificationSubscriptionTemplates_FlattenCoversEveryAttribute(t *testing.T) {
	got, err := flattenNotificationSubscriptionTemplate(notificationSubscriptionTemplatesFixture())
	require.NoError(t, err)

	assert.Equal(t, "ms.vss-build.build-fails-subscription-template", got.ID.ValueString())
	assert.Equal(t, "A build fails", got.Description.ValueString())
	assert.Equal(t, "both", got.Type.ValueString())

	require.NotNil(t, got.Filter)
	assert.Equal(t, "Expression", got.Filter.Type.ValueString())
	assert.Equal(t, "ms.vss-build.build-completed-event", got.Filter.EventType.ValueString())
	// The criteria carry every defaulted field, so the string equals what the subscription resource accepts.
	assert.JSONEq(t, `{"clauses":[`+
		`{"logicalOperator":"","fieldName":"Status","operator":"=","value":"Failed","index":1},`+
		`{"logicalOperator":"Or","fieldName":"Status","operator":"=","value":"Stopped","index":2}],`+
		`"groups":[],"maxGroupLevel":0}`, got.Filter.Criteria.ValueString())

	ev := got.NotificationEventInformation
	require.NotNil(t, ev)
	assert.Equal(t, "ms.vss-build.build-completed-event", ev.ID.ValueString())
	assert.Equal(t, "Build completed", ev.Name.ValueString())
	assert.Equal(t, "#748189", ev.Color.ValueString())
	assert.Equal(t, "bowtie-build", ev.Icon.ValueString())
	assert.True(t, ev.CustomSubscriptionsAllowed.ValueBool())
	assert.False(t, ev.HasInitiator.IsNull())
	assert.False(t, ev.HasInitiator.ValueBool())
	require.Len(t, ev.SupportedScopes, 2)
	assert.Equal(t, "collection", ev.SupportedScopes[1].ValueString())
	require.NotNil(t, ev.Category)
	assert.Equal(t, "Build", ev.Category.Name.ValueString())
	assert.Equal(t, "ms.vss-build.build-and-release-event-category", ev.Category.ID.ValueString())
	require.Len(t, ev.Roles, 1)
	assert.Equal(t, "requestedBy", ev.Roles[0].ID.ValueString())
	assert.Equal(t, "Requested by", ev.Roles[0].Name.ValueString())
	assert.True(t, ev.Roles[0].SupportsGroups.ValueBool())
	require.NotNil(t, ev.EventPublisher)
	assert.Equal(t, "ms.vss-build.build-event-publisher", ev.EventPublisher.ID.ValueString())
	require.NotNil(t, ev.EventPublisher.SubscriptionManagementInfo)
	assert.Equal(t, "00025394-6065-48ca-87d9-7f5672854ef7", ev.EventPublisher.SubscriptionManagementInfo.ServiceInstanceType.ValueString())
	assert.Equal(t, "https://example.invalid/manage", ev.EventPublisher.SubscriptionManagementInfo.URL.ValueString())

	field, ok := ev.Fields["status"]
	require.True(t, ok)
	assert.Equal(t, "Status", field.Name.ValueString())
	assert.Equal(t, "$.status", field.Path.ValueString())
	assert.Equal(t, "project", field.SupportedScopes[0].ValueString())
	require.NotNil(t, field.FieldType)
	assert.Equal(t, "string", field.FieldType.SubscriptionFieldType.ValueString())
	assert.Equal(t, "equals", field.FieldType.Operators[0].DisplayName.ValueString())
	assert.Equal(t, "collection", field.FieldType.OperatorConstraints[0].SupportedScopes[0].ValueString())
	require.NotNil(t, field.FieldType.Value)
	assert.Equal(t, "{{x}}", field.FieldType.Value.ResultTemplate.ValueString())
	assert.Equal(t, map[string]string{"plain": "text", "count": "3"}, field.FieldType.Value.DataSource[0].Data)
}

func TestNotificationSubscriptionTemplates_FlattenSparseTemplate(t *testing.T) {
	got, err := flattenNotificationSubscriptionTemplate(notificationapi.NotificationSubscriptionTemplate{})
	require.NoError(t, err)

	assert.True(t, got.ID.IsNull())
	assert.True(t, got.Type.IsNull())
	assert.Nil(t, got.Filter)
	assert.Nil(t, got.NotificationEventInformation)

	// A filter without criteria, and an event without optional parts, stay null or empty.
	sparse, err := flattenNotificationSubscriptionTemplate(notificationapi.NotificationSubscriptionTemplate{
		Filter:                       &notificationapi.ISubscriptionFilter{EventType: notificationSubscriptionTemplatesStr("e")},
		NotificationEventInformation: &notificationapi.NotificationEventType{Id: notificationSubscriptionTemplatesStr("e")},
	})
	require.NoError(t, err)
	require.NotNil(t, sparse.Filter)
	assert.True(t, sparse.Filter.Criteria.IsNull())
	assert.True(t, sparse.Filter.Type.IsNull())
	ev := sparse.NotificationEventInformation
	require.NotNil(t, ev)
	assert.Nil(t, ev.Category)
	assert.Nil(t, ev.EventPublisher)
	assert.Empty(t, ev.Roles)
	assert.NotNil(t, ev.Roles, "collections are empty, not null")
	assert.NotNil(t, ev.SupportedScopes)
	assert.NotNil(t, ev.Fields)
	assert.True(t, ev.HasInitiator.IsNull())
}

func TestNotificationSubscriptionTemplates_CriteriaFromServerWithoutOperatorGetsDefault(t *testing.T) {
	out, err := notificationSubscriptionTemplatesCriteriaJSON(&notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{{FieldName: notificationSubscriptionTemplatesStr("a"), Value: notificationSubscriptionTemplatesStr("b")}},
		Groups:  &[]notificationapi.ExpressionFilterGroup{{Start: notificationSubscriptionTemplatesInt(1), End: notificationSubscriptionTemplatesInt(2), Level: notificationSubscriptionTemplatesInt(1)}},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"clauses":[{"logicalOperator":"","fieldName":"a","operator":"=","value":"b","index":1}],"groups":[{"start":1,"end":2,"level":1}],"maxGroupLevel":0}`, out)
}

func TestNotificationSubscriptionTemplates_SchemaIsAllComputed(t *testing.T) {
	var resp datasource.SchemaResponse
	NewNotificationSubscriptionTemplatesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.Empty(t, resp.Schema.ValidateImplementation(context.Background()))
	for name, attr := range resp.Schema.Attributes {
		assert.True(t, attr.IsComputed(), "%s must be computed", name)
		assert.False(t, attr.IsRequired(), "%s must not be required", name)
		assert.False(t, attr.IsOptional(), "%s must not be optional", name)
	}
}

func TestNotificationSubscriptionTemplates_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewNotificationSubscriptionTemplatesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_notification_subscription_templates", resp.TypeName)
}

func notificationSubscriptionTemplatesRead(t *testing.T, ds *notificationSubscriptionTemplatesDataSource) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	null := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)
	req := datasource.ReadRequest{Config: tfsdk.Config{Raw: null, Schema: schemaResp.Schema}}
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: null.Copy(), Schema: schemaResp.Schema}}
	ds.Read(ctx, req, &resp)
	return resp
}

func notificationSubscriptionTemplatesDataSourceWith(ctrl *gomock.Controller, templates *[]notificationapi.NotificationSubscriptionTemplate, err error) *notificationSubscriptionTemplatesDataSource {
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	mock.EXPECT().GetSubscriptionTemplates(gomock.Any(), notificationapi.GetSubscriptionTemplatesArgs{}).Return(templates, err).Times(1)
	return &notificationSubscriptionTemplatesDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}}
}

func TestNotificationSubscriptionTemplates_ReadSetsStateOrderedByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	second := notificationSubscriptionTemplatesFixture()
	first := notificationapi.NotificationSubscriptionTemplate{Id: notificationSubscriptionTemplatesStr("a-first"), Description: notificationSubscriptionTemplatesStr("first")}
	ds := notificationSubscriptionTemplatesDataSourceWith(ctrl, &[]notificationapi.NotificationSubscriptionTemplate{second, first}, nil)

	resp := notificationSubscriptionTemplatesRead(t, ds)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state notificationSubscriptionTemplatesModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, notificationSubscriptionTemplatesDataSourceID, state.ID.ValueString())
	require.Len(t, state.Templates, 2)
	assert.Equal(t, "a-first", state.Templates[0].ID.ValueString())
	assert.Equal(t, "ms.vss-build.build-fails-subscription-template", state.Templates[1].ID.ValueString())
	assert.Equal(t, "Build completed", state.Templates[1].NotificationEventInformation.Name.ValueString())
}

func TestNotificationSubscriptionTemplates_ReadEmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ds := notificationSubscriptionTemplatesDataSourceWith(ctrl, &[]notificationapi.NotificationSubscriptionTemplate{}, nil)

	resp := notificationSubscriptionTemplatesRead(t, ds)

	require.False(t, resp.Diagnostics.HasError())
	var state notificationSubscriptionTemplatesModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.NotNil(t, state.Templates)
	assert.Empty(t, state.Templates)
}

func TestNotificationSubscriptionTemplates_ReadErrorsAreReported(t *testing.T) {
	notFound := http.StatusNotFound
	cases := map[string]error{
		"server error": errors.New("boom"),
		"not found":    azuredevops.WrappedError{StatusCode: &notFound},
	}
	for name, apiErr := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()
			ds := notificationSubscriptionTemplatesDataSourceWith(ctrl, nil, apiErr)

			resp := notificationSubscriptionTemplatesRead(t, ds)

			require.True(t, resp.Diagnostics.HasError(), "a data source never treats a failed read as an empty answer")
			assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Error reading notification subscription templates")
		})
	}
}

func TestNotificationSubscriptionTemplates_ReadNilBodyIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	ds := notificationSubscriptionTemplatesDataSourceWith(ctrl, nil, nil)

	resp := notificationSubscriptionTemplatesRead(t, ds)

	require.True(t, resp.Diagnostics.HasError())
}

func TestNotificationSubscriptionTemplates_ReadWithoutClientIsAnError(t *testing.T) {
	resp := notificationSubscriptionTemplatesRead(t, &notificationSubscriptionTemplatesDataSource{})
	require.True(t, resp.Diagnostics.HasError())
}

func TestNotificationSubscriptionTemplates_ConfigureRejectsWrongProviderData(t *testing.T) {
	ds := &notificationSubscriptionTemplatesDataSource{}
	var resp datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "not a client"}, &resp)
	require.True(t, resp.Diagnostics.HasError())

	var ok datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &ok)
	require.False(t, ok.Diagnostics.HasError())
	assert.NotNil(t, ds.client)
}

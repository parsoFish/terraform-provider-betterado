//go:build all || notification

package notification

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const notificationEventTypesTestPublisher = "ms.vss-build.build-event-publisher"

func notificationEventTypesTestStr(s string) *string { return &s }

func notificationEventTypesTestBool(b bool) *bool { return &b }

func notificationEventTypesTestList() *[]notificationapi.NotificationEventType {
	return &[]notificationapi.NotificationEventType{
		{
			Id:                         notificationEventTypesTestStr("ms.vss-build.build-completed-event"),
			Name:                       notificationEventTypesTestStr("Build completed"),
			Color:                      notificationEventTypesTestStr("#009CCC"),
			Icon:                       notificationEventTypesTestStr(""),
			CustomSubscriptionsAllowed: notificationEventTypesTestBool(true),
			HasInitiator:               notificationEventTypesTestBool(false),
			EventPublisher:             &notificationapi.NotificationEventPublisher{Id: notificationEventTypesTestStr(notificationEventTypesTestPublisher)},
			Category:                   &notificationapi.NotificationEventTypeCategory{Id: notificationEventTypesTestStr("build"), Name: notificationEventTypesTestStr("Build")},
			SupportedScopes:            &[]string{"collection", "project"},
			Roles: &[]notificationapi.NotificationEventRole{
				{Id: notificationEventTypesTestStr("requestedFor"), Name: notificationEventTypesTestStr("Requested for"), SupportsGroups: notificationEventTypesTestBool(false)},
			},
		},
		{Id: notificationEventTypesTestStr("bare-event")},
	}
}

func notificationEventTypesTestRead(t *testing.T, publisher interface{}, list *[]notificationapi.NotificationEventType, listErr error, wantArgs notificationapi.ListEventTypesArgs) (datasource.ReadResponse, notificationEventTypesModel) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	d := &notificationEventTypesDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: notification07Ctx()}}
	var schemaResp datasource.SchemaResponse
	d.Schema(notification07Ctx(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Schema.ValidateImplementation(notification07Ctx()).HasError())
	mock.EXPECT().ListEventTypes(gomock.Any(), wantArgs).Return(list, listErr).Times(1)

	objType := schemaResp.Schema.Type().TerraformType(notification07Ctx())
	config := notification07Object(t, objType, map[string]tftypes.Value{
		"publisher_id": tftypes.NewValue(tftypes.String, publisher),
	})
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: notification07Object(t, objType, nil), Schema: schemaResp.Schema}}
	d.Read(notification07Ctx(), datasource.ReadRequest{Config: tfsdk.Config{Raw: config, Schema: schemaResp.Schema}}, &resp)
	var got notificationEventTypesModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	}
	return resp, got
}

func TestNotificationEventTypesDataSource_Read_Filtered(t *testing.T) {
	publisher := notificationEventTypesTestPublisher
	resp, got := notificationEventTypesTestRead(t, publisher, notificationEventTypesTestList(), nil,
		notificationapi.ListEventTypesArgs{PublisherId: &publisher})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, publisher, got.ID.ValueString())
	assert.Equal(t, publisher, got.PublisherID.ValueString())
	require.Len(t, got.EventTypes, 2)
	first := got.EventTypes[0]
	assert.Equal(t, "ms.vss-build.build-completed-event", first.ID.ValueString())
	assert.Equal(t, "Build completed", first.Name.ValueString())
	assert.Equal(t, publisher, first.PublisherID.ValueString())
	assert.Equal(t, "build", first.CategoryID.ValueString())
	assert.Equal(t, "Build", first.CategoryName.ValueString())
	assert.True(t, first.CustomSubscriptionsAllowed.ValueBool())
	assert.False(t, first.HasInitiator.ValueBool())
	require.Len(t, first.SupportedScopes, 2)
	assert.Equal(t, "project", first.SupportedScopes[1].ValueString())
	require.Len(t, first.Roles, 1)
	assert.Equal(t, "requestedFor", first.Roles[0].ID.ValueString())

	bare := got.EventTypes[1]
	assert.True(t, bare.CategoryID.IsNull(), "an event type without a category has null category attributes")
	assert.Empty(t, bare.SupportedScopes)
	assert.Empty(t, bare.Roles)
}

func TestNotificationEventTypesDataSource_Read_Unfiltered(t *testing.T) {
	resp, got := notificationEventTypesTestRead(t, nil, notificationEventTypesTestList(), nil, notificationapi.ListEventTypesArgs{})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, notificationEventTypesAllID, got.ID.ValueString())
	assert.True(t, got.PublisherID.IsNull())
	assert.Len(t, got.EventTypes, 2)
}

func TestNotificationEventTypesDataSource_Read_EmptyAndError(t *testing.T) {
	publisher := "no-such-publisher"
	resp, got := notificationEventTypesTestRead(t, publisher, &[]notificationapi.NotificationEventType{}, nil,
		notificationapi.ListEventTypesArgs{PublisherId: &publisher})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.EventTypes)
	assert.Empty(t, got.EventTypes)

	resp, _ = notificationEventTypesTestRead(t, nil, nil, notification07Boom(), notificationapi.ListEventTypesArgs{})
	assert.True(t, resp.Diagnostics.HasError())
}

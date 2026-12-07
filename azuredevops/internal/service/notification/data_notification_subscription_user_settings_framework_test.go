//go:build all || notification

package notification

import (
	"testing"

	"github.com/google/uuid"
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

func notificationUserSettingsDataTestRead(t *testing.T, listed *[]notificationapi.NotificationSubscription, listErr error) datasource.ReadResponse {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	d := &notificationSubscriptionUserSettingsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: notification07Ctx()}}
	var schemaResp datasource.SchemaResponse
	d.Schema(notification07Ctx(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Schema.ValidateImplementation(notification07Ctx()).HasError())

	user := uuid.MustParse(notificationUserSettingsTestUser)
	mock.EXPECT().ListSubscriptions(gomock.Any(), notificationapi.ListSubscriptionsArgs{TargetId: &user}).
		Return(listed, listErr).Times(1)

	objType := schemaResp.Schema.Type().TerraformType(notification07Ctx())
	raw := notification07Object(t, objType, map[string]tftypes.Value{
		"subscription_id": tftypes.NewValue(tftypes.String, notificationUserSettingsTestSubscription),
		"user_id":         tftypes.NewValue(tftypes.String, notificationUserSettingsTestUser),
	})
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: notification07Object(t, objType, nil), Schema: schemaResp.Schema}}
	d.Read(notification07Ctx(), datasource.ReadRequest{Config: tfsdk.Config{Raw: raw, Schema: schemaResp.Schema}}, &resp)
	return resp
}

func TestNotificationSubscriptionUserSettingsDataSource_Read(t *testing.T) {
	for _, optedOut := range []bool{true, false} {
		value := optedOut
		resp := notificationUserSettingsDataTestRead(t, notificationUserSettingsTestListed(&value, nil), nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got notificationSubscriptionUserSettingsDataModel
		require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
		assert.Equal(t, optedOut, got.OptedOut.ValueBool())
		assert.Equal(t, notificationUserSettingsTestSubscription+"/"+notificationUserSettingsTestUser, got.ID.ValueString())
		assert.Equal(t, notificationUserSettingsTestUser, got.UserID.ValueString())
	}
}

func TestNotificationSubscriptionUserSettingsDataSource_Read_Errors(t *testing.T) {
	resp := notificationUserSettingsDataTestRead(t, nil, notification07Boom())
	assert.True(t, resp.Diagnostics.HasError(), "a list error fails the read")

	resp = notificationUserSettingsDataTestRead(t, &[]notificationapi.NotificationSubscription{}, nil)
	assert.True(t, resp.Diagnostics.HasError(), "a subscription the user does not receive fails the read")

	resp = notificationUserSettingsDataTestRead(t, notificationUserSettingsTestListed(nil, nil), nil)
	assert.True(t, resp.Diagnostics.HasError(), "a subscription without user settings fails the read")
}

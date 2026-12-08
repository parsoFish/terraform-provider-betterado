//go:build all || servicehook

package servicehook

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// notificationSecretMarker stands for a webhook address or header that is a credential: the service returns
// it in clear text in the delivery's request and consumer inputs, and no notification data source puts it in
// its state.
const notificationSecretMarker = "zz-secret-5d2e7b40-marker"

func notificationWithSecrets(id int) servicehooks.Notification {
	n := apiNotificationWithDetails(id)
	n.Details.Request = converter.String("POST https://hooks.contoso.example/" + notificationSecretMarker + "\r\nX-Api-Key: " + notificationSecretMarker)
	n.Details.ConsumerInputs = &map[string]string{
		"url": "https://hooks.contoso.example/" + notificationSecretMarker, "httpHeaders": "X-Api-Key:" + notificationSecretMarker,
	}
	return n
}

func TestUnitServicehookNotificationDataSources_PutNoSecretInTheState(t *testing.T) {
	t.Run("betterado_servicehook_notification", func(t *testing.T) {
		f := newNotificationFixture(t)
		n := notificationWithSecrets(7)
		f.org.EXPECT().GetNotification(gomock.Any(), gomock.Any()).Return(&n, nil)
		resp := notificationRead(t, &servicehookNotificationDataSource{client: f.c},
			map[string]attr.Value{"subscription_id": types.StringValue(notifSubscriptionID), "notification_id": types.Int64Value(7)})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Contains(t, resp.State.Raw.String(), "405 Method Not Allowed", "the delivery was read")
		assert.NotContains(t, resp.State.Raw.String(), notificationSecretMarker)
	})
	t.Run("betterado_servicehook_notifications", func(t *testing.T) {
		f := newNotificationFixture(t)
		n := notificationWithSecrets(7)
		f.org.EXPECT().GetNotifications(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Notification{n}, nil)
		resp := notificationRead(t, &servicehookNotificationsDataSource{client: f.c},
			map[string]attr.Value{"subscription_id": types.StringValue(notifSubscriptionID)})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Contains(t, resp.State.Raw.String(), "405 Method Not Allowed")
		assert.NotContains(t, resp.State.Raw.String(), notificationSecretMarker)
	})
	t.Run("betterado_servicehook_notifications_summary", func(t *testing.T) {
		f := newNotificationFixture(t)
		n := notificationWithSecrets(4)
		f.org.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(&servicehooks.NotificationsQuery{
			Results: &[]servicehooks.Notification{n},
			Summary: &[]servicehooks.NotificationSummary{notifSummaryOf(notifSubscriptionID, map[servicehooks.NotificationResult]int{servicehooks.NotificationResultValues.Failed: 1})},
		}, nil)
		resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, map[string]attr.Value{
			"publisher_id": types.StringValue("tfs"), "include_details": types.BoolValue(true),
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Contains(t, resp.State.Raw.String(), "405 Method Not Allowed")
		assert.NotContains(t, resp.State.Raw.String(), notificationSecretMarker)
	})
}

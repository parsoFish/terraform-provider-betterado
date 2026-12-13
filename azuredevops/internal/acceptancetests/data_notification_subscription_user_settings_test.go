//go:build (all || data_notification_subscription_user_settings) && !exclude_data_notification_subscription_user_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataNotificationSubscriptionUserSettings_basic reads the caller's opted-out state of
// a default (shared) subscription and compares it with a direct API read. It writes nothing.
func TestAccDataNotificationSubscriptionUserSettings_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	caller := notificationUserSettingsAccCaller(t, clients)
	user := uuid.MustParse(caller)
	subs, err := clients.NotificationClient.ListSubscriptions(context.Background(), notificationapi.ListSubscriptionsArgs{TargetId: &user})
	if err != nil {
		t.Fatalf("listing subscriptions: %v", err)
	}
	subscriptionID, optedOut := "", false
	if subs != nil {
		for _, sub := range *subs {
			if sub.Id != nil && sub.UserSettings != nil && sub.UserSettings.OptedOut != nil {
				subscriptionID, optedOut = *sub.Id, *sub.UserSettings.OptedOut
				break
			}
		}
	}
	if subscriptionID == "" {
		t.Skip("no shared subscription with user settings in the organisation")
	}

	node := "data.betterado_notification_subscription_user_settings.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_notification_subscription_user_settings" "test" {
  subscription_id = %q
  user_id         = %q
}
`, subscriptionID, caller),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", subscriptionID+"/"+caller),
					resource.TestCheckResourceAttr(node, "user_id", caller),
					resource.TestCheckResourceAttr(node, "subscription_id", subscriptionID),
					resource.TestCheckResourceAttr(node, "opted_out", strconv.FormatBool(optedOut)),
				),
			},
		},
	})
}

//go:build (all || data_notification_settings) && !exclude_data_notification_settings

package acceptancetests

import (
	"context"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataNotificationSettings_basic reads the organisation-wide notification settings and
// compares them with a direct API read. It writes nothing.
func TestAccDataNotificationSettings_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	settings, err := clients.NotificationClient.GetSettings(context.Background(), notificationapi.GetSettingsArgs{})
	if err != nil || settings == nil || settings.DefaultGroupDeliveryPreference == nil {
		t.Fatalf("reading the notification settings: %v", err)
	}

	node := "data.betterado_notification_settings.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_notification_settings" "test" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", "settings"),
					resource.TestCheckResourceAttr(node, "default_group_delivery_preference", string(*settings.DefaultGroupDeliveryPreference)),
				),
			},
		},
	})
}

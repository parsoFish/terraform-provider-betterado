//go:build (all || resource_notification_settings) && !exclude_resource_notification_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const notificationSettingsAccNode = "betterado_notification_settings.test"

func hclNotificationSettings(preference string) string {
	return fmt.Sprintf(`
resource "betterado_notification_settings" "test" {
  default_group_delivery_preference = %q
}
`, preference)
}

// notificationSettingsAccPreference asserts the organisation's preference through the API.
func notificationSettingsAccPreference(want string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		// The service can serve the old value for a few seconds after a write.
		return testutils.EventuallyGone(func() error {
			settings, err := clients.NotificationClient.GetSettings(context.Background(), notificationapi.GetSettingsArgs{})
			if err != nil {
				return fmt.Errorf("reading the notification settings: %w", err)
			}
			if settings == nil || settings.DefaultGroupDeliveryPreference == nil {
				return fmt.Errorf("the notification settings carry no defaultGroupDeliveryPreference")
			}
			if got := string(*settings.DefaultGroupDeliveryPreference); got != want {
				return fmt.Errorf("API defaultGroupDeliveryPreference = %q, want %q", got, want)
			}
			orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			_ = testutils.CaptureLiveEvidence("acceptance-resource-notification-settings",
				orgURL+"/_apis/notification/settings?api-version=7.1-preview.1", settings)
			return nil
		})
	}
}

// TestAccNotificationSettings_basic changes the organisation-wide default group delivery
// preference to the value it does not currently have, updates it, imports it, and checks
// destroy puts back the preference the organisation had when the resource adopted it (read
// back through the API). The preference found is also restored on cleanup, as a safety net.
func TestAccNotificationSettings_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	prior, err := clients.NotificationClient.GetSettings(context.Background(), notificationapi.GetSettingsArgs{})
	if err != nil || prior == nil || prior.DefaultGroupDeliveryPreference == nil {
		t.Fatalf("reading the prior notification settings: %v", err)
	}
	priorPreference := *prior.DefaultGroupDeliveryPreference
	t.Cleanup(func() {
		_, restoreErr := clients.NotificationClient.UpdateSettings(context.Background(), notificationapi.UpdateSettingsArgs{
			UpdateParameters: &notificationapi.NotificationAdminSettingsUpdateParameters{DefaultGroupDeliveryPreference: &priorPreference},
		})
		if restoreErr != nil {
			t.Errorf("restoring the notification settings to %q: %v", priorPreference, restoreErr)
		}
	})

	const noDelivery = "noDelivery"
	const eachMember = "eachMember"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// Destroy restores the preference recorded at adoption: read it back through the API.
		CheckDestroy: func(_ *terraform.State) error { return notificationSettingsAccPreference(string(priorPreference))(nil) },
		Steps: []resource.TestStep{
			// Step 1: the non-default value, read back through the API.
			{
				Config: hclNotificationSettings(noDelivery),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(notificationSettingsAccNode, "id", "settings"),
					resource.TestCheckResourceAttr(notificationSettingsAccNode, "default_group_delivery_preference", noDelivery),
					notificationSettingsAccPreference(noDelivery),
				),
			},
			// Step 2: idempotency.
			{
				Config:             hclNotificationSettings(noDelivery),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Step 3: update.
			{
				Config: hclNotificationSettings(eachMember),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(notificationSettingsAccNode, "default_group_delivery_preference", eachMember),
					notificationSettingsAccPreference(eachMember),
				),
			},
			// Step 4: back to the non-default value so the import step verifies it.
			{
				Config: hclNotificationSettings(noDelivery),
				Check:  notificationSettingsAccPreference(noDelivery),
			},
			// Step 5: import.
			{
				ResourceName:      notificationSettingsAccNode,
				ImportState:       true,
				ImportStateId:     "settings",
				ImportStateVerify: true,
			},
		},
	})
}

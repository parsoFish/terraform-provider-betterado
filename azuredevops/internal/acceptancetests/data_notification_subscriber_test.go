//go:build (all || data_notification_subscriber || resource_notification_subscriber) && !(exclude_data_notification_subscriber && exclude_resource_notification_subscriber)

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccNotificationSubscriber_dataSource reads the delivery settings of a
// throwaway team: first as the service defaults them, then after the resource
// changed them.
func TestAccNotificationSubscriber_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	email := fmt.Sprintf("%s@%s", name, notificationSubscriberAccEmailDomain)
	dataNode := "data.betterado_notification_subscriber.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriberRestored,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscriberData(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttrPair(dataNode, "subscriber_id", "betterado_team.test", "id"),
					checkNotificationSubscriberDataMatchesService(dataNode),
					resource.TestMatchResourceAttr(dataNode, "flags", regexpNotificationSubscriberTeamFlag),
				),
			},
			// The data source is read in the same apply that writes the settings,
			// and the service can still serve the old ones then. This step waits
			// until the service serves the new settings; the next one reads the
			// data source again and asserts on it.
			{
				Config: hclNotificationSubscriberDataAfterResource(name, email),
				Check:  checkNotificationSubscriberOnService("betterado_notification_subscriber.test", "preferredEmailAddress", email),
			},
			{
				Config: hclNotificationSubscriberDataAfterResource(name, email),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "delivery_preference", "preferredEmailAddress"),
					resource.TestCheckResourceAttr(dataNode, "preferred_email_address", email),
				),
			},
		},
	})
}

// checkNotificationSubscriberDataMatchesService compares the data source with what the
// service serves for the same subscriber, once that answer is the same on several reads.
// The settings a new team starts with are the service's to choose, so the answer is read
// here and not assumed.
func checkNotificationSubscriberDataMatchesService(dataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var previous string
		served, err := notificationSubscriberAccSettle(s, dataNode, func(sub *notificationapi.NotificationSubscriber) string {
			if sub == nil || sub.DeliveryPreference == nil {
				return "the service returned no delivery preference"
			}
			email := ""
			if sub.PreferredEmailAddress != nil {
				email = *sub.PreferredEmailAddress
			}
			current := string(*sub.DeliveryPreference) + "|" + email
			defer func() { previous = current }()
			if current != previous {
				return fmt.Sprintf("the answer changed from %q to %q", previous, current)
			}
			return ""
		})
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[dataNode].Primary.Attributes
		if got, want := attrs["delivery_preference"], string(*served.DeliveryPreference); got != want {
			return fmt.Errorf("data source delivery_preference is %q, the service serves %q", got, want)
		}
		wantEmail := ""
		if served.PreferredEmailAddress != nil {
			wantEmail = *served.PreferredEmailAddress
		}
		gotEmail, has := attrs["preferred_email_address"]
		if wantEmail == "" && has && gotEmail != "" {
			return fmt.Errorf("data source preferred_email_address is %q, the service serves none", gotEmail)
		}
		if wantEmail != "" && gotEmail != wantEmail {
			return fmt.Errorf("data source preferred_email_address is %q, the service serves %q", gotEmail, wantEmail)
		}
		return nil
	}
}

func hclNotificationSubscriberData(name string) string {
	return hclNotificationSubscriberTeamOnly(name) + `
data "betterado_notification_subscriber" "test" {
  subscriber_id = betterado_team.test.id
}
`
}

func hclNotificationSubscriberDataAfterResource(name, email string) string {
	return hclNotificationSubscriberTeamOnly(name) + fmt.Sprintf(`
resource "betterado_notification_subscriber" "test" {
  subscriber_id           = betterado_team.test.id
  delivery_preference     = "preferredEmailAddress"
  preferred_email_address = %[1]q
}

data "betterado_notification_subscriber" "test" {
  subscriber_id = betterado_notification_subscriber.test.id
}
`, email)
}

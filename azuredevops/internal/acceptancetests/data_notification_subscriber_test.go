//go:build (all || data_notification_subscriber || resource_notification_subscriber) && !(exclude_data_notification_subscriber && exclude_resource_notification_subscriber)

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
					resource.TestCheckResourceAttr(dataNode, "delivery_preference", "eachMember"),
					resource.TestCheckNoResourceAttr(dataNode, "preferred_email_address"),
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

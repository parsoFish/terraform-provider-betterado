//go:build (all || data_notification_event_types) && !exclude_data_notification_event_types

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// notificationEventTypesAccPublisher is the publisher of the build events.
const notificationEventTypesAccPublisher = "ms.vss-build.build-event-publisher"

// TestAccDataNotificationEventTypes_basic lists every event type, then those of one publisher,
// and compares the counts and the first entry with a direct API read. It writes nothing.
func TestAccDataNotificationEventTypes_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	all, err := clients.NotificationClient.ListEventTypes(context.Background(), notificationapi.ListEventTypesArgs{})
	if err != nil || all == nil || len(*all) == 0 {
		t.Fatalf("listing the event types: %v", err)
	}
	publisher := notificationEventTypesAccPublisher
	filtered, err := clients.NotificationClient.ListEventTypes(context.Background(), notificationapi.ListEventTypesArgs{PublisherId: &publisher})
	if err != nil || filtered == nil || len(*filtered) == 0 {
		t.Fatalf("listing the event types of %s: %v", publisher, err)
	}
	if len(*filtered) >= len(*all) {
		t.Fatalf("the publisher filter must narrow the list: %d of %d", len(*filtered), len(*all))
	}

	allNode := "data.betterado_notification_event_types.all"
	filteredNode := "data.betterado_notification_event_types.build"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_notification_event_types" "all" {}

data "betterado_notification_event_types" "build" {
  publisher_id = %q
}
`, publisher),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(allNode, "id", "all"),
					resource.TestCheckResourceAttr(allNode, "event_types.#", strconv.Itoa(len(*all))),
					resource.TestCheckResourceAttrSet(allNode, "event_types.0.id"),
					resource.TestCheckResourceAttrSet(allNode, "event_types.0.name"),
					resource.TestCheckResourceAttr(filteredNode, "id", publisher),
					resource.TestCheckResourceAttr(filteredNode, "publisher_id", publisher),
					resource.TestCheckResourceAttr(filteredNode, "event_types.#", strconv.Itoa(len(*filtered))),
					notificationEventTypesAccFirstMatches(filteredNode, *filtered, publisher),
				),
			},
		},
	})
}

// notificationEventTypesAccFirstMatches asserts the first listed event type against the API's.
func notificationEventTypesAccFirstMatches(node string, want []notificationapi.NotificationEventType, publisher string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not in state", node)
		}
		first := want[0]
		if first.Id == nil || first.Name == nil {
			return fmt.Errorf("the API returned an event type without id or name")
		}
		if got := rs.Primary.Attributes["event_types.0.id"]; got != *first.Id {
			return fmt.Errorf("event_types.0.id = %q, API says %q", got, *first.Id)
		}
		if got := rs.Primary.Attributes["event_types.0.name"]; got != *first.Name {
			return fmt.Errorf("event_types.0.name = %q, API says %q", got, *first.Name)
		}
		if got := rs.Primary.Attributes["event_types.0.publisher_id"]; got != publisher {
			return fmt.Errorf("event_types.0.publisher_id = %q, want %q", got, publisher)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-notification-event-types",
			fmt.Sprintf("%s/_apis/notification/EventTypes?publisherId=%s&api-version=7.1-preview.1", orgURL, publisher), want)
		return nil
	}
}

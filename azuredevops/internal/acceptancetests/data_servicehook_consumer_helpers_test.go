//go:build (all || data_servicehook_consumer || data_servicehook_consumers || data_servicehook_consumer_action || data_servicehook_consumer_actions) && !exclude_data_servicehook_consumer

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// hooksConsumerAPIURL is the REST address a consumer data source reads, for
// the live evidence the acceptance tests record.
func hooksConsumerAPIURL(suffix string) string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/hooks/consumers" + suffix + "?api-version=7.1"
}

func hooksConsumerClients() (*client.AggregatedClient, error) {
	return testutils.GetDirectClient()
}

// hooksConsumerAttrCount returns the numeric value of a `<prefix>.#` attribute.
func hooksConsumerAttrCount(s *terraform.State, node, key string) (int, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return 0, fmt.Errorf("%s not in state", node)
	}
	raw, ok := res.Primary.Attributes[key]
	if !ok {
		return 0, fmt.Errorf("%s has no attribute %s", node, key)
	}
	return strconv.Atoi(raw)
}

// itoa formats a count for TestCheckResourceAttr.
func hooksConsumerItoa(n int) string { return strconv.Itoa(n) }

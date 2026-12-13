//go:build (all || data_servicehook_consumer || data_servicehook_consumers || data_servicehook_consumer_action || data_servicehook_consumer_actions) && !exclude_data_servicehook_consumer

package acceptancetests

import (
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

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

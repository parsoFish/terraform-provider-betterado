//go:build (all || data_check_azure_monitor) && !exclude_data_check_azure_monitor

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccDataCheckAzureMonitor_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	endpointName := testutils.GenerateResourceName()
	armName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	displayName := testutils.GenerateResourceName()
	res := "betterado_check_azure_monitor.test"
	data := "data.betterado_check_azure_monitor.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTaskLiveDestroyed("betterado_check_azure_monitor"),
		Steps: []resource.TestStep{{
			Config: hclCheckAzureMonitor(projectID, endpointName, armName, groupName, displayName, 1) + fmt.Sprintf(`
data "betterado_check_azure_monitor" "test" {
  project_id = %q
  id         = betterado_check_azure_monitor.test.id
}
`, projectID),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(data, "id", res, "id"),
				resource.TestCheckResourceAttr(data, "display_name", displayName),
				resource.TestCheckResourceAttrPair(data, "azure_service_connection_id", "betterado_serviceendpoint_azurerm.arm", "id"),
				resource.TestCheckResourceAttr(data, "resource_group_name", "rg-fabrikam"),
				resource.TestCheckResourceAttr(data, "filter_type", "resource"),
				resource.TestCheckResourceAttr(data, "filter_resource", "vm-contoso-01"),
				resource.TestCheckResourceAttr(data, "severity.#", "2"),
				resource.TestCheckTypeSetElemAttr(data, "severity.*", "Sev0"),
				resource.TestCheckTypeSetElemAttr(data, "severity.*", "Sev1"),
				resource.TestCheckResourceAttr(data, "time_range", "7d"),
				resource.TestCheckResourceAttr(data, "alert_state.#", "3"),
				resource.TestCheckResourceAttr(data, "monitor_condition.#", "2"),
				resource.TestCheckResourceAttr(data, "variable_group_name", groupName),
				resource.TestCheckResourceAttr(data, "retry_interval", "20"),
				resource.TestCheckResourceAttr(data, "timeout", "200"),
				resource.TestCheckResourceAttrPair(data, "version", res, "version"),
			),
		}},
	})
}

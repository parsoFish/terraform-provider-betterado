//go:build (all || data_agent_pool_maintenance_definitions) && !exclude_data_agent_pool_maintenance_definitions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclAgentPoolMaintenanceDefinitionsDataSource(poolName string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = %q
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

data "betterado_agent_pool_maintenance_definitions" "test" {
  pool_id = betterado_agent_pool.test.id
}
`, poolName)
}

// TestAccAgentPoolMaintenanceDefinitionsDataSource_basic lists the maintenance
// definitions of a pool the test creates and compares them with the service.
func TestAccAgentPoolMaintenanceDefinitionsDataSource_basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_pool_maintenance_definitions.test"
	poolNode := "betterado_agent_pool.test"
	config := hclAgentPoolMaintenanceDefinitionsDataSource(poolName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "pool_id", poolNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "id", poolNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "definitions.#"),
					checkAgentPoolMaintenanceDefinitionsMatchTheService(tfNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkAgentPoolMaintenanceDefinitionsMatchTheService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		var poolID int
		if _, err := fmt.Sscanf(res.Primary.Attributes["pool_id"], "%d", &poolID); err != nil {
			return fmt.Errorf("pool_id %q is not a number: %w", res.Primary.Attributes["pool_id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		defs, err := clients.TaskAgentOrgExtrasClient.GetMaintenanceDefinitions(context.Background(), poolID)
		if err != nil {
			return fmt.Errorf("reading the maintenance definitions of pool %d: %w", poolID, err)
		}
		if got, want := res.Primary.Attributes["definitions.#"], fmt.Sprint(len(defs)); got != want {
			return fmt.Errorf("definitions.# is %s, the service reports %s", got, want)
		}
		for i, def := range defs {
			if def.Id == nil || res.Primary.Attributes[fmt.Sprintf("definitions.%d.id", i)] != fmt.Sprint(*def.Id) {
				return fmt.Errorf("definitions.%d.id does not match the service", i)
			}
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-pool-maintenance-definitions",
			fmt.Sprintf("%s/_apis/distributedtask/pools/%d/maintenancedefinitions?api-version=7.1-preview.1", orgURL, poolID), defs)
		return nil
	}
}

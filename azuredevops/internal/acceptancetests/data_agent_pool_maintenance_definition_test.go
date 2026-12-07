//go:build (all || resource_agent_pool_maintenance_definition || data_agent_pool_maintenance_definition) && !exclude_data_agent_pool_maintenance_definition

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccAgentPoolMaintenanceDefinitionDataSource_basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	resourceNode := "betterado_agent_pool_maintenance_definition.test"
	bySole := "data.betterado_agent_pool_maintenance_definition.sole"
	byID := "data.betterado_agent_pool_maintenance_definition.by_id"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentPoolMaintenanceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataAgentPoolMaintenanceDefinition(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(bySole, "id", resourceNode, "id"),
					resource.TestCheckResourceAttrPair(bySole, "definition_id", resourceNode, "definition_id"),
					resource.TestCheckResourceAttrPair(byID, "id", resourceNode, "id"),
					resource.TestCheckResourceAttr(bySole, "enabled", "true"),
					resource.TestCheckResourceAttr(bySole, "job_timeout_in_minutes", "45"),
					resource.TestCheckResourceAttr(bySole, "max_concurrent_agents_percentage", "25"),
					resource.TestCheckResourceAttr(bySole, "working_directory_expiration_in_days", "7"),
					resource.TestCheckResourceAttr(bySole, "number_of_history_records_to_keep", "5"),
					resource.TestCheckResourceAttr(bySole, "days_to_build.#", "2"),
					resource.TestCheckTypeSetElemAttr(bySole, "days_to_build.*", "monday"),
					resource.TestCheckTypeSetElemAttr(bySole, "days_to_build.*", "friday"),
					resource.TestCheckResourceAttr(bySole, "start_hours", "3"),
					resource.TestCheckResourceAttr(bySole, "start_minutes", "30"),
					resource.TestCheckResourceAttr(bySole, "time_zone_id", "UTC"),
					resource.TestCheckResourceAttrPair(bySole, "schedule_job_id", resourceNode, "schedule_job_id"),
					resource.TestCheckResourceAttr(byID, "job_timeout_in_minutes", "45"),
				),
			},
		},
	})
}

func TestAccAgentPoolMaintenanceDefinitionDataSource_noDefinition(t *testing.T) {
	poolName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataAgentPoolWithoutMaintenanceDefinition(poolName),
				ExpectError: regexp.MustCompile(`has no maintenance definition`),
			},
		},
	})
}

func hclDataAgentPoolWithoutMaintenanceDefinition(poolName string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name = "%s"
}

data "betterado_agent_pool_maintenance_definition" "test" {
  pool_id = betterado_agent_pool.test.id
}
`, poolName)
}

func hclDataAgentPoolMaintenanceDefinition(poolName string) string {
	return hclAgentPoolMaintenanceDefinition(poolName, agentPoolMaintenanceFirst) + `
data "betterado_agent_pool_maintenance_definition" "sole" {
  pool_id = betterado_agent_pool_maintenance_definition.test.pool_id
}

data "betterado_agent_pool_maintenance_definition" "by_id" {
  pool_id       = betterado_agent_pool_maintenance_definition.test.pool_id
  definition_id = betterado_agent_pool_maintenance_definition.test.definition_id
}
`
}

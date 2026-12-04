//go:build (all || data_source_agent_pool) && !exclude_data_source_agent_pool

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccAgentPoolDataSource_basic(t *testing.T) {
	agentPoolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceAgentPoolBasic(agentPoolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", agentPoolName),
					resource.TestCheckResourceAttr(tfNode, "auto_provision", "false"),
					resource.TestCheckResourceAttr(tfNode, "auto_update", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
					// the attributes added to the data source mirror the resource
					resource.TestCheckResourceAttrPair(tfNode, "pool_id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "auto_size", "betterado_agent_pool.test", "auto_size"),
					resource.TestCheckResourceAttrPair(tfNode, "options", "betterado_agent_pool.test", "options"),
					resource.TestCheckResourceAttrPair(tfNode, "created_on", "betterado_agent_pool.test", "created_on"),
					resource.TestCheckResourceAttrPair(tfNode, "scope", "betterado_agent_pool.test", "scope"),
					resource.TestCheckResourceAttrPair(tfNode, "owner.id", "betterado_agent_pool.test", "owner.id"),
					resource.TestCheckResourceAttrPair(tfNode, "created_by.id", "betterado_agent_pool.test", "created_by.id"),
					resource.TestCheckResourceAttrPair(tfNode, "created_by.display_name", "betterado_agent_pool.test", "created_by.display_name"),
					resource.TestCheckResourceAttr(tfNode, "is_hosted", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_legacy", "false"),
					resource.TestCheckResourceAttr(tfNode, "size", "0"),
					resource.TestCheckResourceAttrSet(tfNode, "properties.%"),
					resource.TestCheckNoResourceAttr(tfNode, "agent_cloud_id"),
				),
			},
			// Idempotency — no perpetual diff
			{
				Config:             hclDataSourceAgentPoolBasic(agentPoolName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccAgentPoolDataSource_byPoolID(t *testing.T) {
	agentPoolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_pool.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceAgentPoolByID(agentPoolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", agentPoolName),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
					resource.TestCheckResourceAttrPair(tfNode, "created_on", "betterado_agent_pool.test", "created_on"),
					// the single-pool GET omits autoSize; the lookup by id must still return it
					resource.TestCheckResourceAttrSet(tfNode, "auto_size"),
					resource.TestCheckResourceAttrPair(tfNode, "auto_size", "betterado_agent_pool.test", "auto_size"),
					resource.TestCheckResourceAttrPair(tfNode, "options", "betterado_agent_pool.test", "options"),
				),
			},
			{
				Config:             hclDataSourceAgentPoolByID(agentPoolName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccAgentPoolDataSource_nameAndPoolIDConflict(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataSourceAgentPoolBothKeys(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`one \(and only one\) of \[pool_id\]`),
			},
		},
	})
}

func hclDataSourceAgentPoolByID(name string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

data "betterado_agent_pool" "test" {
  pool_id = betterado_agent_pool.test.id
}
`, name)
}

func hclDataSourceAgentPoolBothKeys() string {
	return `
data "betterado_agent_pool" "test" {
  name    = "x"
  pool_id = 1
}
`
}

func hclDataSourceAgentPoolBasic(name string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

data "betterado_agent_pool" "test" {
  name = betterado_agent_pool.test.name
}

`, name)
}

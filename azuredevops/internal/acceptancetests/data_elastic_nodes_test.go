//go:build (all || data_elastic_nodes) && !exclude_data_elastic_nodes

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// taskagent23ElasticPoolIDEnv names an existing elastic pool whose nodes the opt-in test lists.
const taskagent23ElasticPoolIDEnv = "AZDO_TEST_ELASTIC_POOL_ID"

// TestAccElasticNodes_dataSource lists the nodes of a pool this test creates. A pool that is not
// an elastic pool has no nodes, so the list is served and empty; the populated list needs an
// Azure scale set and is covered by TestAccElasticNodes_dataSource_elasticPool.
func TestAccElasticNodes_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	dsNode := "data.betterado_elastic_nodes.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             taskagent23ElasticNodesPoolDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclElasticNodesDataSource(name, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "pool_id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttrPair(dsNode, "id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttr(dsNode, "nodes.#", "0"),
					taskagent23CaptureEvidence("acceptance-data-elastic-nodes", "_apis/distributedtask/elasticpools/{poolId}/nodes?api-version=7.1-preview.1",
						func(c *client.AggregatedClient) (interface{}, error) {
							return c.ElasticClient.GetElasticNodes(context.Background(), elastic.GetElasticNodesArgs{PoolId: converter.Int(1)})
						}),
				),
			},
			{
				Config:             hclElasticNodesDataSource(name, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclElasticNodesDataSource(name, `state = "idle"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsNode, "state", "idle"),
					resource.TestCheckResourceAttr(dsNode, "nodes.#", "0"),
				),
			},
		},
	})
}

// TestAccElasticNodes_dataSource_elasticPool reads the nodes of an existing elastic pool and
// compares them with the API. It needs an elastic pool backed by an Azure scale set.
func TestAccElasticNodes_dataSource_elasticPool(t *testing.T) {
	rawID := os.Getenv(taskagent23ElasticPoolIDEnv)
	if rawID == "" {
		t.Skipf("%s not set: needs an elastic pool backed by an Azure virtual machine scale set", taskagent23ElasticPoolIDEnv)
	}
	poolID, err := strconv.Atoi(rawID)
	if err != nil {
		t.Fatalf("%s=%q is not a pool id: %v", taskagent23ElasticPoolIDEnv, rawID, err)
	}
	dsNode := "data.betterado_elastic_nodes.test"
	config := fmt.Sprintf(`
data "betterado_elastic_nodes" "test" {
  pool_id = %d
}
`, poolID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					clients, err := getDirectClient()
					if err != nil {
						return fmt.Errorf("building direct client: %v", err)
					}
					nodes, err := clients.ElasticClient.GetElasticNodes(context.Background(), elastic.GetElasticNodesArgs{PoolId: &poolID})
					if err != nil {
						return fmt.Errorf("listing the nodes of pool %d: %v", poolID, err)
					}
					return resource.TestCheckResourceAttr(dsNode, "nodes.#", strconv.Itoa(len(*nodes)))(s)
				},
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclElasticNodesDataSource(poolName, extra string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

data "betterado_elastic_nodes" "test" {
  pool_id = betterado_agent_pool.test.id
  %[2]s
}
`, poolName, extra)
}

func taskagent23ElasticNodesPoolDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client for destroy check: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_agent_pool" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("agent pool ID=%s cannot be parsed: %v", res.Primary.ID, err)
		}
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.TaskAgentClient.GetAgentPool(context.Background(), taskagent.GetAgentPoolArgs{PoolId: &id})
			if err == nil {
				return fmt.Errorf("agent pool ID %d should not exist", id)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up agent pool ID %d: %v", id, err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

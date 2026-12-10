//go:build (all || data_agents) && !exclude_data_agents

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// hclAgentsHostedPool lists the agents of the Microsoft-hosted pool, which the
// service populates in every organisation, with each filter argument in turn.
func hclAgentsHostedPool(missingName string) string {
	return fmt.Sprintf(`
data "betterado_agent_pool" "hosted" {
  name = "Hosted"
}

data "betterado_agents" "all" {
  pool_id = data.betterado_agent_pool.hosted.pool_id
}

data "betterado_agents" "named" {
  pool_id                        = data.betterado_agent_pool.hosted.pool_id
  agent_name                     = data.betterado_agents.all.agents[0].name
  include_capabilities           = true
  include_assigned_request       = true
  include_last_completed_request = true
  property_filters               = ["Region"]
}

data "betterado_agents" "with_demand" {
  pool_id = data.betterado_agent_pool.hosted.pool_id
  demands = ["Agent.Name"]
}

data "betterado_agents" "unsatisfiable_demand" {
  pool_id = data.betterado_agent_pool.hosted.pool_id
  demands = ["%[1]s"]
}

data "betterado_agents" "unknown_name" {
  pool_id    = data.betterado_agent_pool.hosted.pool_id
  agent_name = "%[1]s"
}
`, missingName)
}

func TestAccAgentsDataSource_hostedPool(t *testing.T) {
	missing := testutils.GenerateResourceName()
	all := "data.betterado_agents.all"
	named := "data.betterado_agents.named"

	config := hclAgentsHostedPool(missing)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "id", "data.betterado_agent_pool.hosted", "pool_id"),
					resource.TestCheckResourceAttrSet(all, "agents.0.id"),
					resource.TestCheckResourceAttrSet(all, "agents.0.name"),
					resource.TestCheckResourceAttrSet(all, "agents.0.version"),
					resource.TestCheckResourceAttrSet(all, "agents.0.status"),
					resource.TestCheckResourceAttrSet(all, "agents.0.enabled"),
					resource.TestCheckResourceAttrSet(all, "agents.0.created_on"),
					// capabilities are returned only on request
					resource.TestCheckNoResourceAttr(all, "agents.0.system_capabilities.%"),

					// agent_name narrows the list to one agent; include_capabilities adds its capabilities
					resource.TestCheckResourceAttr(named, "agents.#", "1"),
					resource.TestCheckResourceAttrPair(named, "agents.0.id", all, "agents.0.id"),
					resource.TestCheckResourceAttrPair(named, "agents.0.name", all, "agents.0.name"),
					resource.TestCheckResourceAttrSet(named, "agents.0.system_capabilities.%"),
					resource.TestCheckResourceAttrPair(named, "agents.0.system_capabilities.Agent.Name", named, "agents.0.name"),

					// demands keep the agents that can satisfy them and drop the rest
					resource.TestCheckResourceAttrSet("data.betterado_agents.with_demand", "agents.#"),
					resource.TestCheckResourceAttrPair("data.betterado_agents.with_demand", "agents.0.id", all, "agents.0.id"),
					resource.TestCheckResourceAttr("data.betterado_agents.unsatisfiable_demand", "agents.#", "0"),
					resource.TestCheckResourceAttr("data.betterado_agents.unknown_name", "agents.#", "0"),

					agentsCheckHostedPoolAgainstAPI(all, named),
				),
			},
			// Idempotency: no perpetual diff
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccAgentsDataSource_emptyPool(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	config := fmt.Sprintf(`
resource "betterado_agent_pool" "pool" {
  name           = "%s"
  auto_provision = false
  auto_update    = false
}

data "betterado_agents" "pool" {
  pool_id = betterado_agent_pool.pool.id
}
`, poolName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             agentsCheckPoolDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_agents.pool", "id", "betterado_agent_pool.pool", "id"),
					resource.TestCheckResourceAttr("data.betterado_agents.pool", "agents.#", "0"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// agentsCheckHostedPoolAgainstAPI compares the data source with a direct GET of
// the pool's agents and captures that response as live evidence.
func agentsCheckHostedPoolAgainstAPI(allNode, namedNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[allNode]
		if !ok {
			return fmt.Errorf("%s not found in state", allNode)
		}
		poolID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("pool id %q is not a number: %v", res.Primary.ID, err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		agents, err := clients.TaskAgentClient.GetAgents(context.Background(), taskagent.GetAgentsArgs{PoolId: &poolID})
		if err != nil {
			return fmt.Errorf("listing agents of pool %d: %v", poolID, err)
		}
		if agents == nil || len(*agents) == 0 {
			return fmt.Errorf("API returned no agents for pool %d", poolID)
		}
		if got, want := res.Primary.Attributes["agents.#"], strconv.Itoa(len(*agents)); got != want {
			return fmt.Errorf("agents.# = %s, API returned %s", got, want)
		}
		first := (*agents)[0]
		if first.Name == nil || res.Primary.Attributes["agents.0.name"] != *first.Name {
			return fmt.Errorf("agents.0.name = %q, API returned %v", res.Primary.Attributes["agents.0.name"], first.Name)
		}
		if first.Id == nil || res.Primary.Attributes["agents.0.id"] != strconv.Itoa(*first.Id) {
			return fmt.Errorf("agents.0.id = %q, API returned %v", res.Primary.Attributes["agents.0.id"], first.Id)
		}

		withCaps := true
		named, err := clients.TaskAgentClient.GetAgents(context.Background(), taskagent.GetAgentsArgs{
			PoolId: &poolID, AgentName: first.Name, IncludeCapabilities: &withCaps,
		})
		if err != nil || named == nil || len(*named) != 1 {
			return fmt.Errorf("looking up agent %v with capabilities: %v", first.Name, err)
		}
		if (*named)[0].SystemCapabilities == nil {
			return fmt.Errorf("API returned no system capabilities for agent %v", first.Name)
		}
		if _, ok := s.RootModule().Resources[namedNode]; !ok {
			return fmt.Errorf("%s not found in state", namedNode)
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/pools/%d/agents?api-version=7.1", orgURL, poolID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-agents", url, agents)
		return nil
	}
}

// agentsCheckPoolDestroyed verifies the pool created by a test is gone.
func agentsCheckPoolDestroyed(s *terraform.State) error {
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
			return fmt.Errorf("Agent Pool ID=%s cannot be parsed: %v", res.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			_, err := clients.TaskAgentClient.GetAgentPool(context.Background(), taskagent.GetAgentPoolArgs{PoolId: &id})
			if err == nil {
				return fmt.Errorf("Agent Pool ID %d should not exist", id)
			}
			if !utils.ResponseWasNotFound(err) {
				return fmt.Errorf("looking up Agent Pool ID %d: %v", id, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

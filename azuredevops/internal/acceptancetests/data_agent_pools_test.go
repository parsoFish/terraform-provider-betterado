//go:build (all || data_source_agent_pools) && !exclude_data_source_agent_pools

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Verifies that the following sequence of events occurs without error:
//
//	(1) TF can create agent pools (framework resource)
//	(2) A data source is added to the configuration, and that data source can find the created pools
func TestAccAgentPoolsDataSource_Basic(t *testing.T) {
	agentPoolName := testutils.GenerateResourceName()
	agentPool1Name := agentPoolName + "_1"
	agentPool2Name := agentPoolName + "_2"

	createAgent1 := testutils.HclAgentPoolResourceAppendPoolNameToResourceName(agentPool1Name)
	createAgent2 := testutils.HclAgentPoolResourceAppendPoolNameToResourceName(agentPool2Name)
	agentPoolsData := testutils.HclAgentPoolsDataSource()
	createAgentPools := fmt.Sprintf("%s\n%s", createAgent1, createAgent2)

	tfNode := "data.betterado_agent_pools.pools"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             agentPoolsDSCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: createAgentPools,
			},
			{
				Config: agentPoolsData,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckNestedKeyExistsWithValue(tfNode, "name", agentPool1Name),
					testutils.CheckNestedKeyExistsWithValue(tfNode, "name", agentPool2Name),
				),
			},
			// Idempotency — no perpetual diff
			{
				Config:             agentPoolsData,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// The filters narrow the list to the pool the test created, and every
// attribute of a listed pool matches the resource that made it. The pool is
// given non-default values (options, auto_update) so a data source that read a
// default would fail.
func TestAccAgentPoolsDataSource_filters(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	pool := "betterado_agent_pool.test"
	byName := "data.betterado_agent_pools.by_name"
	byType := "data.betterado_agent_pools.by_type"
	byIDs := "data.betterado_agent_pools.by_ids"
	byAction := "data.betterado_agent_pools.by_action"
	byProps := "data.betterado_agent_pools.by_properties"
	config := agentPoolsDSFiltersConfig(poolName)

	listed := func(node string) []resource.TestCheckFunc {
		return []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "agent_pools.#", "1"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.id", pool, "id"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.name", poolName),
			resource.TestCheckResourceAttr(node, "agent_pools.0.pool_type", "automation"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.auto_update", "true"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.auto_provision", "false"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.options", "singleUseAgents"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.is_hosted", "false"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.is_legacy", "false"),
			resource.TestCheckResourceAttr(node, "agent_pools.0.size", "0"),
			resource.TestCheckResourceAttrSet(node, "agent_pools.0.auto_size"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.auto_size", pool, "auto_size"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.created_on", pool, "created_on"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.scope", pool, "scope"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.owner.id", pool, "owner.id"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.owner.display_name", pool, "owner.display_name"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.created_by.id", pool, "created_by.id"),
			resource.TestCheckResourceAttrPair(node, "agent_pools.0.created_by.display_name", pool, "created_by.display_name"),
			resource.TestCheckResourceAttrSet(node, "agent_pools.0.properties.%"),
			resource.TestCheckNoResourceAttr(node, "agent_pools.0.agent_cloud_id"),
			resource.TestCheckNoResourceAttr(node, "agent_pools.0.target_size"),
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             agentPoolsDSCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					append(
						append(append(append(listed(byName), listed(byIDs)...), listed(byAction)...), listed(byProps)...),
						// the pool is automation: asking for deployment pools finds none
						resource.TestCheckResourceAttr(byType, "agent_pools.#", "0"),
						agentPoolsDSCaptureEvidence(poolName),
					)...,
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

func TestAccAgentPoolsDataSource_poolTypeMatches(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	node := "data.betterado_agent_pools.by_type"
	config := fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = false
  auto_update    = true
  pool_type      = "automation"
}

data "betterado_agent_pools" "by_type" {
  name      = betterado_agent_pool.test.name
  pool_type = "Automation"
}
`, poolName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             agentPoolsDSCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "pool_type", "Automation"),
					resource.TestCheckResourceAttr(node, "agent_pools.#", "1"),
					resource.TestCheckResourceAttr(node, "agent_pools.0.name", poolName),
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

func TestAccAgentPoolsDataSource_rejectsBadFilters(t *testing.T) {
	cases := map[string]struct {
		config string
		expect string
	}{
		"pool_type": {
			config: `data "betterado_agent_pools" "bad" { pool_type = "hosted" }`,
			expect: `(?s)pool_type.*(automation|deployment)`,
		},
		"action_filter": {
			config: `data "betterado_agent_pools" "bad" { action_filter = "admin" }`,
			expect: `(?s)action_filter.*(none|manage|use)`,
		},
		"ids with name": {
			config: `data "betterado_agent_pools" "bad" {
  ids  = [1]
  name = "Default"
}`,
			expect: `(?s)ids.*(cannot be configured together|name)`,
		},
		"empty ids": {
			config: `data "betterado_agent_pools" "bad" { ids = [] }`,
			expect: `(?s)ids.*(at least|1)`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config:      tc.config,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(tc.expect),
					},
				},
			})
		})
	}
}

func agentPoolsDSFiltersConfig(poolName string) string {
	return fmt.Sprintf(`
resource "betterado_agent_pool" "test" {
  name           = "%s"
  auto_provision = false
  auto_update    = true
  pool_type      = "automation"
  options        = "singleUseAgents"
}

data "betterado_agent_pools" "by_name" {
  name = betterado_agent_pool.test.name
}

data "betterado_agent_pools" "by_type" {
  name      = betterado_agent_pool.test.name
  pool_type = "deployment"
}

data "betterado_agent_pools" "by_ids" {
  ids = [betterado_agent_pool.test.id]
}

data "betterado_agent_pools" "by_action" {
  name          = betterado_agent_pool.test.name
  action_filter = "manage"
}

data "betterado_agent_pools" "by_properties" {
  name       = betterado_agent_pool.test.name
  properties = ["System.Agent.Os"]
}
`, poolName)
}

// agentPoolsDSCaptureEvidence persists the list response for the created pool
// as live evidence. Best-effort: a capture failure never fails the test.
func agentPoolsDSCaptureEvidence(poolName string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		pools, err := clients.TaskAgentClient.GetAgentPools(context.Background(), taskagent.GetAgentPoolsArgs{PoolName: &poolName})
		if err != nil || pools == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/pools?poolName=%s&api-version=7.1", orgURL, poolName)
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-pools", url, pools)
		return nil
	}
}

func agentPoolsDSCheckDestroyed(s *terraform.State) error {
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
		// the service can still serve a deleted pool for a few seconds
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

//go:build (all || data_agent_queue) && !exclude_data_agent_queue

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
)

// TestAccAgentQueueDataSource_Basic reads the default "Azure Pipelines" hosted
// queue from the standing fixture project — no project creation required.
func TestAccAgentQueueDataSource_Basic(t *testing.T) {
	agentQueueName := "Azure Pipelines"
	tfNode := "data.betterado_agent_queue.queue"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclAgentQueueDataSourceBasic(agentQueueName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", agentQueueName),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "agent_pool_id"),
					resource.TestCheckResourceAttrSet(tfNode, "queue_id"),
					// The default queue points at the Microsoft-hosted pool.
					resource.TestCheckResourceAttr(tfNode, "pool_name", agentQueueName),
					resource.TestCheckResourceAttr(tfNode, "pool_is_hosted", "true"),
					resource.TestCheckResourceAttr(tfNode, "pool_is_legacy", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "pool_type"),
					resource.TestCheckResourceAttrSet(tfNode, "pool_scope"),
					captureAgentQueueEvidence(tfNode),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclAgentQueueDataSourceBasic(agentQueueName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccAgentQueueDataSource_byQueueID looks a queue up by id instead of by name and
// compares every attribute with the resource that created it.
func TestAccAgentQueueDataSource_byQueueID(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_queue.queue"
	resNode := "betterado_agent_queue.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueueDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAgentQueueDataSourceByQueueID(poolName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", resNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "queue_id", resNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttrPair(tfNode, "agent_pool_id", resNode, "agent_pool_id"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_name", resNode, "pool_name"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_is_hosted", resNode, "pool_is_hosted"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_is_legacy", resNode, "pool_is_legacy"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_type", resNode, "pool_type"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_options", resNode, "pool_options"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_scope", resNode, "pool_scope"),
					resource.TestCheckResourceAttrPair(tfNode, "pool_size", resNode, "pool_size"),
				),
			},
			{
				Config:             hclAgentQueueDataSourceByQueueID(poolName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccAgentQueueDataSource_nameAndQueueIDConflict: exactly one lookup key is accepted.
func TestAccAgentQueueDataSource_nameAndQueueIDConflict(t *testing.T) {
	exactlyOne := regexp.MustCompile(`Exactly one of these attributes must be configured`)
	both := fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_agent_queue" "queue" {
  project_id = data.betterado_project.fixture.id
  name       = "Azure Pipelines"
  queue_id   = 1
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: both, PlanOnly: true, ExpectError: exactlyOne},
		},
	})
}

// hclAgentQueueDataSourceByQueueID creates a queue and reads it back by its id.
func hclAgentQueueDataSourceByQueueID(poolName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_agent_pool" "test" {
  name           = %[1]q
  auto_provision = false
  auto_update    = false
  pool_type      = "automation"
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.fixture.id
  agent_pool_id = betterado_agent_pool.test.id
}

data "betterado_agent_queue" "queue" {
  project_id = data.betterado_project.fixture.id
  queue_id   = betterado_agent_queue.test.id
}
`, poolName, SharedFixtureProjectName)
}

// hclAgentQueueDataSourceBasic uses the standing fixture project so no project is created.
func hclAgentQueueDataSourceBasic(queueName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_agent_queue" "queue" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}
`, queueName, SharedFixtureProjectName)
}

// captureAgentQueueEvidence performs a real live API GET and writes forge demo
// live-evidence to .forge/live-evidence/acceptance-data-agent-queue.json (AC3).
// Best-effort: never fails the test.
func captureAgentQueueEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		queueIDStr := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		queueID, err := strconv.Atoi(queueIDStr)
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		queue, err := clients.TaskAgentClient.GetAgentQueue(context.Background(), taskagent.GetAgentQueueArgs{
			QueueId: &queueID,
			Project: &projectID,
		})
		if err != nil || queue == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/queues/%s?api-version=7.1", orgURL, projectID, queueIDStr)
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-queue", url, queue)
		return nil
	}
}

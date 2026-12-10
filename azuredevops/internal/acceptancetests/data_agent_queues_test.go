//go:build (all || data_agent_queues) && !exclude_data_agent_queues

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

const agentQueuesHostedQueueName = "Azure Pipelines"

// agentQueuesSteps is the shared shape of every filter test: apply and assert, then the
// same config again must plan empty.
func agentQueuesSteps(config string, check resource.TestCheckFunc) []resource.TestStep {
	return []resource.TestStep{
		{Config: config, Check: check},
		{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
	}
}

// TestAccAgentQueuesDataSource_Basic lists every queue of the shared project with no
// filter and finds the queue the test created next to the built-in hosted one.
func TestAccAgentQueuesDataSource_Basic(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_queues.all"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueuesDestroyed,
		Steps: agentQueuesSteps(hclAgentQueuesDataSource(poolName, ""), resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.fixture", "id"),
			resource.TestCheckResourceAttrSet(tfNode, "queues.#"),
			checkAgentQueuesContains(tfNode, agentQueuesHostedQueueName, "", true),
			checkAgentQueuesContains(tfNode, poolName, "betterado_agent_queue.test", false),
			checkAgentQueuesEvidence(tfNode),
		)),
	})
}

// TestAccAgentQueuesDataSource_queueIDs narrows the list to two queue ids.
func TestAccAgentQueuesDataSource_queueIDs(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_queues.filtered"
	filter := `queue_ids = [data.betterado_agent_queue.hosted.queue_id, betterado_agent_queue.test.id]`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueuesDestroyed,
		Steps: agentQueuesSteps(hclAgentQueuesDataSource(poolName, filter), resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "queues.#", "2"),
			resource.TestCheckResourceAttr(tfNode, "queue_ids.#", "2"),
			checkAgentQueuesContains(tfNode, agentQueuesHostedQueueName, "", true),
			checkAgentQueuesContains(tfNode, poolName, "betterado_agent_queue.test", false),
		)),
	})
}

// TestAccAgentQueuesDataSource_queueNames narrows the list to two queue names.
func TestAccAgentQueuesDataSource_queueNames(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_queues.filtered"
	filter := fmt.Sprintf(`queue_names = [%q, betterado_agent_pool.test.name]`, agentQueuesHostedQueueName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueuesDestroyed,
		Steps: agentQueuesSteps(hclAgentQueuesDataSource(poolName, filter), resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "queues.#", "2"),
			resource.TestCheckResourceAttr(tfNode, "queue_names.#", "2"),
			checkAgentQueuesContains(tfNode, agentQueuesHostedQueueName, "", true),
			checkAgentQueuesContains(tfNode, poolName, "betterado_agent_queue.test", false),
		)),
	})
}

// TestAccAgentQueuesDataSource_poolIDs returns only the queue that points at the pool.
func TestAccAgentQueuesDataSource_poolIDs(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_queues.filtered"
	filter := `pool_ids = [betterado_agent_pool.test.id]`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueuesDestroyed,
		Steps: agentQueuesSteps(hclAgentQueuesDataSource(poolName, filter), resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "queues.#", "1"),
			resource.TestCheckResourceAttr(tfNode, "pool_ids.#", "1"),
			checkAgentQueuesContains(tfNode, poolName, "betterado_agent_queue.test", false),
		)),
	})
}

// TestAccAgentQueuesDataSource_actionFilter sends each documented action_filter value
// together with a queue id filter. The identity running the test manages and uses every
// queue, so each filter still returns the queue.
func TestAccAgentQueuesDataSource_actionFilter(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "data.betterado_agent_queues.filtered"
	configFor := func(action string) string {
		filter := fmt.Sprintf("queue_ids = [betterado_agent_queue.test.id]\n  action_filter = %q", action)
		return hclAgentQueuesDataSource(poolName, filter)
	}
	check := func(action string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "action_filter", action),
			resource.TestCheckResourceAttr(tfNode, "queues.#", "1"),
			checkAgentQueuesContains(tfNode, poolName, "betterado_agent_queue.test", false),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueuesDestroyed,
		Steps: []resource.TestStep{
			{Config: configFor("use"), Check: check("use")},
			{Config: configFor("use"), PlanOnly: true, ExpectNonEmptyPlan: false},
			// An update step: the filter changes, the list does not.
			{Config: configFor("manage"), Check: check("manage")},
			{Config: configFor("none"), Check: check("none")},
		},
	})
}

// TestAccAgentQueuesDataSource_rejectsInvalidConfig: the service refuses two list filters
// at once, and an unknown action_filter is not a documented value.
func TestAccAgentQueuesDataSource_rejectsInvalidConfig(t *testing.T) {
	config := func(filter string) string {
		return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_agent_queues" "bad" {
  project_id = data.betterado_project.fixture.id
  %[2]s
}
`, SharedFixtureProjectName, filter)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config("queue_ids = [1]\n  queue_names = [\"a\"]"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)queue_ids.*queue_names|Invalid Attribute Combination`),
			},
			{
				Config:      config(`action_filter = "admin"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`action_filter`),
			},
		},
	})
}

// hclAgentQueuesDataSource creates a pool and a queue in the shared project. With no
// filter it declares the unfiltered data source "all", otherwise the data source
// "filtered" with the given filter lines.
func hclAgentQueuesDataSource(poolName, filter string) string {
	node := "filtered"
	if filter == "" {
		node = "all"
	}
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_agent_queue" "hosted" {
  project_id = data.betterado_project.fixture.id
  name       = %[3]q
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

data "betterado_agent_queues" %[4]q {
  project_id = data.betterado_project.fixture.id
  %[5]s

  depends_on = [betterado_agent_queue.test]
}
`, poolName, SharedFixtureProjectName, agentQueuesHostedQueueName, node, filter)
}

// checkAgentQueuesContains finds the queue called name in the data source's list. When
// resNode is set the entry is compared with that betterado_agent_queue resource; when
// hosted is true the entry must point at the Microsoft-hosted pool.
func checkAgentQueuesContains(tfNode, name, resNode string, hosted bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		attrs := ds.Primary.Attributes
		count, err := strconv.Atoi(attrs["queues.#"])
		if err != nil {
			return fmt.Errorf("%s has no queues.#: %v", tfNode, err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("queues.%d.", i)
			if attrs[prefix+"name"] != name {
				continue
			}
			for _, key := range []string{"id", "project_id", "agent_pool_id", "pool_name", "pool_type", "pool_scope"} {
				if attrs[prefix+key] == "" {
					return fmt.Errorf("%s%s is empty for queue %q", prefix, key, name)
				}
			}
			if got := attrs[prefix+"pool_is_hosted"]; hosted && got != "true" {
				return fmt.Errorf("queue %q: pool_is_hosted = %q, want true", name, got)
			}
			if resNode == "" {
				return nil
			}
			res, ok := s.RootModule().Resources[resNode]
			if !ok {
				return fmt.Errorf("%s not found in state", resNode)
			}
			want := map[string]string{
				"id":             res.Primary.ID,
				"project_id":     res.Primary.Attributes["project_id"],
				"agent_pool_id":  res.Primary.Attributes["agent_pool_id"],
				"pool_name":      res.Primary.Attributes["pool_name"],
				"pool_is_hosted": res.Primary.Attributes["pool_is_hosted"],
				"pool_is_legacy": res.Primary.Attributes["pool_is_legacy"],
				"pool_type":      res.Primary.Attributes["pool_type"],
				"pool_scope":     res.Primary.Attributes["pool_scope"],
			}
			for key, w := range want {
				if got := attrs[prefix+key]; got != w {
					return fmt.Errorf("queue %q: %s = %q, resource has %q", name, key, got, w)
				}
			}
			return nil
		}
		return fmt.Errorf("%s lists no queue named %q (%d queues)", tfNode, name, count)
	}
}

// checkAgentQueuesDestroyed asks the service for each queue the test created and fails
// while one is still there: the service can serve a deleted queue for a few seconds.
func checkAgentQueuesDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client for destroy check: %v", err)
	}
	for addr, res := range s.RootModule().Resources {
		// The data source betterado_agent_queue shares the type name and stays in the
		// organisation: only the managed resource is expected to be gone.
		if res.Type != "betterado_agent_queue" || strings.HasPrefix(addr, "data.") {
			continue
		}
		queueID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("agent queue ID=%s cannot be parsed: %v", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.TaskAgentClient.GetAgentQueue(context.Background(), taskagent.GetAgentQueueArgs{
				QueueId: &queueID, Project: &projectID,
			})
			if getErr == nil {
				return fmt.Errorf("agent queue %d should not exist", queueID)
			}
			if !utils.ResponseWasNotFound(getErr) {
				return fmt.Errorf("checking agent queue %d: %v", queueID, getErr)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkAgentQueuesEvidence performs the real list GET and writes the response to
// .forge/live-evidence. Best-effort: never fails the test.
func checkAgentQueuesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		queues, err := clients.TaskAgentClient.GetAgentQueues(context.Background(), taskagent.GetAgentQueuesArgs{Project: &projectID})
		if err != nil || queues == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/queues?api-version=7.1-preview.1", orgURL, projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-queues", url, queues)
		return nil
	}
}

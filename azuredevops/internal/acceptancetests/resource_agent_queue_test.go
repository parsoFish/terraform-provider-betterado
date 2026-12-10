//go:build (all || resource_agent_queue) && !exclude_resource_agent_queue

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccAgentQueue_basedOnPool creates an agent pool and wires it to a queue
// in the standing fixture project (no project creation). authorize_pipelines is
// left unset (the queue is created unauthorized), then switched on in place.
func TestAccAgentQueue_basedOnPool(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_queue.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueueDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAgentQueueBasedOnPool(poolName, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "agent_pool_id"),
					resource.TestCheckResourceAttrPair(tfNode, "agent_pool_id", "betterado_agent_pool.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "name", poolName),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "authorize_pipelines", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_name", poolName),
					resource.TestCheckResourceAttr(tfNode, "pool_is_hosted", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_is_legacy", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
					resource.TestCheckResourceAttrSet(tfNode, "pool_options"),
					resource.TestCheckResourceAttrSet(tfNode, "pool_scope"),
					resource.TestCheckResourceAttr(tfNode, "pool_size", "0"),
					captureAgentQueueResourceEvidence(tfNode),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclAgentQueueBasedOnPool(poolName, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// authorize_pipelines changes in place.
			{
				Config: hclAgentQueueBasedOnPool(poolName, "authorize_pipelines = true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "authorize_pipelines", "true"),
					checkAgentQueueAuthorizedInAPI(tfNode, true),
				),
			},
			{
				Config:             hclAgentQueueBasedOnPool(poolName, "authorize_pipelines = true"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccAgentQueue_byName creates a queue by name only (no agent pool given).
// The queue is created authorized for all pipelines, a non-default value, then
// authorization is withdrawn in place.
func TestAccAgentQueue_byName(t *testing.T) {
	queueName := testutils.GenerateResourceName()
	tfNode := "betterado_agent_queue.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueueDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAgentQueueByName(queueName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", queueName),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "authorize_pipelines", "true"),
					checkAgentQueueAuthorizedInAPI(tfNode, true),
					resource.TestCheckResourceAttrSet(tfNode, "agent_pool_id"),
					resource.TestCheckResourceAttr(tfNode, "pool_name", queueName),
					resource.TestCheckResourceAttr(tfNode, "pool_is_hosted", "false"),
					resource.TestCheckResourceAttr(tfNode, "pool_type", "automation"),
					captureAgentQueueResourceEvidence(tfNode),
				),
			},
			{
				Config:             hclAgentQueueByName(queueName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclAgentQueueByName(queueName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "authorize_pipelines", "false"),
					checkAgentQueueAuthorizedInAPI(tfNode, false),
				),
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccAgentQueue_nameAndPoolConflict: name and agent_pool_id are mutually
// exclusive, and one of them is required. Literal values are rejected at plan time;
// a pool created in the same apply (unknown at plan time) is rejected when Terraform
// validates the configuration again at apply, before any queue exists.
func TestAccAgentQueue_nameAndPoolConflict(t *testing.T) {
	poolName := testutils.GenerateResourceName()
	exactlyOne := regexp.MustCompile(`Exactly one of these attributes must be configured`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentQueueDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclAgentQueueBothLiteral(),
				PlanOnly:    true,
				ExpectError: exactlyOne,
			},
			{
				Config:      hclAgentQueueBasedOnPool(poolName, fmt.Sprintf("name = %q", poolName)),
				ExpectError: exactlyOne,
			},
			{
				Config:      hclAgentQueueNeither(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			// A valid last configuration: the test's final destroy validates it, and the
			// pool left behind by the rejected apply is removed here.
			{
				Config: hclAgentQueueProjectOnly(),
			},
		},
	})
}

// hclAgentQueueBasedOnPool uses the standing fixture project so no project is created.
// extra is spliced into the queue block.
func hclAgentQueueBasedOnPool(poolName, extra string) string {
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
  %[3]s
}
`, poolName, SharedFixtureProjectName, extra)
}

func hclAgentQueueByName(queueName string, authorize bool) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_agent_queue" "test" {
  project_id          = data.betterado_project.fixture.id
  name                = %[1]q
  authorize_pipelines = %[3]t
}
`, queueName, SharedFixtureProjectName, authorize)
}

func hclAgentQueueBothLiteral() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_agent_queue" "test" {
  project_id    = data.betterado_project.fixture.id
  name          = "conflicting"
  agent_pool_id = 1
}
`, SharedFixtureProjectName)
}

func hclAgentQueueProjectOnly() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}
`, SharedFixtureProjectName)
}

func hclAgentQueueNeither() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_agent_queue" "test" {
  project_id = data.betterado_project.fixture.id
}
`, SharedFixtureProjectName)
}

// checkAgentQueueAuthorizedInAPI reads the queue's pipeline permissions straight
// from the service and compares the all-pipelines authorization with want.
func checkAgentQueueAuthorizedInAPI(tfNode string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		projectID := res.Primary.Attributes["project_id"]
		resType, resID := "queue", res.Primary.ID
		perms, err := clients.PipelinePermissionsClient.GetPipelinePermissionsForResource(context.Background(),
			pipelinepermissions.GetPipelinePermissionsForResourceArgs{
				Project: &projectID, ResourceType: &resType, ResourceId: &resID,
			})
		if err != nil {
			return fmt.Errorf("reading pipeline permissions of queue %s: %v", resID, err)
		}
		got := perms != nil && perms.AllPipelines != nil && perms.AllPipelines.Authorized != nil && *perms.AllPipelines.Authorized
		if got != want {
			return fmt.Errorf("queue %s: all-pipelines authorization is %t in the service, want %t", resID, got, want)
		}
		return nil
	}
}

// checkAgentQueueDestroyed asks the service for each queue of the test and fails
// while it is still there. The service can serve a deleted queue for a few seconds.
func checkAgentQueueDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client for destroy check: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_agent_queue" {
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

// captureAgentQueueResourceEvidence performs a real live API GET of the created
// queue and writes it to .forge/live-evidence/acceptance-resource-agent-queue.json.
// Best-effort: never fails the test.
func captureAgentQueueResourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		queueID, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		queue, err := clients.TaskAgentClient.GetAgentQueue(context.Background(), taskagent.GetAgentQueueArgs{
			QueueId: &queueID, Project: &projectID,
		})
		if err != nil || queue == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/distributedtask/queues/%d?api-version=7.1", orgURL, projectID, queueID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-agent-queue", url, queue)
		return nil
	}
}

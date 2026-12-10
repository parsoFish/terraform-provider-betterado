//go:build (all || resource_agent_cloud) && !exclude_resource_agent_cloud

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// agentCloudTypeEnv optionally names the agent cloud type the test creates a
// cloud of; the service accepts any type name.
const (
	agentCloudTypeEnv     = "AZDO_TEST_AGENT_CLOUD_TYPE"
	agentCloudDefaultType = "betterado-acceptance-cloud"
)

func agentCloudLiveClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

func agentCloudTestType() string {
	if cloudType := os.Getenv(agentCloudTypeEnv); cloudType != "" {
		return cloudType
	}
	return agentCloudDefaultType
}

func hclAgentCloudResource(name, cloudType, extra string) string {
	return fmt.Sprintf(`
resource "betterado_agent_cloud" "test" {
  name = "%s"
  type = "%s"
%s
}
`, name, cloudType, extra)
}

func agentCloudLive(s *terraform.State, tfNode string) (*taskagent.TaskAgentCloud, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	id, err := strconv.Atoi(res.Primary.Attributes["agent_cloud_id"])
	if err != nil {
		return nil, fmt.Errorf("agent_cloud_id of %s is not an integer: %w", tfNode, err)
	}
	clients, err := agentCloudLiveClient()
	if err != nil {
		return nil, err
	}
	return clients.TaskAgentClient.GetAgentCloud(context.Background(), taskagent.GetAgentCloudArgs{AgentCloudId: &id})
}

// agentCloudLiveSettle bounds the wait for the service to serve what was written.
const (
	agentCloudLiveSettle   = 45 * time.Second
	agentCloudLiveInterval = 3 * time.Second
)

// checkAgentCloudLive reads the cloud straight from the API and asserts it. The
// service is eventually consistent after a write, so a read that does not yet
// show the write is retried until it does or the wait is over.
func checkAgentCloudLive(tfNode string, assert func(*taskagent.TaskAgentCloud) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		deadline := time.Now().Add(agentCloudLiveSettle)
		for {
			cloud, err := agentCloudLive(s, tfNode)
			if err == nil {
				err = assert(cloud)
			}
			if err == nil {
				orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				url := fmt.Sprintf("%s/_apis/distributedtask/agentclouds/%d?api-version=7.1-preview.1", orgURL, *cloud.AgentCloudId)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-agent-cloud", url, cloud)
				return nil
			}
			if !time.Now().Before(deadline) {
				return err
			}
			time.Sleep(agentCloudLiveInterval)
		}
	}
}

func agentCloudDeref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func checkAgentCloudDestroyed(s *terraform.State) error {
	clients, err := agentCloudLiveClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_agent_cloud" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.Attributes["agent_cloud_id"])
		if err != nil {
			return fmt.Errorf("agent_cloud_id of %s is not an integer: %w", res.Primary.ID, err)
		}
		if err := testutils.EventuallyGone(func() error {
			_, getErr := clients.TaskAgentClient.GetAgentCloud(context.Background(), taskagent.GetAgentCloudArgs{AgentCloudId: &id})
			if getErr == nil {
				return fmt.Errorf("agent cloud %d still exists", id)
			}
			if utils.ResponseWasNotFound(getErr) || utils.ResponseWasTypeKey(getErr, "TaskAgentCloudNotFoundException") {
				return nil
			}
			return getErr
		}); err != nil {
			return err
		}
	}
	return nil
}

func TestAccAgentCloud_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-b"
	tfNode := "betterado_agent_cloud.test"
	cloudType := agentCloudTestType()

	// endpoints renders the optional attributes; the parallelism endpoint can be left out.
	endpoints := func(host, secret string, withParallelism bool) string {
		out := fmt.Sprintf(`  acquire_agent_endpoint            = "https://%[1]s.example.invalid/acquire"
  release_agent_endpoint            = "https://%[1]s.example.invalid/release"
  get_agent_definition_endpoint     = "https://%[1]s.example.invalid/definitions"
  get_agent_request_status_endpoint = "https://%[1]s.example.invalid/status"
  acquisition_timeout               = 20
  max_parallelism                   = 3
  shared_secret                     = "%[2]s"
`, host, secret)
		if withParallelism {
			out += fmt.Sprintf("  get_account_parallelism_endpoint  = \"https://%s.example.invalid/parallelism\"\n", host)
		}
		return out
	}
	const secretOne, secretTwo = "one-shared-secret-0123456789", "two-shared-secret-0123456789"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentCloudDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAgentCloudResource(name, cloudType, endpoints("one", secretOne, true)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "type", cloudType),
					resource.TestCheckResourceAttr(tfNode, "acquire_agent_endpoint", "https://one.example.invalid/acquire"),
					resource.TestCheckResourceAttr(tfNode, "release_agent_endpoint", "https://one.example.invalid/release"),
					resource.TestCheckResourceAttr(tfNode, "get_agent_definition_endpoint", "https://one.example.invalid/definitions"),
					resource.TestCheckResourceAttr(tfNode, "get_agent_request_status_endpoint", "https://one.example.invalid/status"),
					resource.TestCheckResourceAttr(tfNode, "get_account_parallelism_endpoint", "https://one.example.invalid/parallelism"),
					resource.TestCheckResourceAttr(tfNode, "acquisition_timeout", "20"),
					resource.TestCheckResourceAttr(tfNode, "max_parallelism", "3"),
					resource.TestCheckResourceAttr(tfNode, "internal", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestMatchResourceAttr(tfNode, "agent_cloud_id", regexp.MustCompile(`^[1-9][0-9]*$`)),
					checkAgentCloudLive(tfNode, func(c *taskagent.TaskAgentCloud) error {
						if c.Name == nil || *c.Name != name || c.Type == nil || *c.Type != cloudType {
							return fmt.Errorf("live cloud is named %q of type %q, want name %q type %q", agentCloudDeref(c.Name), agentCloudDeref(c.Type), name, cloudType)
						}
						if c.AcquireAgentEndpoint == nil || *c.AcquireAgentEndpoint != "https://one.example.invalid/acquire" {
							return fmt.Errorf("live acquire endpoint is %v", c.AcquireAgentEndpoint)
						}
						if c.AcquisitionTimeout == nil || *c.AcquisitionTimeout != 20 || c.MaxParallelism == nil || *c.MaxParallelism != 3 {
							return fmt.Errorf("live timeout/parallelism are %v/%v", c.AcquisitionTimeout, c.MaxParallelism)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclAgentCloudResource(name, cloudType, endpoints("one", secretOne, true)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclAgentCloudResource(renamed, cloudType, endpoints("two", secretOne, true)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "acquire_agent_endpoint", "https://two.example.invalid/acquire"),
					resource.TestCheckResourceAttr(tfNode, "acquisition_timeout", "20"),
					checkAgentCloudLive(tfNode, func(c *taskagent.TaskAgentCloud) error {
						if c.Name == nil || *c.Name != renamed {
							return fmt.Errorf("live cloud name is %q, want %q", agentCloudDeref(c.Name), renamed)
						}
						return nil
					}),
				),
			},
			// the shared secret is updated on its own: the service refuses it with other fields
			{
				Config: hclAgentCloudResource(renamed, cloudType, endpoints("two", secretTwo, true)),
				Check:  resource.TestCheckResourceAttr(tfNode, "shared_secret", secretTwo),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"shared_secret"},
			},
			// the service cannot clear an endpoint: removing it keeps the value, and the plan stays empty
			{
				Config: hclAgentCloudResource(renamed, cloudType, endpoints("two", secretTwo, false)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "get_account_parallelism_endpoint", "https://two.example.invalid/parallelism"),
					checkAgentCloudLive(tfNode, func(c *taskagent.TaskAgentCloud) error {
						if c.GetAccountParallelismEndpoint == nil || *c.GetAccountParallelismEndpoint != "https://two.example.invalid/parallelism" {
							return fmt.Errorf("live parallelism endpoint is %v, want it kept", c.GetAccountParallelismEndpoint)
						}
						return nil
					}),
				),
			},
			// the type cannot be updated: it replaces the cloud
			{
				Config: hclAgentCloudResource(renamed, cloudType+"-b", endpoints("two", secretTwo, false)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(tfNode, "type", cloudType+"-b"),
			},
		},
	})
}

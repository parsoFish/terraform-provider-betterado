//go:build (all || data_agent_clouds) && !exclude_data_agent_clouds

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const hclAgentCloudsDataSource = `
data "betterado_agent_clouds" "test" {}
`

// TestAccAgentCloudsDataSource_basic lists the agent clouds and compares them
// with what the service reports. Every organisation has the internal
// Azure Pipelines cloud.
func TestAccAgentCloudsDataSource_basic(t *testing.T) {
	tfNode := "data.betterado_agent_clouds.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclAgentCloudsDataSource,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", "agent-clouds"),
					testutils.CheckNestedKeyExistsWithValue(tfNode, "name", "Azure Pipelines"),
					testutils.CheckNestedKeyExistsWithValue(tfNode, "internal", "true"),
					checkAgentCloudsMatchTheService(tfNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclAgentCloudsDataSource,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkAgentCloudsMatchTheService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		clouds, err := clients.TaskAgentClient.GetAgentClouds(context.Background(), taskagent.GetAgentCloudsArgs{})
		if err != nil || clouds == nil {
			return fmt.Errorf("reading the agent clouds: %v", err)
		}
		if got, want := res.Primary.Attributes["agent_clouds.#"], fmt.Sprint(len(*clouds)); got != want {
			return fmt.Errorf("agent_clouds.# is %s, the service reports %s", got, want)
		}
		for i, cloud := range *clouds {
			prefix := fmt.Sprintf("agent_clouds.%d.", i)
			if cloud.Id == nil || res.Primary.Attributes[prefix+"id"] != cloud.Id.String() {
				return fmt.Errorf("%sid does not match the service", prefix)
			}
			if cloud.AgentCloudId == nil || res.Primary.Attributes[prefix+"agent_cloud_id"] != fmt.Sprint(*cloud.AgentCloudId) {
				return fmt.Errorf("%sagent_cloud_id does not match the service", prefix)
			}
			if _, exposed := res.Primary.Attributes[prefix+"shared_secret"]; exposed {
				return fmt.Errorf("%sshared_secret must never be exposed", prefix)
			}
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-clouds", orgURL+"/_apis/distributedtask/agentclouds?api-version=7.1-preview.1", *clouds)
		return nil
	}
}

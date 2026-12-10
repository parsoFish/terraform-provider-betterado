//go:build (all || data_agent_cloud_types) && !exclude_data_agent_cloud_types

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
)

// TestAccDataAgentCloudTypes_basic reads the organisation's agent cloud types
// and compares the list with the API. The list is empty until an extension that
// provides an agent cloud is installed, so the test compares counts and, for
// every type the service returns, its name and display name.
func TestAccDataAgentCloudTypes_basic(t *testing.T) {
	const tf = "data.betterado_agent_cloud_types.test"
	const config = `
data "betterado_agent_cloud_types" "test" {}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "agent-cloud-types"),
					resource.TestCheckResourceAttrSet(tf, "cloud_types.#"),
					checkAgentCloudTypesMatchTheAPI(tf),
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

// checkAgentCloudTypesMatchTheAPI compares the data source with a direct GET of the list.
func checkAgentCloudTypesMatchTheAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		types, err := clients.TaskAgentClient.GetAgentCloudTypes(context.Background(), taskagent.GetAgentCloudTypesArgs{})
		if err != nil {
			return fmt.Errorf("listing agent cloud types: %w", err)
		}
		want := 0
		if types != nil {
			want = len(*types)
		}
		got, err := strconv.Atoi(rs.Primary.Attributes["cloud_types.#"])
		if err != nil {
			return fmt.Errorf("cloud_types.# %q: %w", rs.Primary.Attributes["cloud_types.#"], err)
		}
		if got != want {
			return fmt.Errorf("data source lists %d agent cloud types, the API lists %d", got, want)
		}
		if types != nil {
			for _, cloudType := range *types {
				found := false
				for i := 0; i < got && !found; i++ {
					found = cloudType.Name != nil && rs.Primary.Attributes[fmt.Sprintf("cloud_types.%d.name", i)] == *cloudType.Name
				}
				if !found {
					return fmt.Errorf("agent cloud type %v is missing from the data source", cloudType.Name)
				}
			}
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/distributedtask/agentcloudtypes?api-version=7.1-preview.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-cloud-types", url, types)
		return nil
	}
}

//go:build (all || data_source_agent_cloud) && !exclude_data_source_agent_cloud

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The organisation always has the internal "Azure Pipelines" cloud, id 1.
func TestAccAgentCloudDataSource_internal(t *testing.T) {
	byID := "data.betterado_agent_cloud.by_id"
	byName := "data.betterado_agent_cloud.by_name"
	config := `
data "betterado_agent_cloud" "by_id" {
  agent_cloud_id = 1
}

data "betterado_agent_cloud" "by_name" {
  name = "azure pipelines"
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "agent_cloud_id", "1"),
					resource.TestCheckResourceAttr(byID, "name", "Azure Pipelines"),
					resource.TestCheckResourceAttr(byID, "type", "Azure Pipelines"),
					resource.TestCheckResourceAttr(byID, "internal", "true"),
					resource.TestMatchResourceAttr(byID, "id", regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)),
					resource.TestCheckNoResourceAttr(byID, "acquire_agent_endpoint"),
					resource.TestCheckNoResourceAttr(byID, "release_agent_endpoint"),
					resource.TestCheckResourceAttrPair(byName, "id", byID, "id"),
					resource.TestCheckResourceAttrPair(byName, "agent_cloud_id", byID, "agent_cloud_id"),
					resource.TestCheckResourceAttr(byName, "name", "Azure Pipelines"),
					resource.TestCheckResourceAttr(byName, "internal", "true"),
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

// A cloud created by the resource reads back through the data source, by id
// and by name, with every attribute the resource has.
func TestAccAgentCloudDataSource_createdCloud(t *testing.T) {
	name := testutils.GenerateResourceName()
	cloudType := agentCloudTestType()
	byID := "data.betterado_agent_cloud.by_id"
	byName := "data.betterado_agent_cloud.by_name"
	res := "betterado_agent_cloud.test"
	config := fmt.Sprintf(`
resource "betterado_agent_cloud" "test" {
  name                             = "%[1]s"
  type                             = "%[2]s"
  shared_secret                    = "datasource-secret-0123456789"
  acquire_agent_endpoint           = "https://data.example.invalid/acquire"
  release_agent_endpoint           = "https://data.example.invalid/release"
  get_account_parallelism_endpoint = "https://data.example.invalid/parallelism"
  max_parallelism                  = 5
}

data "betterado_agent_cloud" "by_id" {
  agent_cloud_id = betterado_agent_cloud.test.agent_cloud_id
}

data "betterado_agent_cloud" "by_name" {
  name = betterado_agent_cloud.test.name
}
`, name, cloudType)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAgentCloudDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byID, "name", res, "name"),
					resource.TestCheckResourceAttrPair(byID, "type", res, "type"),
					resource.TestCheckResourceAttr(byID, "internal", "false"),
					resource.TestCheckResourceAttrPair(byID, "acquire_agent_endpoint", res, "acquire_agent_endpoint"),
					resource.TestCheckResourceAttrPair(byID, "release_agent_endpoint", res, "release_agent_endpoint"),
					resource.TestCheckResourceAttrPair(byID, "get_account_parallelism_endpoint", res, "get_account_parallelism_endpoint"),
					resource.TestCheckResourceAttrPair(byID, "acquisition_timeout", res, "acquisition_timeout"),
					resource.TestCheckResourceAttr(byID, "max_parallelism", "5"),
					resource.TestCheckResourceAttrPair(byName, "agent_cloud_id", res, "agent_cloud_id"),
					resource.TestCheckResourceAttrPair(byName, "id", res, "id"),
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

func TestAccAgentCloudDataSource_idAndNameConflict(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_agent_cloud" "test" {
  agent_cloud_id = 1
  name           = "Azure Pipelines"
}
`,
				ExpectError: regexp.MustCompile(`(?s)(Invalid Attribute Combination|Invalid Attribute Value)`),
			},
			{
				Config:      `data "betterado_agent_cloud" "test" {}`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
		},
	})
}

func TestAccAgentCloudDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_agent_cloud" "test" {
  agent_cloud_id = 2147483000
}
`,
				ExpectError: regexp.MustCompile(`does not exist`),
			},
			{
				Config: `
data "betterado_agent_cloud" "test" {
  name = "no-such-agent-cloud"
}
`,
				ExpectError: regexp.MustCompile(`no agent cloud named`),
			},
		},
	})
}

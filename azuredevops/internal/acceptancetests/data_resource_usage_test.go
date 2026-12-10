//go:build (all || data_resource_usage) && !exclude_data_resource_usage

package acceptancetests

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentusage"
)

// TestAccResourceUsage_dataSource reads the parallelism usage of the organization, without a
// parallelism tag (the service reports no limit) and for the self-hosted and Microsoft-hosted
// pools. Nothing is created.
func TestAccResourceUsage_dataSource(t *testing.T) {
	dsAny := "data.betterado_resource_usage.any"
	dsPrivate := "data.betterado_resource_usage.private"
	dsPublic := "data.betterado_resource_usage.public"
	const config = `
data "betterado_resource_usage" "any" {}

data "betterado_resource_usage" "private" {
  parallelism_tag          = "Private"
  pool_is_hosted           = false
  include_running_requests = true
}

data "betterado_resource_usage" "public" {
  parallelism_tag = "Public"
  pool_is_hosted  = true
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsAny, "id", "resource-usage"),
					resource.TestCheckResourceAttrSet(dsAny, "used_count"),
					resource.TestCheckNoResourceAttr(dsAny, "resource_limit.total_count"),
					resource.TestCheckResourceAttr(dsAny, "running_requests.#", "0"),

					resource.TestCheckResourceAttr(dsPrivate, "id", "resource-usage/Private/hosted=false"),
					resource.TestCheckResourceAttrSet(dsPrivate, "used_count"),
					resource.TestCheckResourceAttr(dsPrivate, "resource_limit.parallelism_tag", "Private"),
					resource.TestCheckResourceAttr(dsPrivate, "resource_limit.is_hosted", "false"),
					resource.TestCheckResourceAttrSet(dsPrivate, "resource_limit.total_count"),
					resource.TestCheckResourceAttrSet(dsPrivate, "resource_limit.host_id"),
					resource.TestCheckResourceAttrSet(dsPrivate, "resource_limit.is_premium"),
					resource.TestCheckResourceAttrSet(dsPrivate, "resource_limit.resource_limits_data.%"),
					resource.TestCheckResourceAttrSet(dsPrivate, "running_requests.#"),

					resource.TestCheckResourceAttr(dsPublic, "resource_limit.parallelism_tag", "Public"),
					resource.TestCheckResourceAttr(dsPublic, "resource_limit.is_hosted", "true"),
					taskagent23CaptureEvidence("acceptance-data-resource-usage", "_apis/distributedtask/resourceusage?parallelismTag=Private&poolIsHosted=false&api-version=7.1-preview.2",
						func(c *client.AggregatedClient) (interface{}, error) {
							tag, hosted := "Private", false
							return c.TaskAgentUsageClient.GetResourceUsage(context.Background(), taskagentusage.GetResourceUsageArgs{ParallelismTag: &tag, PoolIsHosted: &hosted})
						}),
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

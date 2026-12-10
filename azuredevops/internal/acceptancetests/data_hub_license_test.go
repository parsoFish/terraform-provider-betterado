//go:build (all || data_hub_license) && !exclude_data_hub_license

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentusage"
)

// TestAccHubLicense_dataSource reads the parallel job counts of the Build and Release hubs and
// compares them with what the API reports. Nothing is created and nothing is purchased.
func TestAccHubLicense_dataSource(t *testing.T) {
	dsBuild := "data.betterado_hub_license.build"
	dsRelease := "data.betterado_hub_license.release"
	const config = `
data "betterado_hub_license" "build" {
  hub_name                       = "Build"
  include_enterprise_users_count = true
  include_hosted_agent_minutes   = true
}

data "betterado_hub_license" "release" {
  hub_name = "Release"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsBuild, "id", "Build"),
					resource.TestCheckResourceAttr(dsBuild, "hub_name", "Build"),
					resource.TestCheckResourceAttrSet(dsBuild, "total_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "free_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "free_hosted_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "purchased_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "purchased_hosted_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "total_private_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "total_hosted_license_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "enterprise_users_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "msdn_users_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "hosted_agent_minutes_free_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "hosted_agent_minutes_used_count"),
					resource.TestCheckResourceAttrSet(dsBuild, "hosted_licenses_are_premium"),
					resource.TestCheckResourceAttrSet(dsBuild, "failed_to_reach_all_providers"),
					resource.TestCheckResourceAttrSet(dsBuild, "has_license_count_ever_updated"),
					resource.TestCheckResourceAttr(dsRelease, "id", "Release"),
					resource.TestCheckResourceAttrSet(dsRelease, "total_license_count"),
					taskagent23HubLicenseMatchesApi(dsBuild, "Build"),
					taskagent23CaptureEvidence("acceptance-data-hub-license", "_apis/distributedtask/hublicense/Build?api-version=7.1-preview.3",
						func(c *client.AggregatedClient) (interface{}, error) {
							hub := "Build"
							return c.TaskAgentUsageClient.GetHubLicense(context.Background(), taskagentusage.GetHubLicenseArgs{HubName: &hub})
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

// taskagent23HubLicenseMatchesApi checks the data source's totals against the API.
func taskagent23HubLicenseMatchesApi(dsNode, hub string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %v", err)
		}
		license, err := clients.TaskAgentUsageClient.GetHubLicense(context.Background(), taskagentusage.GetHubLicenseArgs{HubName: &hub})
		if err != nil {
			return fmt.Errorf("reading the licence of hub %s: %v", hub, err)
		}
		if license.TotalLicenseCount == nil || license.FreeLicenseCount == nil {
			return fmt.Errorf("the API reported no counts for hub %s", hub)
		}
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(dsNode, "total_license_count", fmt.Sprint(*license.TotalLicenseCount)),
			resource.TestCheckResourceAttr(dsNode, "free_license_count", fmt.Sprint(*license.FreeLicenseCount)),
		)(s)
	}
}

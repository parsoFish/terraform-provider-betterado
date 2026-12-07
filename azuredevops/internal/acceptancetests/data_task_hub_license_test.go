//go:build (all || data_task_hub_license) && !exclude_data_task_hub_license

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclTaskHubLicenseDataSource(hub string) string {
	return fmt.Sprintf(`
data "betterado_task_hub_license" "test" {
  hub_name = %q
}
`, hub)
}

// TestAccTaskHubLicenseDataSource_basic reads the licence of the build hub and
// compares every counter with what the service reports.
func TestAccTaskHubLicenseDataSource_basic(t *testing.T) {
	tfNode := "data.betterado_task_hub_license.test"
	config := hclTaskHubLicenseDataSource("build")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", "build"),
					resource.TestCheckResourceAttr(tfNode, "hub_name", "build"),
					resource.TestCheckResourceAttrSet(tfNode, "total_license_count"),
					resource.TestCheckResourceAttrSet(tfNode, "free_license_count"),
					resource.TestCheckResourceAttrSet(tfNode, "purchased_license_count"),
					resource.TestCheckResourceAttrSet(tfNode, "hosted_licenses_are_premium"),
					checkTaskHubLicenseMatchesTheService(tfNode, "build"),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkTaskHubLicenseMatchesTheService(tfNode, hub string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		details, err := clients.TaskAgentOrgExtrasClient.GetHubLicense(clients.Ctx, hub)
		if err != nil {
			return fmt.Errorf("reading the licence of hub %s: %w", hub, err)
		}
		for attribute, want := range map[string]*int{
			"total_license_count":            details.TotalLicenseCount,
			"free_license_count":             details.FreeLicenseCount,
			"free_hosted_license_count":      details.FreeHostedLicenseCount,
			"purchased_license_count":        details.PurchasedLicenseCount,
			"purchased_hosted_license_count": details.PurchasedHostedLicenseCount,
			"total_private_license_count":    details.TotalPrivateLicenseCount,
			"total_hosted_license_count":     details.TotalHostedLicenseCount,
		} {
			if want == nil {
				continue
			}
			if got := res.Primary.Attributes[attribute]; got != fmt.Sprint(*want) {
				return fmt.Errorf("%s is %s, the service reports %d", attribute, got, *want)
			}
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-task-hub-license", fmt.Sprintf("%s/_apis/distributedtask/hublicense/%s?api-version=7.1-preview.3", orgURL, hub), details)
		return nil
	}
}

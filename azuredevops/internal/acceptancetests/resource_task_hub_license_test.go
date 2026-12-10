//go:build (all || resource_task_hub_license) && !exclude_resource_task_hub_license

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// taskHubLicenseOptInEnv names the opt-in variable for the writing test: a
// licence write is how purchased parallel jobs are set, which changes billing.
const taskHubLicenseOptInEnv = "AZDO_TEST_TASK_HUB_LICENSE_WRITE"

func hclTaskHubLicenseResource(hub string, purchased int) string {
	return fmt.Sprintf(`
resource "betterado_task_hub_license" "test" {
  hub_name                = %q
  purchased_license_count = %d
}
`, hub, purchased)
}

// TestAccTaskHubLicenseResource_purchasedCount sets the purchased self-hosted
// parallel jobs of the release hub, changes the count, imports the resource and
// checks that destroy puts back the licence values the hub had when the resource
// adopted it (read back through the API); the prior licence is also restored when
// the test ends, as a safety net. It skips unless the operator opts in: the write
// is how parallel jobs are purchased.
func TestAccTaskHubLicenseResource_purchasedCount(t *testing.T) {
	if os.Getenv(taskHubLicenseOptInEnv) == "" {
		t.Skip(taskHubLicenseOptInEnv + " not set: writing the licence of a hub changes what the organisation is billed")
	}
	const hub = "release"
	tfNode := "betterado_task_hub_license.test"

	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	prior, err := clients.TaskAgentOrgExtrasClient.GetHubLicense(context.Background(), hub)
	if err != nil {
		t.Fatalf("reading the licence of hub %s: %v", hub, err)
	}
	if prior.PurchasedLicenseCount == nil {
		t.Fatalf("the service reports no purchased count for hub %s", hub)
	}
	t.Cleanup(func() {
		if _, err := clients.TaskAgentOrgExtrasClient.UpdateHubLicense(context.Background(), hub, *prior); err != nil {
			t.Errorf("restoring the licence of hub %s: %v", hub, err)
		}
	})
	base := *prior.PurchasedLicenseCount

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTaskHubLicenseResource(hub, base+1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", hub),
					resource.TestCheckResourceAttr(tfNode, "purchased_license_count", fmt.Sprint(base+1)),
					resource.TestCheckResourceAttrSet(tfNode, "total_license_count"),
					checkTaskHubLicenseMatchesTheService(tfNode, hub),
				),
			},
			{
				Config:             hclTaskHubLicenseResource(hub, base+1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTaskHubLicenseResource(hub, base+2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "purchased_license_count", fmt.Sprint(base+2)),
					checkTaskHubLicenseMatchesTheService(tfNode, hub),
					captureTaskHubLicenseResourceEvidence(hub),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateId:     hub,
				ImportStateVerify: true,
			},
		},
		// Destroy puts back the licence values recorded at adoption: read them back through the API.
		CheckDestroy: func(_ *terraform.State) error {
			return testutils.EventuallyGone(func() error {
				now, err := clients.TaskAgentOrgExtrasClient.GetHubLicense(context.Background(), hub)
				if err != nil {
					return fmt.Errorf("reading the licence of hub %s after destroy: %w", hub, err)
				}
				if now.PurchasedLicenseCount == nil || *now.PurchasedLicenseCount != base {
					return fmt.Errorf("the purchased count of hub %s is %v after destroy, it was %d before the resource adopted the licence", hub, now.PurchasedLicenseCount, base)
				}
				if prior.PurchasedHostedLicenseCount != nil && (now.PurchasedHostedLicenseCount == nil || *now.PurchasedHostedLicenseCount != *prior.PurchasedHostedLicenseCount) {
					return fmt.Errorf("the purchased hosted count of hub %s is %v after destroy, it was %d before", hub, now.PurchasedHostedLicenseCount, *prior.PurchasedHostedLicenseCount)
				}
				if prior.HostedLicensesArePremium != nil && (now.HostedLicensesArePremium == nil || *now.HostedLicensesArePremium != *prior.HostedLicensesArePremium) {
					return fmt.Errorf("hosted_licenses_are_premium of hub %s is %v after destroy, it was %t before", hub, now.HostedLicensesArePremium, *prior.HostedLicensesArePremium)
				}
				return nil
			})
		},
	})
}

func captureTaskHubLicenseResourceEvidence(hub string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		details, err := clients.TaskAgentOrgExtrasClient.GetHubLicense(context.Background(), hub)
		if err != nil {
			return fmt.Errorf("reading the licence of hub %s: %w", hub, err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-task-hub-license", fmt.Sprintf("%s/_apis/distributedtask/hublicense/%s?api-version=7.1-preview.3", orgURL, hub), details)
		return nil
	}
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
		details, err := clients.TaskAgentOrgExtrasClient.GetHubLicense(context.Background(), hub)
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

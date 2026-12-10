//go:build (all || resource_release_organization_pipeline_settings) && !exclude_resource_release_organization_pipeline_settings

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
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseorgsettings"
)

// releaseOrgPipelineSettingsPrereqEnv names the opt-in: the route
// GET vsrm.dev.azure.com/{org}/_apis/release/orgPipelineReleaseSettings answers 400
// ("Parameter name: securityNamespace") on an organization whose release security
// namespace is not provisioned, and the test changes an organization-wide setting.
const releaseOrgPipelineSettingsPrereqEnv = "AZDO_TEST_RELEASE_ORG_PIPELINE_SETTINGS"

// TestAccReleaseOrganizationPipelineSettings takes over the organization's release
// pipeline settings, sets the value opposite to the one found, updates it back, imports
// the settings, and checks that destroying the resource leaves the original value. The
// original value is also restored from a t.Cleanup, whatever happens.
func TestAccReleaseOrganizationPipelineSettings(t *testing.T) {
	if os.Getenv(releaseOrgPipelineSettingsPrereqEnv) == "" {
		t.Skip("Skip test due to " + releaseOrgPipelineSettingsPrereqEnv + " not set (needs an organization whose release settings route answers)")
	}
	testutils.PreCheck(t, nil)
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build direct client: %v", err)
	}
	original, err := clients.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(context.Background())
	if err != nil || original.OrgEnforceJobAuthScope == nil {
		t.Fatalf("read the organization's release pipeline settings: %v", err)
	}
	prior := *original.OrgEnforceJobAuthScope
	t.Cleanup(func() {
		_, restoreErr := clients.ReleaseOrgSettingsClient.UpdateOrgPipelineReleaseSettings(context.Background(),
			releaseorgsettings.UpdateOrgPipelineReleaseSettingsArgs{
				NewSettings: &releaseapi.OrgPipelineReleaseSettingsUpdateParameters{OrgEnforceJobAuthScope: &prior},
			})
		if restoreErr != nil {
			t.Errorf("restoring org_enforce_job_auth_scope = %t: %v", prior, restoreErr)
		}
	})

	flipped := !prior
	tfNode := "betterado_release_organization_pipeline_settings.test"
	tfData := "data.betterado_release_organization_pipeline_settings.test"

	// This is an organization-wide singleton: serial, not parallel.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseOrgPipelineSettingsRestored(prior),
		Steps: []resource.TestStep{
			{
				Config: hclReleaseOrgPipelineSettings(flipped),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", "organization"),
					resource.TestCheckResourceAttr(tfNode, "org_enforce_job_auth_scope", strconv.FormatBool(flipped)),
					resource.TestCheckResourceAttrSet(tfNode, "has_manage_pipeline_policies_permission"),
					resource.TestCheckResourceAttrPair(tfData, "org_enforce_job_auth_scope", tfNode, "org_enforce_job_auth_scope"),
					checkReleaseOrgPipelineSettingsServed(tfNode, flipped),
				),
			},
			{
				Config:             hclReleaseOrgPipelineSettings(flipped),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclReleaseOrgPipelineSettings(prior),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "org_enforce_job_auth_scope", strconv.FormatBool(prior)),
					checkReleaseOrgPipelineSettingsServed(tfNode, prior),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateId:     "organization",
				ImportStateVerify: true,
			},
		},
	})
}

func hclReleaseOrgPipelineSettings(enforce bool) string {
	return fmt.Sprintf(`
resource "betterado_release_organization_pipeline_settings" "test" {
  org_enforce_job_auth_scope = %t
}

data "betterado_release_organization_pipeline_settings" "test" {
  depends_on = [betterado_release_organization_pipeline_settings.test]
}
`, enforce)
}

// checkReleaseOrgPipelineSettingsServed reads the setting from the service and asserts
// the value; it captures the response as live evidence.
func checkReleaseOrgPipelineSettingsServed(tfNode string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, ok := s.RootModule().Resources[tfNode]; !ok {
			return fmt.Errorf("%s not in state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(context.Background())
		if err != nil {
			return fmt.Errorf("reading the organization release pipeline settings: %w", err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		releaseURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://vsrm.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-release_organization_pipeline_settings",
			releaseURL+"/_apis/release/orgPipelineReleaseSettings?api-version=7.1", got)
		if got.OrgEnforceJobAuthScope == nil || *got.OrgEnforceJobAuthScope != want {
			return fmt.Errorf("the service holds org_enforce_job_auth_scope %v, want %t", got.OrgEnforceJobAuthScope, want)
		}
		return nil
	}
}

// checkReleaseOrgPipelineSettingsRestored asserts that destroying the resource left the
// organization with the value it had before the test.
func checkReleaseOrgPipelineSettingsRestored(prior bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			clients, err := getDirectClient()
			if err != nil {
				return err
			}
			got, err := clients.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(context.Background())
			if err != nil {
				return fmt.Errorf("reading the organization release pipeline settings: %w", err)
			}
			if got.OrgEnforceJobAuthScope == nil || *got.OrgEnforceJobAuthScope != prior {
				return fmt.Errorf("destroy left org_enforce_job_auth_scope at %v, want the original %t", got.OrgEnforceJobAuthScope, prior)
			}
			return nil
		})
	}
}

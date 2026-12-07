//go:build (all || resource_release_settings) && !exclude_resource_release_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasesettings"
)

// releaseSettingsDefaultRetainBuildForTest is the value Terraform's destroy stores again.
const releaseSettingsDefaultRetainBuildForTest = true

// TestAccReleaseSettings_basic changes retain_build of the default retention policy of the
// shared fixture project, the one release setting the service lets a project change (it answers
// a change of any other with VS402980). It checks every attribute by read-back and through the
// data source, changes the value, imports, and proves that destroying the resource stores the
// default again. Everything else the resource reports is read-only: it is asserted to be set,
// and to equal what the service stores.
func TestAccReleaseSettings_basic(t *testing.T) {
	tfNode := "betterado_release_settings.test"
	dataNode := "data.betterado_release_settings.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseSettingsRestored,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseSettings(!releaseSettingsDefaultRetainBuildForTest),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.project", "id"),
					checkReleaseSettingsAttrs(tfNode, !releaseSettingsDefaultRetainBuildForTest),
					checkReleaseSettingsAttrs(dataNode, !releaseSettingsDefaultRetainBuildForTest),
					checkReleaseSettingsLive(tfNode, !releaseSettingsDefaultRetainBuildForTest),
					captureReleaseSettingsEvidence(tfNode),
				),
			},
			{
				Config:             hclReleaseSettings(!releaseSettingsDefaultRetainBuildForTest),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclReleaseSettings(releaseSettingsDefaultRetainBuildForTest),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseSettingsAttrs(tfNode, releaseSettingsDefaultRetainBuildForTest),
					checkReleaseSettingsAttrs(dataNode, releaseSettingsDefaultRetainBuildForTest),
					checkReleaseSettingsLive(tfNode, releaseSettingsDefaultRetainBuildForTest),
				),
			},
			{
				// The value can be set back to false after the update step.
				Config: hclReleaseSettings(!releaseSettingsDefaultRetainBuildForTest),
				Check:  checkReleaseSettingsLive(tfNode, !releaseSettingsDefaultRetainBuildForTest),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclReleaseSettings(retainBuild bool) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_release_settings" "test" {
  project_id = data.betterado_project.project.id
  retention = {
    default_environment_retention_policy = {
      retain_build = %[2]t
    }
  }
}

data "betterado_release_settings" "test" {
  project_id = betterado_release_settings.test.project_id
}
`, SharedFixtureProjectName, retainBuild)
}

// checkReleaseSettingsAttrs asserts the writable attribute and that every read-only one is set.
func checkReleaseSettingsAttrs(node string, retainBuild bool) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(node, "retention.default_environment_retention_policy.retain_build", fmt.Sprint(retainBuild)),
		resource.TestCheckResourceAttrSet(node, "retention.days_to_keep_deleted_releases"),
		resource.TestCheckResourceAttrSet(node, "retention.default_environment_retention_policy.days_to_keep"),
		resource.TestCheckResourceAttrSet(node, "retention.default_environment_retention_policy.releases_to_keep"),
		resource.TestCheckResourceAttrSet(node, "retention.maximum_environment_retention_policy.days_to_keep"),
		resource.TestCheckResourceAttrSet(node, "retention.maximum_environment_retention_policy.releases_to_keep"),
		resource.TestCheckResourceAttrSet(node, "retention.maximum_environment_retention_policy.retain_build"),
		resource.TestCheckResourceAttrSet(node, "compliance.check_for_credentials_and_other_secrets"),
	)
}

// releaseSettingsFromAPI reads the stored settings of a project straight from the service.
func releaseSettingsFromAPI(projectID string) (*releaseapi.ReleaseSettings, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the API client: %w", err)
	}
	return clients.ReleaseSettingsClient.GetReleaseSettings(context.Background(), releasesettings.GetReleaseSettingsArgs{Project: &projectID})
}

// releaseSettingsRetainBuild is the stored retain_build of the default retention policy.
func releaseSettingsRetainBuild(got *releaseapi.ReleaseSettings) (bool, error) {
	if got == nil || got.RetentionSettings == nil || got.RetentionSettings.DefaultEnvironmentRetentionPolicy == nil ||
		got.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild == nil {
		return false, fmt.Errorf("the service returned no retain_build for the default retention policy")
	}
	return *got.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild, nil
}

// checkReleaseSettingsLive compares retain_build as the service stores it with the one expected.
func checkReleaseSettingsLive(node string, retainBuild bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		return testutils.EventuallyGone(func() error {
			got, err := releaseSettingsFromAPI(res.Primary.ID)
			if err != nil {
				return err
			}
			have, err := releaseSettingsRetainBuild(got)
			if err != nil {
				return err
			}
			if have != retainBuild {
				return fmt.Errorf("the service stores retain_build %t, want %t", have, retainBuild)
			}
			return nil
		})
	}
}

// checkReleaseSettingsRestored asserts that, once the resource is destroyed, the project
// stores the service default of retain_build again. A project that cannot be read any more
// has nothing left to restore.
func checkReleaseSettingsRestored(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_settings" {
			continue
		}
		projectID := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			got, err := releaseSettingsFromAPI(projectID)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			have, err := releaseSettingsRetainBuild(got)
			if err != nil {
				return err
			}
			if have != releaseSettingsDefaultRetainBuildForTest {
				return fmt.Errorf("retain_build is still %t", have)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("release settings of project %s were not restored to the default: %w", projectID, err)
		}
	}
	return nil
}

// captureReleaseSettingsEvidence records a real GET of the settings of the project.
// Best-effort: a failure never fails the test.
func captureReleaseSettingsEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		got, err := releaseSettingsFromAPI(res.Primary.ID)
		if err != nil || got == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmURL := strings.Replace(orgURL, "https://dev.azure.com", "https://vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/releasesettings?api-version=7.1-preview.1", vsrmURL, res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-release-settings", url, got)
		return nil
	}
}

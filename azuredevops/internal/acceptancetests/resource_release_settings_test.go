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

// releaseSettingsValues is one set of values of betterado_release_settings.
type releaseSettingsValues struct {
	deletedDays                        int
	defaultDays, defaultReleases       int
	defaultRetainBuild                 bool
	maximumDays, maximumReleases       int
	maximumRetainBuild                 bool
	checkForCredentialsAndOtherSecrets bool
}

// The service defaults are 14 / 30,3,true / 365,25,true / false, so every value
// below differs from them.
var (
	releaseSettingsFirst = releaseSettingsValues{
		deletedDays: 7, defaultDays: 20, defaultReleases: 5, defaultRetainBuild: false,
		maximumDays: 300, maximumReleases: 20, maximumRetainBuild: false,
		checkForCredentialsAndOtherSecrets: true,
	}
	releaseSettingsSecond = releaseSettingsValues{
		deletedDays: 10, defaultDays: 25, defaultReleases: 4, defaultRetainBuild: true,
		maximumDays: 200, maximumReleases: 15, maximumRetainBuild: true,
		checkForCredentialsAndOtherSecrets: false,
	}
)

// TestAccReleaseSettings_basic changes the release settings of a project of its own
// (the settings are a per-project singleton, so the shared fixture project is not used),
// checks every attribute by read-back and through the data source, changes them,
// imports, and proves that destroying the resource stores the service defaults again.
func TestAccReleaseSettings_basic(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "betterado_release_settings.test"
	dataNode := "data.betterado_release_settings.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseSettingsRestored,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseSettings(projectName, releaseSettingsFirst),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseSettingsAttrs(tfNode, releaseSettingsFirst),
					checkReleaseSettingsAttrs(dataNode, releaseSettingsFirst),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_project.project", "id"),
					checkReleaseSettingsLive(tfNode, releaseSettingsFirst),
					captureReleaseSettingsEvidence(tfNode),
				),
			},
			{
				Config:             hclReleaseSettings(projectName, releaseSettingsFirst),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclReleaseSettings(projectName, releaseSettingsSecond),
				Check: resource.ComposeTestCheckFunc(
					checkReleaseSettingsAttrs(tfNode, releaseSettingsSecond),
					checkReleaseSettingsAttrs(dataNode, releaseSettingsSecond),
					checkReleaseSettingsLive(tfNode, releaseSettingsSecond),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func hclReleaseSettings(projectName string, v releaseSettingsValues) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_release_settings" "test" {
  project_id = betterado_project.project.id
  retention = {
    days_to_keep_deleted_releases = %[2]d
    default_environment_retention_policy = {
      days_to_keep     = %[3]d
      releases_to_keep = %[4]d
      retain_build     = %[5]t
    }
    maximum_environment_retention_policy = {
      days_to_keep     = %[6]d
      releases_to_keep = %[7]d
      retain_build     = %[8]t
    }
  }
  compliance = {
    check_for_credentials_and_other_secrets = %[9]t
  }
}

data "betterado_release_settings" "test" {
  project_id = betterado_release_settings.test.project_id
}
`, testutils.HclProjectResource(projectName),
		v.deletedDays, v.defaultDays, v.defaultReleases, v.defaultRetainBuild,
		v.maximumDays, v.maximumReleases, v.maximumRetainBuild, v.checkForCredentialsAndOtherSecrets)
}

// checkReleaseSettingsAttrs asserts every attribute of a resource or data source node.
func checkReleaseSettingsAttrs(node string, v releaseSettingsValues) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(node, "retention.days_to_keep_deleted_releases", fmt.Sprint(v.deletedDays)),
		resource.TestCheckResourceAttr(node, "retention.default_environment_retention_policy.days_to_keep", fmt.Sprint(v.defaultDays)),
		resource.TestCheckResourceAttr(node, "retention.default_environment_retention_policy.releases_to_keep", fmt.Sprint(v.defaultReleases)),
		resource.TestCheckResourceAttr(node, "retention.default_environment_retention_policy.retain_build", fmt.Sprint(v.defaultRetainBuild)),
		resource.TestCheckResourceAttr(node, "retention.maximum_environment_retention_policy.days_to_keep", fmt.Sprint(v.maximumDays)),
		resource.TestCheckResourceAttr(node, "retention.maximum_environment_retention_policy.releases_to_keep", fmt.Sprint(v.maximumReleases)),
		resource.TestCheckResourceAttr(node, "retention.maximum_environment_retention_policy.retain_build", fmt.Sprint(v.maximumRetainBuild)),
		resource.TestCheckResourceAttr(node, "compliance.check_for_credentials_and_other_secrets", fmt.Sprint(v.checkForCredentialsAndOtherSecrets)),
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

// checkReleaseSettingsLive compares the values the service stores with the ones expected.
func checkReleaseSettingsLive(node string, v releaseSettingsValues) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		var stored *releaseapi.ReleaseSettings
		err := testutils.EventuallyGone(func() error {
			got, err := releaseSettingsFromAPI(res.Primary.ID)
			if err != nil {
				return err
			}
			stored = got
			return releaseSettingsMismatch(got, v)
		})
		if err != nil {
			return fmt.Errorf("the service does not store the configured release settings: %w (stored %+v)", err, stored)
		}
		return nil
	}
}

func releaseSettingsMismatch(got *releaseapi.ReleaseSettings, v releaseSettingsValues) error {
	if got == nil || got.RetentionSettings == nil || got.ComplianceSettings == nil ||
		got.RetentionSettings.DefaultEnvironmentRetentionPolicy == nil || got.RetentionSettings.MaximumEnvironmentRetentionPolicy == nil {
		return fmt.Errorf("the service returned incomplete release settings")
	}
	r, d, m := got.RetentionSettings, got.RetentionSettings.DefaultEnvironmentRetentionPolicy, got.RetentionSettings.MaximumEnvironmentRetentionPolicy
	want := fmt.Sprint(v.deletedDays, v.defaultDays, v.defaultReleases, v.defaultRetainBuild, v.maximumDays, v.maximumReleases, v.maximumRetainBuild, v.checkForCredentialsAndOtherSecrets)
	have := fmt.Sprint(releaseSettingsDeref(r.DaysToKeepDeletedReleases), releaseSettingsDeref(d.DaysToKeep), releaseSettingsDeref(d.ReleasesToKeep), releaseSettingsDeref(d.RetainBuild),
		releaseSettingsDeref(m.DaysToKeep), releaseSettingsDeref(m.ReleasesToKeep), releaseSettingsDeref(m.RetainBuild), releaseSettingsDeref(got.ComplianceSettings.CheckForCredentialsAndOtherSecrets))
	if want != have {
		return fmt.Errorf("want %s, service has %s", want, have)
	}
	return nil
}

func releaseSettingsDeref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// checkReleaseSettingsRestored asserts that, once the resource is destroyed, the project
// stores the service defaults again. A project that cannot be read any more has nothing left.
// The project itself is released to the standing range by the project pool.
func checkReleaseSettingsRestored(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_settings" {
			continue
		}
		projectID := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			got, err := releaseSettingsFromAPI(projectID)
			if err != nil {
				if utils.ResponseWasNotFound(err) || strings.Contains(err.Error(), "does not exist") {
					return nil
				}
				return err
			}
			return releaseSettingsMismatch(got, releaseSettingsValues{
				deletedDays: 14, defaultDays: 30, defaultReleases: 3, defaultRetainBuild: true,
				maximumDays: 365, maximumReleases: 25, maximumRetainBuild: true,
			})
		})
		if err != nil {
			return fmt.Errorf("release settings of project %s were not restored to the defaults: %w", projectID, err)
		}
	}
	return testutils.CheckProjectDestroyed(s)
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

//go:build (all || data_release_settings) && !exclude_data_release_settings

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseSettingsDataSource_basic reads the release settings of the shared fixture
// project. Nothing is written, so the values are not asserted: only that every
// attribute is populated. The values themselves are asserted by TestAccReleaseSettings_basic.
func TestAccReleaseSettingsDataSource_basic(t *testing.T) {
	dataNode := "data.betterado_release_settings.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclReleaseSettingsDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.days_to_keep_deleted_releases"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.default_environment_retention_policy.days_to_keep"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.default_environment_retention_policy.releases_to_keep"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.default_environment_retention_policy.retain_build"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.maximum_environment_retention_policy.days_to_keep"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.maximum_environment_retention_policy.releases_to_keep"),
					resource.TestCheckResourceAttrSet(dataNode, "retention.maximum_environment_retention_policy.retain_build"),
					resource.TestCheckResourceAttrSet(dataNode, "compliance.check_for_credentials_and_other_secrets"),
				),
			},
		},
	})
}

func hclReleaseSettingsDataSource() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_release_settings" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}

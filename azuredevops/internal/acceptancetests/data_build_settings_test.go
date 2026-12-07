//go:build (all || data_build_settings) && !exclude_data_build_settings

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclBuildSettingsDataSource() string {
	return build04AccProjectHCL() + `
data "betterado_build_settings" "project" {
  project_id = data.betterado_project.fixture.id
}

data "betterado_build_settings" "organization" {}
`
}

// TestAccBuildSettingsDataSource_basic reads the build settings of the fixture project and of the
// organisation, and checks both against the service's own answer.
func TestAccBuildSettingsDataSource_basic(t *testing.T) {
	ds := "data.betterado_build_settings.project"
	org := "data.betterado_build_settings.organization"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildSettingsDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "id"),
					resource.TestCheckResourceAttrSet(ds, "days_to_keep_deleted_builds_before_destroy"),
					resource.TestCheckResourceAttrSet(ds, "default_retention_policy.days_to_keep"),
					resource.TestCheckResourceAttrSet(ds, "default_retention_policy.delete_build_record"),
					resource.TestCheckResourceAttrSet(ds, "default_retention_policy.branches.#"),
					resource.TestCheckResourceAttrSet(ds, "maximum_retention_policy.days_to_keep"),
					resource.TestCheckResourceAttrSet(ds, "maximum_retention_policy.minimum_to_keep"),
					resource.TestCheckResourceAttr(org, "id", "organization"),
					resource.TestCheckResourceAttrSet(org, "maximum_retention_policy.days_to_keep"),
					checkBuildSettingsDataSourceMatchesAPI(ds),
				),
			},
			{
				Config:             hclBuildSettingsDataSource(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkBuildSettingsDataSourceMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		got, err := build04AccSettingsRead(clients)
		if err != nil {
			return fmt.Errorf("reading the build settings: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-settings",
			fmt.Sprintf("%s/%s/_apis/build/settings?api-version=7.1-preview.1", build04AccOrgURL(), SharedFixtureProjectName), got)
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "days_to_keep_deleted_builds_before_destroy", fmt.Sprint(*got.DaysToKeepDeletedBuildsBeforeDestroy)),
			resource.TestCheckResourceAttr(tfNode, "default_retention_policy.days_to_keep", fmt.Sprint(*got.DefaultRetentionPolicy.DaysToKeep)),
			resource.TestCheckResourceAttr(tfNode, "default_retention_policy.minimum_to_keep", fmt.Sprint(*got.DefaultRetentionPolicy.MinimumToKeep)),
			resource.TestCheckResourceAttr(tfNode, "default_retention_policy.branches.#", fmt.Sprint(len(*got.DefaultRetentionPolicy.Branches))),
			resource.TestCheckResourceAttr(tfNode, "maximum_retention_policy.days_to_keep", fmt.Sprint(*got.MaximumRetentionPolicy.DaysToKeep)),
		)(s)
	}
}

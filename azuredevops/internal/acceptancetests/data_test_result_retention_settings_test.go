//go:build (all || data_test_result_retention_settings) && !exclude_data_test_result_retention_settings

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestResultRetentionSettings_basic reads the retention settings of the
// shared fixture project and compares them with what the API returns. It is serial:
// the resource test changes the same project's settings.
func TestAccDataTestResultRetentionSettings_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	dsNode := "data.betterado_test_result_retention_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestResultRetentionSettings(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(dsNode, "automated_results_retention_duration"),
					resource.TestCheckResourceAttrSet(dsNode, "manual_results_retention_duration"),
					resource.TestCheckResourceAttrSet(dsNode, "last_updated_by"),
					resource.TestCheckResourceAttrSet(dsNode, "last_updated_date"),
					func(s *terraform.State) error {
						ds := s.RootModule().Resources[dsNode]
						if ds == nil {
							return fmt.Errorf("data source %s not found in state", dsNode)
						}
						got, err := testResultRetentionAccRead(ds.Primary.Attributes["project_id"])
						if err != nil {
							return err
						}
						if got.AutomatedResultsRetentionDuration == nil || ds.Primary.Attributes["automated_results_retention_duration"] != strconv.Itoa(*got.AutomatedResultsRetentionDuration) {
							return fmt.Errorf("the data source reports automated retention %q, the API %v", ds.Primary.Attributes["automated_results_retention_duration"], got.AutomatedResultsRetentionDuration)
						}
						if got.ManualResultsRetentionDuration == nil || ds.Primary.Attributes["manual_results_retention_duration"] != strconv.Itoa(*got.ManualResultsRetentionDuration) {
							return fmt.Errorf("the data source reports manual retention %q, the API %v", ds.Primary.Attributes["manual_results_retention_duration"], got.ManualResultsRetentionDuration)
						}
						return nil
					},
				),
			},
			{Config: hclDataTestResultRetentionSettings(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestResultRetentionSettings() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_result_retention_settings" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}

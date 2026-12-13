//go:build (all || data_test_flaky_settings) && !exclude_data_test_flaky_settings

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataTestFlakySettings_basic reads the flaky test settings of the shared
// fixture project and compares them with what the API returns. It is serial: the
// resource test changes the same project's settings.
func TestAccDataTestFlakySettings_basic(t *testing.T) {
	testutils.LockSharedObjects(t)
	dsNode := "data.betterado_test_flaky_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataTestFlakySettings(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(dsNode, "flaky_detection_type"),
					resource.TestCheckResourceAttrSet(dsNode, "all_pipelines_allowed"),
					resource.TestCheckResourceAttrSet(dsNode, "flaky_in_summary_report"),
					resource.TestCheckResourceAttrSet(dsNode, "manual_mark_unmark_flaky"),
					resource.TestCheckResourceAttrSet(dsNode, "advanced_system_detection_mode"),
					func(s *terraform.State) error {
						ds := s.RootModule().Resources[dsNode]
						if ds == nil {
							return fmt.Errorf("data source %s not found in state", dsNode)
						}
						got, err := testFlakySettingsAccRead(ds.Primary.Attributes["project_id"])
						if err != nil {
							return err
						}
						if want := fmt.Sprint(*got.FlakyInSummaryReport); ds.Primary.Attributes["flaky_in_summary_report"] != want {
							return fmt.Errorf("the data source reports flaky_in_summary_report %q, the API %s", ds.Primary.Attributes["flaky_in_summary_report"], want)
						}
						if want := fmt.Sprint(*got.ManualMarkUnmarkFlaky); ds.Primary.Attributes["manual_mark_unmark_flaky"] != want {
							return fmt.Errorf("the data source reports manual_mark_unmark_flaky %q, the API %s", ds.Primary.Attributes["manual_mark_unmark_flaky"], want)
						}
						if want := *got.FlakyDetection.FlakyDetectionType; ds.Primary.Attributes["flaky_detection_type"] != want {
							return fmt.Errorf("the data source reports flaky_detection_type %q, the API %s", ds.Primary.Attributes["flaky_detection_type"], want)
						}
						return nil
					},
				),
			},
			{Config: hclDataTestFlakySettings(), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func hclDataTestFlakySettings() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_test_flaky_settings" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
}

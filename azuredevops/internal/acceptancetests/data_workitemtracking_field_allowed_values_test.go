//go:build (all || data_workitemtracking_field_allowed_values) && !exclude_data_workitemtracking_field_allowed_values

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// witAllowedValuesHCL reads the allowed values of two fields of the Bug work
// item type in the shared fixture project: a restricted one and a free one.
func witAllowedValuesHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_workitemtracking_field_allowed_values" "state" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Bug"
  field_name     = "System.State"
}

data "betterado_workitemtracking_field_allowed_values" "title" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Bug"
  field_name     = "System.Title"
}
`, SharedFixtureProjectName)
}

// TestAccWorkItemTrackingFieldAllowedValuesDataSource_Read reads the allowed
// values of System.State for Bug (the Agile states) and a field with no
// restriction (System.Title).
func TestAccWorkItemTrackingFieldAllowedValuesDataSource_Read(t *testing.T) {
	stateNode := "data.betterado_workitemtracking_field_allowed_values.state"
	titleNode := "data.betterado_workitemtracking_field_allowed_values.title"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: witAllowedValuesHCL(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(stateNode, "id"),
					resource.TestCheckResourceAttr(stateNode, "name", "State"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.#", "4"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.0", "Active"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.1", "Closed"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.2", "New"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.3", "Resolved"),
					resource.TestCheckResourceAttr(stateNode, "default_value", "New"),
					resource.TestCheckResourceAttr(stateNode, "always_required", "true"),
					resource.TestCheckResourceAttrSet(stateNode, "help_text"),
					resource.TestCheckResourceAttr(titleNode, "name", "Title"),
					resource.TestCheckResourceAttr(titleNode, "allowed_values.#", "0"),
					resource.TestCheckResourceAttr(titleNode, "default_value", ""),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             witAllowedValuesHCL(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

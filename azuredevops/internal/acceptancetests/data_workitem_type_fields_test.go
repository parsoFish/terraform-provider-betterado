//go:build (all || data_workitem_type_fields) && !exclude_data_workitem_type_fields

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemTypeFieldsDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_workitem_type_fields.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_type_fields" "test" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Bug"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					witTypeAccListAtLeast(tfNode, "fields", 20),
					// System.State carries every rule the data source reports.
					witTypeAccEntryEquals(tfNode, "fields", "reference_name", "System.State", map[string]string{
						"name":            "State",
						"always_required": "true",
						"default_value":   "New",
					}),
					witTypeAccEntryListHas(tfNode, "fields", "reference_name", "System.State", "allowed_values", "Active"),
					witTypeAccEntryListHas(tfNode, "fields", "reference_name", "System.State", "allowed_values", "Closed"),
					witTypeAccEntryListHas(tfNode, "fields", "reference_name", "System.State", "dependent_fields", "System.Reason"),
					witTypeAccEntryAttrMatches(tfNode, "fields", "reference_name", "System.State", "help_text", witTypeAccNonBlank),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemTypeFieldsDataSource_OneField(t *testing.T) {
	tfNode := "data.betterado_workitem_type_fields.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_type_fields" "test" {
  project_id           = data.betterado_project.project.id
  work_item_type       = "Bug"
  field_reference_name = "System.State"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "fields.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "fields.0.reference_name", "System.State"),
					resource.TestCheckResourceAttr(tfNode, "fields.0.always_required", "true"),
					resource.TestCheckResourceAttr(tfNode, "fields.0.default_value", "New"),
					witTypeAccEntryListHas(tfNode, "fields", "reference_name", "System.State", "allowed_values", "Resolved"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemTypeFieldsDataSource_UnknownWorkItemTypeAndField(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: witTypeAccProjectHCL() + `
data "betterado_workitem_type_fields" "test" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Custom.DoesNotExist"
}
`,
				ExpectError: witTypeAccNotFound,
			},
			{
				Config: witTypeAccProjectHCL() + `
data "betterado_workitem_type_fields" "test" {
  project_id           = data.betterado_project.project.id
  work_item_type       = "Bug"
  field_reference_name = "Custom.DoesNotExist"
}
`,
				ExpectError: witTypeAccNotFound,
			},
		},
	})
}

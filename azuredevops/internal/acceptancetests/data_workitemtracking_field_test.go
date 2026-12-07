//go:build (all || data_workitemtracking_field) && !exclude_data_workitemtracking_field

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// dataWorkItemTrackingFieldStandingProject looks up the shared fixture project; it is declared
// here so the file builds under its own per-resource tag.
const dataWorkItemTrackingFieldStandingProject = `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}
`

// TestAccDataWorkItemTrackingField_BuiltIn reads a built-in field by reference name, with and
// without a project scope.
func TestAccDataWorkItemTrackingField_BuiltIn(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: dataWorkItemTrackingFieldStandingProject + `
data "betterado_workitemtracking_field" "org" {
  reference_name = "System.Title"
}

data "betterado_workitemtracking_field" "scoped" {
  reference_name = "System.State"
  project_id     = data.betterado_project.project.id
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.org", "id", "System.Title"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.org", "name", "Title"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.org", "type", "string"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.org", "usage", "workItem"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.org", "is_deleted", "false"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.org", "is_identity", "false"),
					resource.TestCheckResourceAttrSet("data.betterado_workitemtracking_field.org", "url"),
					resource.TestCheckResourceAttrSet("data.betterado_workitemtracking_field.org", "supported_operations.#"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.scoped", "id", "System.State"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.scoped", "name", "State"),
					resource.TestCheckResourceAttrPair("data.betterado_workitemtracking_field.scoped", "project_id", "data.betterado_project.project", "id"),
				),
			},
		},
	})
}

// TestAccDataWorkItemTrackingField_Custom reads a field the configuration created.
func TestAccDataWorkItemTrackingField_Custom(t *testing.T) {
	fieldName := generateFieldName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_workitemtracking_field" "test" {
  name           = "%s"
  reference_name = "Custom.%s"
  type           = "integer"
  description    = "read through the data source"
}

data "betterado_workitemtracking_field" "test" {
  reference_name = betterado_workitemtracking_field.test.reference_name
}
`, fieldName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_workitemtracking_field.test", "id", "betterado_workitemtracking_field.test", "id"),
					resource.TestCheckResourceAttrPair("data.betterado_workitemtracking_field.test", "name", "betterado_workitemtracking_field.test", "name"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.test", "type", "integer"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.test", "description", "read through the data source"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.test", "is_locked", "false"),
					resource.TestCheckResourceAttr("data.betterado_workitemtracking_field.test", "is_deleted", "false"),
				),
			},
		},
	})
}

// TestAccDataWorkItemTrackingField_NotFound reports a missing field by name.
func TestAccDataWorkItemTrackingField_NotFound(t *testing.T) {
	fieldName := generateFieldName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtracking_field" "test" {
  reference_name = "Custom.DoesNotExist%s"
}
`, fieldName),
				ExpectError: regexp.MustCompile(`(?s)Field\s+not\s+found|TF51535|Cannot\s+find\s+field`),
			},
		},
	})
}

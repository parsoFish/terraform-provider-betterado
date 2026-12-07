//go:build (all || data_test_variable) && !exclude_data_test_variable

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestVariableData_basic reads a variable the test creates by id and by
// name, and the project's shipped "Operating System" variable by name.
func TestAccTestVariableData_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	byID := "data.betterado_test_variable.by_id"
	byName := "data.betterado_test_variable.by_name"
	builtin := "data.betterado_test_variable.builtin"
	res := "betterado_test_variable.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testVariableAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestVariableData(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byID, "variable_id", res, "id"),
					resource.TestCheckResourceAttr(byID, "name", name),
					resource.TestCheckResourceAttr(byID, "description", "data source fixture"),
					resource.TestCheckResourceAttr(byID, "allowed_values.#", "3"),
					// The service returns the values sorted.
					resource.TestCheckResourceAttr(byID, "allowed_values.0", "alpha"),
					resource.TestCheckResourceAttr(byID, "allowed_values.1", "Mid"),
					resource.TestCheckResourceAttr(byID, "allowed_values.2", "zeta"),
					resource.TestCheckResourceAttrPair(byName, "id", res, "id"),
					resource.TestCheckResourceAttr(byName, "name", name),
					resource.TestCheckResourceAttrSet(builtin, "id"),
					resource.TestCheckResourceAttr(builtin, "name", "Operating System"),
					resource.TestCheckResourceAttrSet(builtin, "allowed_values.#"),
				),
			},
		},
	})
}

func hclTestVariableData(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_test_variable" "test" {
  project_id     = data.betterado_project.test.id
  name           = %[2]q
  description    = "data source fixture"
  allowed_values = ["zeta", "alpha", "Mid"]
}

data "betterado_test_variable" "by_id" {
  project_id  = data.betterado_project.test.id
  variable_id = betterado_test_variable.test.id
}

data "betterado_test_variable" "by_name" {
  project_id = data.betterado_project.test.id
  name       = betterado_test_variable.test.name
  depends_on = [betterado_test_variable.test]
}

data "betterado_test_variable" "builtin" {
  project_id = data.betterado_project.test.id
  name       = "Operating System"
}
`, SharedFixtureProjectName, name)
}

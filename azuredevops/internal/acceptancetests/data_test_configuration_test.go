//go:build (all || data_test_configuration) && !exclude_data_test_configuration

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestConfigurationData_basic reads a configuration the test creates by id
// and by name, and the project's shipped "Windows 10" default configuration by name.
func TestAccTestConfigurationData_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	byID := "data.betterado_test_configuration.by_id"
	byName := "data.betterado_test_configuration.by_name"
	builtin := "data.betterado_test_configuration.builtin"
	res := "betterado_test_configuration.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testConfigurationCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestConfigurationData(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byID, "configuration_id", res, "id"),
					resource.TestCheckResourceAttr(byID, "name", name),
					resource.TestCheckResourceAttr(byID, "description", "data source fixture"),
					resource.TestCheckResourceAttr(byID, "state", "inactive"),
					resource.TestCheckResourceAttr(byID, "is_default", "false"),
					resource.TestCheckResourceAttr(byID, "values.Browser", "Safari"),
					resource.TestCheckResourceAttrPair(byName, "id", res, "id"),
					resource.TestCheckResourceAttr(byName, "name", name),
					resource.TestCheckResourceAttr(byName, "state", "inactive"),
					resource.TestCheckResourceAttrSet(builtin, "id"),
					resource.TestCheckResourceAttr(builtin, "name", "Windows 10"),
					resource.TestCheckResourceAttr(builtin, "state", "active"),
				),
			},
		},
	})
}

func hclTestConfigurationData(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_test_configuration" "test" {
  project_id  = data.betterado_project.test.id
  name        = %[2]q
  description = "data source fixture"
  state       = "inactive"
  values      = { "Browser" = "Safari" }
}

data "betterado_test_configuration" "by_id" {
  project_id       = data.betterado_project.test.id
  configuration_id = betterado_test_configuration.test.id
}

data "betterado_test_configuration" "by_name" {
  project_id = data.betterado_project.test.id
  name       = betterado_test_configuration.test.name
  depends_on = [betterado_test_configuration.test]
}

data "betterado_test_configuration" "builtin" {
  project_id = data.betterado_project.test.id
  name       = "Windows 10"
}
`, SharedFixtureProjectName, name)
}

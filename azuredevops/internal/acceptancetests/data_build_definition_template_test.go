//go:build (all || data_build_definition_template) && !exclude_data_build_definition_template

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBuildDefinitionTemplateDataSource_builtIn reads two of the service's built-in templates,
// one by ID and one by name, and shows that an unknown ID or name is an error.
func TestAccBuildDefinitionTemplateDataSource_builtIn(t *testing.T) {
	byID := "data.betterado_build_definition_template.by_id"
	byName := "data.betterado_build_definition_template.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: build03AccProjectHCL() + `
data "betterado_build_definition_template" "by_id" {
  project_id = data.betterado_project.fixture.id
  id         = "blank"
}

data "betterado_build_definition_template" "by_name" {
  project_id = data.betterado_project.fixture.id
  name       = ".NET Desktop"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "id", "blank"),
					resource.TestCheckResourceAttr(byID, "name", "Empty pipeline"),
					resource.TestCheckResourceAttr(byID, "category", "Empty"),
					resource.TestCheckResourceAttr(byID, "can_delete", "false"),
					resource.TestCheckResourceAttrSet(byID, "default_hosted_queue"),
					resource.TestCheckResourceAttrSet(byID, "template"),
					resource.TestCheckResourceAttr(byName, "id", "vsBuild"),
					resource.TestCheckResourceAttr(byName, "category", "Build"),
					resource.TestCheckResourceAttrSet(byName, "icon_task_id"),
					resource.TestCheckResourceAttrSet(byName, "icons.%"),
				),
			},
			{
				Config: build03AccProjectHCL() + `
data "betterado_build_definition_template" "by_id" {
  project_id = data.betterado_project.fixture.id
  id         = "no-such-template"
}
`,
				ExpectError: regexp.MustCompile(`Build definition template not found`),
			},
			{
				Config: build03AccProjectHCL() + `
data "betterado_build_definition_template" "by_name" {
  project_id = data.betterado_project.fixture.id
  name       = "no such template"
}
`,
				ExpectError: regexp.MustCompile(`Build definition template not found`),
			},
		},
	})
}

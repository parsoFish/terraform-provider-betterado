//go:build (all || data_release_definition_environment_template) && !exclude_data_release_definition_environment_template

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccReleaseDefinitionEnvironmentTemplateDataSource_byIDAndName reads a
// template the test creates by id and by name, and a built-in template by name.
func TestAccReleaseDefinitionEnvironmentTemplateDataSource_byIDAndName(t *testing.T) {
	name := testutils.GenerateResourceName()
	const (
		byID    = "data.betterado_release_definition_environment_template.by_id"
		byName  = "data.betterado_release_definition_environment_template.by_name"
		builtIn = "data.betterado_release_definition_environment_template.built_in"
		appSvc  = "data.betterado_release_definition_environment_template.app_service"
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseEnvTemplateDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseEnvTemplateDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", releaseEnvTemplateNode, "id"),
					resource.TestCheckResourceAttr(byID, "name", name),
					resource.TestCheckResourceAttr(byID, "description", "read by the data source test"),
					resource.TestCheckResourceAttr(byID, "category", "Custom"),
					resource.TestCheckResourceAttr(byID, "icon_task_id", releaseEnvTemplateNoTask),
					resource.TestCheckResourceAttr(byID, "can_delete", "true"),
					resource.TestCheckResourceAttr(byID, "is_deleted", "false"),
					resource.TestCheckResourceAttrPair(byName, "id", releaseEnvTemplateNode, "id"),
					resource.TestCheckResourceAttr(byName, "name", name),
					resource.TestCheckResourceAttr(byName, "category", "Custom"),
					resource.TestCheckResourceAttr(builtIn, "id", "00000000-0000-0000-0000-000000000000"),
					resource.TestCheckResourceAttr(builtIn, "category", "Empty"),
					resource.TestCheckResourceAttr(builtIn, "can_delete", "false"),
					resource.TestCheckResourceAttr(appSvc, "category", "Deployment"),
					resource.TestCheckResourceAttr(appSvc, "icon_task_id", "497d490f-eea7-4f2b-ab94-48d9c1acdcb1"),
					resource.TestCheckResourceAttr(appSvc, "can_delete", "false"),
					resource.TestCheckResourceAttrSet(appSvc, "icon_uri"),
				),
			},
			{
				Config:      hclReleaseEnvTemplateDataSourceMissing(),
				ExpectError: regexp.MustCompile(`no release environment template named`),
			},
		},
	})
}

func hclReleaseEnvTemplateDataSource(name string) string {
	return hclReleaseEnvTemplate(name, "read by the data source test", 30, false) + `
data "betterado_release_definition_environment_template" "by_id" {
  project_id = data.betterado_project.project.id
  id         = betterado_release_definition_environment_template.test.id
}

data "betterado_release_definition_environment_template" "by_name" {
  project_id = data.betterado_project.project.id
  name       = betterado_release_definition_environment_template.test.name
}

data "betterado_release_definition_environment_template" "built_in" {
  project_id = data.betterado_project.project.id
  name       = "Empty job"
}

data "betterado_release_definition_environment_template" "app_service" {
  project_id = data.betterado_project.project.id
  name       = "Azure App Service deployment"
}
`
}

func hclReleaseEnvTemplateDataSourceMissing() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_release_definition_environment_template" "missing" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}
`, SharedFixtureProjectName, testutils.GenerateResourceName())
}

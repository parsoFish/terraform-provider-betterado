//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// hclBuildDefinitionDataSourceLookup creates a YAML definition with one variable in the shared
// fixture project (a throwaway Git repository inside it) and reads it back by name and folder
// path. The Terraform source writes a backslash as two characters, so `\\` is one `\`.
func hclBuildDefinitionDataSourceLookup(name string, f buildDefinitionFixture, hclPath string) string {
	return fmt.Sprintf(`
resource "betterado_build_definition" "build" {
  project_id = %[1]q
  name       = %[2]q
  path       = %[4]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }

  variable {
    name  = "foo1"
    value = "bar1"
  }
}

data "betterado_build_definition" "build" {
  project_id = %[1]q
  name       = betterado_build_definition.build.name
  path       = betterado_build_definition.build.path
  depends_on = [betterado_build_definition.build]
}
`, f.ProjectID, name, f.RepoID, hclPath)
}

func TestAccBuildDefinition_DataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "data.betterado_build_definition.build"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionDataSourceLookup(name, fixture, `\`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "path", `\`),
					resource.TestCheckResourceAttr(tfNode, "variable.#", "1"),
				),
			},
		},
	})
}

func TestAccBuildDefinition_with_path_DataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "data.betterado_build_definition.build"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionDataSourceLookup(name, fixture, `\some\path`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "path", `\some\path`),
				),
			},
		},
	})
}

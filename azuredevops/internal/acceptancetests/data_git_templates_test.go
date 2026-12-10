//go:build (all || data_git_templates) && !exclude_data_git_templates

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/gittemplates"
)

// TestAccGitTemplates_dataSource reads the template catalogue of the shared fixture
// project, unfiltered and filtered to one type. The data source creates nothing, so
// there is nothing for a destroy check to look up.
func TestAccGitTemplates_dataSource(t *testing.T) {
	all := "data.betterado_git_templates.all"
	readme := "data.betterado_git_templates.readme"
	gitignore := "data.betterado_git_templates.gitignore"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGitTemplates("README"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(all, "id"),
					resource.TestCheckResourceAttrSet(all, "templates.0.name"),
					resource.TestCheckResourceAttrSet(all, "templates.0.type"),
					gitListingCheckElement(all, "templates", "name", "Go.gitignore", map[string]string{"type": "gitignore"}),
					gitListingCheckElement(all, "templates", "name", "README.md", map[string]string{"type": "readme"}),

					resource.TestCheckResourceAttr(readme, "type", "README"),
					resource.TestCheckResourceAttr(readme, "templates.#", "1"),
					gitListingCheckElement(readme, "templates", "name", "README.md", map[string]string{"type": "readme"}),

					gitListingCheckElement(gitignore, "templates", "name", "Go.gitignore", map[string]string{"type": "gitignore"}),
					gitListingCheckNoElement(gitignore, "templates", "name", "README.md"),
					gitTemplatesEvidence(all),
				),
			},
			// Idempotency: the same configuration plans to no change.
			{
				Config:             hclGitTemplates("README"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// The filter value is case-insensitive and changing it changes the result.
			{
				Config: hclGitTemplates("readme"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(readme, "type", "readme"),
					resource.TestCheckResourceAttr(readme, "templates.#", "1"),
				),
			},
		},
	})
}

func hclGitTemplates(readmeType string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_git_templates" "all" {
  project_id = data.betterado_project.test.id
}

data "betterado_git_templates" "readme" {
  project_id = data.betterado_project.test.id
  type       = %[2]q
}

data "betterado_git_templates" "gitignore" {
  project_id = data.betterado_project.test.id
  type       = "gitignore"
}
`, SharedFixtureProjectName, readmeType)
}

// gitTemplatesEvidence captures one live response for the templates route.
func gitTemplatesEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		templates, err := clients.GitTemplatesClient.GetTemplates(context.Background(), gittemplates.GetTemplatesArgs{Project: converter.String(rs.Primary.Attributes["project_id"])})
		if err != nil {
			return fmt.Errorf("reading templates for evidence: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_templates",
			fmt.Sprintf("%s/%s/_apis/git/templates", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.Attributes["project_id"]), templates)
		return nil
	}
}

//go:build (all || data_advanced_security_repository_enablement) && !exclude_data_advanced_security_repository_enablement

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const advancedSecurityRepositoryDataEvidenceLabel = "acceptance-data-advanced-security-repository-enablement"

// TestAccDataAdvancedSecurityRepositoryEnablement_read reads the Advanced
// Security status of a repository the test creates (read-only) and compares it
// with what the API returns.
func TestAccDataAdvancedSecurityRepositoryEnablement_read(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	node := "data.betterado_advanced_security_repository_enablement.test"
	config := hclAdvancedSecurityRepositoryFixture(repoName) + `
data "betterado_advanced_security_repository_enablement" "test" {
  project_id    = data.betterado_project.project.id
  repository_id = betterado_git_repository.repo.id
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "repository_id", "betterado_git_repository.repo", "id"),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "secret_protection_enabled", "false"),
					resource.TestCheckResourceAttr(node, "code_security_enabled", "false"),
					resource.TestCheckResourceAttrSet(node, "is_bundled_sku"),
					checkAdvancedSecurityRepositoryMatchesTheAPI(node, advancedSecurityRepositoryDataEvidenceLabel),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

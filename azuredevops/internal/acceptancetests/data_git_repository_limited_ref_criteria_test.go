//go:build (all || data_git_repository_limited_ref_criteria) && !exclude_data_git_repository_limited_ref_criteria

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclGitLimitedRefCriteriaDataSource(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_limited_ref_criteria" "test" {
  project_id        = data.betterado_project.fixture.id
  repository_id     = betterado_git_repository.test.id
  ref_exact_matches = ["refs/heads/master"]
  ref_namespaces    = ["refs/heads/feature/", "refs/tags/v/"]
}

data "betterado_git_repository_limited_ref_criteria" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository_limited_ref_criteria.test.repository_id
}

data "betterado_git_repository_limited_ref_criteria" "unset" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.other.id
}

resource "betterado_git_repository" "other" {
  project_id = data.betterado_project.fixture.id
  name       = "%[1]s-other"
  initialization {
    init_type = "Clean"
  }
}
`, repoName, SharedFixtureProjectName)
}

func TestAccGitRepositoryLimitedRefCriteriaDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tf := "data.betterado_git_repository_limited_ref_criteria.test"
	unset := "data.betterado_git_repository_limited_ref_criteria.unset"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitLimitedRefCriteriaDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitLimitedRefCriteriaDataSource(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(tf, "ref_exact_matches.#", "1"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_exact_matches.*", "refs/heads/master"),
					resource.TestCheckResourceAttr(tf, "ref_namespaces.#", "2"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_namespaces.*", "refs/heads/feature/"),
					resource.TestCheckTypeSetElemAttr(tf, "ref_namespaces.*", "refs/tags/v/"),
					// A repository nobody configured has both lists empty.
					resource.TestCheckResourceAttr(unset, "ref_exact_matches.#", "0"),
					resource.TestCheckResourceAttr(unset, "ref_namespaces.#", "0"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclGitLimitedRefCriteriaDataSource(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

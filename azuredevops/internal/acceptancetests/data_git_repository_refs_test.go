//go:build (all || data_git_repository_refs) && !exclude_data_git_repository_refs

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccGitRepositoryRefs_dataSource lists the refs of a repository with two
// branches: every ref, the ones a filter selects, and a capped listing.
func TestAccGitRepositoryRefs_dataSource(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	branchName := "feature-" + testutils.GenerateResourceName()
	all := "data.betterado_git_repository_refs.all"
	filtered := "data.betterado_git_repository_refs.filtered"
	contains := "data.betterado_git_repository_refs.contains"
	capped := "data.betterado_git_repository_refs.capped"
	fullName := "refs/heads/" + branchName

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryRefs(repoName, branchName, 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttr(all, "refs.#", "2"),
					gitListingCheckElement(all, "refs", "name", "refs/heads/master", map[string]string{"is_locked": "false"}),
					gitListingCheckElement(all, "refs", "name", fullName, map[string]string{"is_locked": "false"}),
					resource.TestMatchResourceAttr(all, "refs.0.object_id", regexp.MustCompile(`^[0-9a-f]{40}$`)),
					resource.TestCheckResourceAttrSet(all, "refs.0.url"),
					resource.TestCheckResourceAttrSet(all, "refs.0.creator_display_name"),
					resource.TestCheckResourceAttr(all, "refs.0.statuses.#", "0"),

					resource.TestCheckResourceAttr(filtered, "refs.#", "1"),
					gitListingCheckElement(filtered, "refs", "name", fullName, nil),
					gitListingCheckNoElement(filtered, "refs", "name", "refs/heads/master"),

					resource.TestCheckResourceAttr(contains, "refs.#", "1"),
					gitListingCheckElement(contains, "refs", "name", fullName, nil),

					resource.TestCheckResourceAttr(capped, "top", "1"),
					resource.TestCheckResourceAttr(capped, "refs.#", "1"),
					gitRepositoryRefsEvidence(all),
				),
			},
			// Idempotency: the same configuration plans to no change.
			{
				Config:             hclGitRepositoryRefs(repoName, branchName, 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Raising the cap returns both refs.
			{
				Config: hclGitRepositoryRefs(repoName, branchName, 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(capped, "top", "2"),
					resource.TestCheckResourceAttr(capped, "refs.#", "2"),
				),
			},
		},
	})
}

// TestAccGitRepositoryRefs_dataSourceTagFilter reads a repository with no tags through a tags filter.
func TestAccGitRepositoryRefs_dataSourceTagFilter(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	tags := "data.betterado_git_repository_refs.tags"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

data "betterado_git_repository_refs" "tags" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  filter        = "tags/"
  peel_tags     = true
}
`, SharedFixtureProjectName, repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tags, "refs.#", "0"),
					resource.TestCheckResourceAttr(tags, "peel_tags", "true"),
				),
			},
		},
	})
}

// TestAccGitRepositoryRefs_dataSourceRejectsConflicts checks the option combinations the service refuses.
func TestAccGitRepositoryRefs_dataSourceRejectsConflicts(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_git_repository_refs" "bad" {
  repository_id       = "repo"
  filter              = "heads/"
  include_my_branches = true
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)(Invalid Attribute Combination|cannot be specified when)`),
			},
			{
				Config: `
data "betterado_git_repository_refs" "bad" {
  repository_id        = "repo"
  latest_statuses_only = true
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)(Missing Attribute Configuration|must be specified when)`),
			},
		},
	})
}

func hclGitRepositoryRefs(repoName, branchName string, top int) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_branch" "test" {
  repository_id = betterado_git_repository.test.id
  name          = %[3]q
  ref_branch    = "master"
}

data "betterado_git_repository_refs" "all" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  depends_on    = [betterado_git_repository_branch.test]
}

data "betterado_git_repository_refs" "filtered" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  filter        = "heads/feature-"
  depends_on    = [betterado_git_repository_branch.test]
}

data "betterado_git_repository_refs" "contains" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  filter_contains = "feature-"
  depends_on      = [betterado_git_repository_branch.test]
}

data "betterado_git_repository_refs" "capped" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  top           = %[4]d
  depends_on    = [betterado_git_repository_branch.test]
}
`, SharedFixtureProjectName, repoName, branchName, top)
}

// gitRepositoryRefsEvidence captures one live response for the refs route.
func gitRepositoryRefsEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		refs, err := clients.GitReposClient.GetRefs(context.Background(), git.GetRefsArgs{
			RepositoryId: converter.String(rs.Primary.Attributes["repository_id"]),
			Project:      converter.String(rs.Primary.Attributes["project_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading refs for evidence: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository_refs",
			fmt.Sprintf("%s/%s/_apis/git/repositories/%s/refs", os.Getenv("AZDO_ORG_SERVICE_URL"), rs.Primary.Attributes["project_id"], rs.Primary.Attributes["repository_id"]), refs)
		return nil
	}
}

//go:build (all || data_git_repository_branches) && !exclude_data_git_repository_branches

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitBranchesNode         = "data.betterado_git_repository_branches.test"
	gitBranchesAgainstNode  = "data.betterado_git_repository_branches.against_feature"
	gitBranchesInvalidError = "base_version_type can only be set together with base_version"
)

// TestAccDataSourceGitRepositoryBranches_basic lists the branches of a repository with how far each is
// ahead of master, then compares them with the feature branch instead.
func TestAccDataSourceGitRepositoryBranches_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: gitPRStatusFixtureRepoHCL(repoName) + `
data "betterado_git_repository_branches" "invalid" {
  project_id        = data.betterado_project.test.id
  repository_id     = betterado_git_repository.test.id
  base_version_type = "tag"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(gitBranchesInvalidError),
			},
			{
				Config: hclGitBranches(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitBranchesNode, "id"),
					resource.TestCheckResourceAttr(gitBranchesNode, "branches.#", "2"),
					checkGitBranchesEntry(gitBranchesNode, "master", "true", "0", "0"),
					checkGitBranchesEntry(gitBranchesNode, "feature", "false", "1", "0"),
					checkGitBranchesEntry(gitBranchesAgainstNode, "master", "false", "0", "1"),
					checkGitBranchesEntry(gitBranchesAgainstNode, "feature", "true", "0", "0"),
					checkGitBranchesAgainstTheService(),
				),
			},
			{
				Config:             hclGitBranches(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitBranchesEntry asserts the entry of the data source with the given name has the given
// comparison with the base version, and a commit.
func checkGitBranchesEntry(node, name, isBase, ahead, behind string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["branches.#"])
		if err != nil {
			return fmt.Errorf("branches.# %q: %w", ds.Primary.Attributes["branches.#"], err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("branches.%d.", i)
			if ds.Primary.Attributes[prefix+"name"] != name {
				continue
			}
			if len(ds.Primary.Attributes[prefix+"commit_id"]) != 40 {
				return fmt.Errorf("%s branch %q has commit %q", node, name, ds.Primary.Attributes[prefix+"commit_id"])
			}
			for attr, want := range map[string]string{"is_base_version": isBase, "ahead_count": ahead, "behind_count": behind} {
				if got := ds.Primary.Attributes[prefix+attr]; got != want {
					return fmt.Errorf("%s branch %q: %s is %q, want %q", node, name, attr, got, want)
				}
			}
			return nil
		}
		return fmt.Errorf("%s lists no branch %q", node, name)
	}
}

// checkGitBranchesAgainstTheService reads the branches straight from the API and compares the commits.
func checkGitBranchesAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[gitBranchesNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitBranchesNode)
		}
		attrs := ds.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		branches, err := clients.GitReposClient.GetBranches(context.Background(), git.GetBranchesArgs{
			Project:      converter.String(attrs["project_id"]),
			RepositoryId: converter.String(attrs["repository_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the branches: %w", err)
		}
		if branches == nil || strconv.Itoa(len(*branches)) != attrs["branches.#"] {
			return fmt.Errorf("the service lists %v branches, the data source %s", branches, attrs["branches.#"])
		}
		for i, branch := range *branches {
			prefix := fmt.Sprintf("branches.%d.", i)
			if *branch.Name != attrs[prefix+"name"] || *branch.Commit.CommitId != attrs[prefix+"commit_id"] {
				return fmt.Errorf("branch %d is %s at %s, the service lists %s at %s", i, attrs[prefix+"name"], attrs[prefix+"commit_id"], *branch.Name, *branch.Commit.CommitId)
			}
		}
		url := gitPRStatusFixtureEvidenceURL(attrs["project_id"], attrs["repository_id"], "stats/branches?api-version=7.1")
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_repository_branches", url, branches)
		return nil
	}
}

// hclGitBranches is the repository of the fixture with its branches listed against the default branch and
// against the feature branch.
func hclGitBranches(repoName string) string {
	return gitPRStatusFixtureRepoHCL(repoName) + `
data "betterado_git_repository_branches" "test" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_repository_branches" "against_feature" {
  project_id        = data.betterado_project.test.id
  repository_id     = betterado_git_repository.test.id
  base_version      = "feature"
  base_version_type = "branch"
  depends_on        = [betterado_git_repository_file.change]
}
`
}

//go:build (all || data_git_merge_bases) && !exclude_data_git_merge_bases

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitMergeBasesNode    = "data.betterado_git_merge_bases.diverged"
	gitMergeBasesSelf    = "data.betterado_git_merge_bases.same"
	gitMergeBasesFeature = "data.betterado_git_commits.feature_tip"
	gitMergeBasesHistory = "data.betterado_git_commits.feature_history"
)

// TestAccDataSourceGitMergeBases_diverged reads the merge base of two branches that each hold a commit the
// other lacks: it is the commit they branched from. A commit with itself is its own merge base.
func TestAccDataSourceGitMergeBases_diverged(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitMergeBases(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitMergeBasesNode, "id"),
					resource.TestCheckResourceAttr(gitMergeBasesNode, "merge_base_commit_ids.#", "1"),
					resource.TestCheckResourceAttrPair(gitMergeBasesNode, "merge_base_commit_id", gitMergeBasesNode, "merge_base_commit_ids.0"),
					// feature holds the initial commit and one more: the merge base is the initial commit.
					resource.TestCheckResourceAttrPair(gitMergeBasesNode, "merge_base_commit_id", gitMergeBasesHistory, "commits.1.commit_id"),

					resource.TestCheckResourceAttr(gitMergeBasesSelf, "merge_base_commit_ids.#", "1"),
					resource.TestCheckResourceAttrPair(gitMergeBasesSelf, "merge_base_commit_id", gitMergeBasesFeature, "commits.0.commit_id"),

					checkGitMergeBasesAgainstTheService(),
				),
			},
			{
				Config:             hclGitMergeBases(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDataSourceGitMergeBases_rejectsAMalformedCommitID(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_git_merge_bases" "bad" {
  project_id      = "p"
  repository_id   = "r"
  commit_id       = "master"
  other_commit_id = "0000000000000000000000000000000000000000"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`full 40 character commit id`),
			},
		},
	})
}

// checkGitMergeBasesAgainstTheService reads the merge bases straight from the API and compares them.
func checkGitMergeBasesAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[gitMergeBasesNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitMergeBasesNode)
		}
		attrs := res.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		bases, err := clients.GitReposClient.GetMergeBases(context.Background(), git.GetMergeBasesArgs{
			Project:            converter.String(attrs["project_id"]),
			RepositoryNameOrId: converter.String(attrs["repository_id"]),
			CommitId:           converter.String(attrs["commit_id"]),
			OtherCommitId:      converter.String(attrs["other_commit_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the merge bases: %w", err)
		}
		if bases == nil || len(*bases) != 1 || (*bases)[0].CommitId == nil || *(*bases)[0].CommitId != attrs["merge_base_commit_ids.0"] {
			return fmt.Errorf("the service lists merge bases %v, the data source %s", bases, attrs["merge_base_commit_ids.0"])
		}
		url := fmt.Sprintf("%s/%s/_apis/git/repositories/%s/commits/%s/mergebases?otherCommitId=%s&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["repository_id"], attrs["commit_id"], attrs["other_commit_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_merge_bases", url, bases)
		return nil
	}
}

// hclGitMergeBases puts one commit on feature and one on master, so that neither holds the other.
func hclGitMergeBases(repoName string) string {
	return gitCommitsFixtureHCL(repoName) + `
resource "betterado_git_repository_file" "on_master" {
  repository_id = betterado_git_repository.test.id
  branch        = "refs/heads/master"
  file          = "master.md"
  content       = "a change on master"
  depends_on    = [betterado_git_repository_branch.feature]
}

data "betterado_git_commits" "feature_tip" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  max_commits   = 1
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "feature_history" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "feature"
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_commits" "master_tip" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  branch        = "master"
  max_commits   = 1
  depends_on    = [betterado_git_repository_file.on_master]
}

data "betterado_git_merge_bases" "diverged" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  commit_id       = data.betterado_git_commits.master_tip.commits[0].commit_id
  other_commit_id = data.betterado_git_commits.feature_tip.commits[0].commit_id
}

data "betterado_git_merge_bases" "same" {
  project_id      = data.betterado_project.test.id
  repository_id   = betterado_git_repository.test.id
  commit_id       = data.betterado_git_commits.feature_tip.commits[0].commit_id
  other_commit_id = data.betterado_git_commits.feature_tip.commits[0].commit_id
}
`
}

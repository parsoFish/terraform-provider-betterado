//go:build (all || data_git_pushes) && !exclude_data_git_pushes

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	gitPushesAllNode     = "data.betterado_git_pushes.all"
	gitPushesFeatureNode = "data.betterado_git_pushes.feature"
	gitPushesOneNode     = "data.betterado_git_pushes.one"
)

// TestAccDataSourceGitPushes_basic reads the push history of a repository: all of it, the pushes that
// updated one branch with their commits, and one push by its ID.
func TestAccDataSourceGitPushes_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPushes(repoName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitPushesAllNode, "id"),
					resource.TestCheckResourceAttrSet(gitPushesAllNode, "pushes.0.push_id"),
					resource.TestCheckResourceAttrSet(gitPushesAllNode, "pushes.0.date"),
					resource.TestCheckResourceAttrSet(gitPushesAllNode, "pushes.0.pushed_by.id"),
					resource.TestCheckResourceAttrSet(gitPushesAllNode, "pushes.0.pushed_by.display_name"),
					resource.TestCheckResourceAttr(gitPushesAllNode, "pushes.0.commits.#", "0"),
					// The branch was created by one push and the file committed to it by another, newest first.
					resource.TestCheckResourceAttr(gitPushesFeatureNode, "pushes.#", "2"),
					resource.TestCheckResourceAttr(gitPushesFeatureNode, "pushes.0.ref_updates.0.name", "refs/heads/feature"),
					resource.TestCheckResourceAttrSet(gitPushesFeatureNode, "pushes.0.ref_updates.0.old_object_id"),
					resource.TestCheckResourceAttr(gitPushesFeatureNode, "pushes.1.ref_updates.0.name", "refs/heads/feature"),
					resource.TestCheckResourceAttr(gitPushesFeatureNode, "pushes.1.ref_updates.0.old_object_id", "0000000000000000000000000000000000000000"),
					resource.TestCheckResourceAttrSet(gitPushesFeatureNode, "pushes.0.ref_updates.0.new_object_id"),
					resource.TestCheckResourceAttr(gitPushesFeatureNode, "pushes.0.commits.#", "1"),
					resource.TestCheckResourceAttrSet(gitPushesFeatureNode, "pushes.0.commits.0.commit_id"),
					resource.TestCheckResourceAttrSet(gitPushesFeatureNode, "pushes.0.commits.0.comment"),
					resource.TestCheckResourceAttrSet(gitPushesFeatureNode, "pushes.0.commits.0.author_name"),
					resource.TestCheckResourceAttrSet(gitPushesFeatureNode, "pushes.0.commits.0.author_date"),
					resource.TestCheckResourceAttr(gitPushesOneNode, "pushes.#", "1"),
					resource.TestCheckResourceAttrPair(gitPushesOneNode, "pushes.0.push_id", gitPushesFeatureNode, "pushes.0.push_id"),
					resource.TestCheckResourceAttrPair(gitPushesOneNode, "pushes.0.ref_updates.0.new_object_id", gitPushesFeatureNode, "pushes.0.ref_updates.0.new_object_id"),
					checkGitPushesAgainstTheService(),
				),
			},
			{
				Config:             hclGitPushes(repoName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitPushesAgainstTheService reads the pushes straight from the API and compares them.
func checkGitPushesAgainstTheService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		all, ok := s.RootModule().Resources[gitPushesAllNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPushesAllNode)
		}
		feature, ok := s.RootModule().Resources[gitPushesFeatureNode]
		if !ok {
			return fmt.Errorf("%s not found in the state", gitPushesFeatureNode)
		}
		attrs := all.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		pushes, err := clients.GitReposClient.GetPushes(context.Background(), git.GetPushesArgs{
			Project:      converter.String(attrs["project_id"]),
			RepositoryId: converter.String(attrs["repository_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the pushes: %w", err)
		}
		if pushes == nil || strconv.Itoa(len(*pushes)) != attrs["pushes.#"] {
			return fmt.Errorf("the service lists %v pushes, the data source %s", pushes, attrs["pushes.#"])
		}
		if got, want := attrs["pushes.0.push_id"], strconv.Itoa(*(*pushes)[0].PushId); got != want {
			return fmt.Errorf("the first push is %s, the service lists %s first", got, want)
		}
		if got := feature.Primary.Attributes["pushes.#"]; got != "2" {
			return fmt.Errorf("the pushes of the feature branch are %s", got)
		}
		url := gitPRStatusFixtureEvidenceURL(attrs["project_id"], attrs["repository_id"], "pushes?searchCriteria.includeRefUpdates=true&api-version=7.1")
		_ = testutils.CaptureLiveEvidence("acceptance-data-git_pushes", url, pushes)
		return nil
	}
}

// hclGitPushes is the repository of the fixture with the searches of its push history.
func hclGitPushes(repoName string) string {
	return gitPRStatusFixtureRepoHCL(repoName) + `
data "betterado_git_pushes" "all" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  depends_on    = [betterado_git_repository_file.change]
}

data "betterado_git_pushes" "feature" {
  project_id       = data.betterado_project.test.id
  repository_id    = betterado_git_repository.test.id
  ref_name         = "refs/heads/feature"
  commits_per_push = 5
  depends_on       = [betterado_git_repository_file.change]
}

data "betterado_git_pushes" "one" {
  project_id    = data.betterado_project.test.id
  repository_id = betterado_git_repository.test.id
  push_id       = data.betterado_git_pushes.feature.pushes[0].push_id
}
`
}

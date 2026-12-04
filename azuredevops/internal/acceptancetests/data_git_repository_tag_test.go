//go:build (all || data_git_repository_tag) && !exclude_data_git_repository_tag

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccGitRepositoryTagDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	suffix := testutils.GenerateResourceName()
	light, annotated := "light-"+suffix, "annotated-"+suffix

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepoTagDataSource(repoName, light, annotated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_git_repository_tag.light", "name", light),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.light", "object_id", "betterado_git_repository_tag.light", "object_id"),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.light", "peeled_object_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.light", "target_commit_id", "betterado_git_repository_branch.base", "last_commit_id"),
					resource.TestCheckNoResourceAttr("data.betterado_git_repository_tag.light", "annotated_tag.message"),
					resource.TestCheckNoResourceAttr("data.betterado_git_repository_tag.light", "tagged_date"),

					resource.TestCheckResourceAttr("data.betterado_git_repository_tag.annotated", "annotated_tag.message", "data source release"),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.annotated", "annotated_tag.tagger_name", "betterado_git_repository_tag.annotated", "annotated_tag.tagger_name"),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.annotated", "object_id", "betterado_git_repository_tag.annotated", "object_id"),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.annotated", "tagged_date", "betterado_git_repository_tag.annotated", "tagged_date"),
					resource.TestCheckResourceAttrPair("data.betterado_git_repository_tag.annotated", "peeled_object_id", "betterado_git_repository_branch.base", "last_commit_id"),
				),
			},
		},
	})
}

func TestAccGitRepositoryTagDataSource_missingTag(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepoTagBase(repoName) + `
data "betterado_git_repository_tag" "missing" {
  repository_id = betterado_git_repository.test.id
  name          = "does-not-exist"
  depends_on    = [betterado_git_repository_branch.base]
}
`,
				ExpectError: regexp.MustCompile(`Tag not found`),
			},
		},
	})
}

func hclGitRepoTagDataSource(repoName, light, annotated string) string {
	return hclGitRepoTagBase(repoName) + fmt.Sprintf(`
resource "betterado_git_repository_tag" "light" {
  repository_id    = betterado_git_repository.test.id
  name             = "%[1]s"
  target_commit_id = betterado_git_repository_branch.base.last_commit_id
}

resource "betterado_git_repository_tag" "annotated" {
  repository_id    = betterado_git_repository.test.id
  name             = "%[2]s"
  target_commit_id = betterado_git_repository_branch.base.last_commit_id
  annotated_tag = {
    message = "data source release"
  }
}

data "betterado_git_repository_tag" "light" {
  repository_id = betterado_git_repository.test.id
  name          = betterado_git_repository_tag.light.name
}

data "betterado_git_repository_tag" "annotated" {
  repository_id = betterado_git_repository.test.id
  name          = betterado_git_repository_tag.annotated.name
}
`, light, annotated)
}

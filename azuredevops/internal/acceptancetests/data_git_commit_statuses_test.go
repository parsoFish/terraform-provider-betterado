//go:build (all || data_git_commit_statuses) && !exclude_data_git_commit_statuses

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclGitCommitStatusesDataSource(repoName, filePath, message string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[4]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_file" "test" {
  repository_id  = betterado_git_repository.test.id
  branch         = "refs/heads/master"
  file           = %[2]q
  content        = "hello"
  commit_message = %[3]q
}

resource "betterado_git_repository_branch" "tip" {
  repository_id = betterado_git_repository.test.id
  name          = "tip"
  ref_branch    = "master"
  depends_on    = [betterado_git_repository_file.test]
}

data "betterado_git_commit_statuses" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  commit_id     = betterado_git_repository_branch.tip.last_commit_id
}

data "betterado_git_commit_statuses" "latest" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  commit_id     = betterado_git_repository_branch.tip.last_commit_id
  latest_only   = true
}

data "betterado_git_commit" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  commit_id     = betterado_git_repository_branch.tip.last_commit_id
}
`, repoName, filePath, message, SharedFixtureProjectName)
}

// postGitCommitStatuses posts two statuses with the same context (the second supersedes the first) and
// one with another context on the commit behind the data source, then waits until the service lists
// them. The statuses are deleted with the repository the test creates and destroys.
func postGitCommitStatuses(tfNode, contextName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		repositoryID := rs.Primary.Attributes["repository_id"]
		commitID := rs.Primary.Attributes["commit_id"]
		clients, err := gitCommitAccClient()
		if err != nil {
			return err
		}
		post := func(name string, state git.GitStatusState, description string) error {
			_, postErr := clients.GitReposClient.CreateCommitStatus(context.Background(), git.CreateCommitStatusArgs{
				RepositoryId: converter.String(repositoryID),
				CommitId:     converter.String(commitID),
				GitCommitStatusToCreate: &git.GitStatus{
					State:       &state,
					Description: converter.String(description),
					TargetUrl:   converter.String("https://example.invalid/" + name),
					Context:     &git.GitStatusContext{Name: converter.String(name), Genre: converter.String("betterado-test")},
				},
			})
			return postErr
		}
		for _, p := range []struct {
			name, description string
			state             git.GitStatusState
		}{
			{contextName, "first", git.GitStatusStateValues.Pending},
			{contextName, "second", git.GitStatusStateValues.Succeeded},
			{contextName + "-other", "other", git.GitStatusStateValues.Failed},
		} {
			if err := post(p.name, p.state, p.description); err != nil {
				return fmt.Errorf("posting status %q: %w", p.name, err)
			}
		}
		// The service is eventually consistent: wait until all three are listed.
		return testutils.EventuallyGone(func() error {
			got, listErr := clients.GitReposClient.GetStatuses(context.Background(), git.GetStatusesArgs{
				RepositoryId: converter.String(repositoryID),
				CommitId:     converter.String(commitID),
			})
			if listErr != nil {
				return listErr
			}
			if got == nil || len(*got) < 3 {
				return fmt.Errorf("the service lists %v of 3 posted statuses", got)
			}
			return nil
		})
	}
}

func checkGitCommitStatusesLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := gitCommitAccClient()
		if err != nil {
			return err
		}
		got, err := clients.GitReposClient.GetStatuses(context.Background(), git.GetStatusesArgs{
			RepositoryId: converter.String(rs.Primary.Attributes["repository_id"]),
			CommitId:     converter.String(rs.Primary.Attributes["commit_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the statuses: %w", err)
		}
		if got == nil || fmt.Sprint(len(*got)) != rs.Primary.Attributes["statuses.#"] {
			return fmt.Errorf("statuses.# is %s in state, the API lists %v", rs.Primary.Attributes["statuses.#"], got)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/git/repositories/%s/commits/%s/statuses?api-version=7.1", orgURL, rs.Primary.Attributes["repository_id"], rs.Primary.Attributes["commit_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-git-commit-statuses", url, got)
		return nil
	}
}

func TestAccGitCommitStatusesDataSource_basic(t *testing.T) {
	repoName := testutils.GenerateResourceName()
	filePath := "docs/" + testutils.GenerateResourceName() + ".txt"
	message := "commit " + testutils.GenerateResourceName()
	contextName := "ctx-" + strings.ToLower(testutils.GenerateResourceName())
	tf := "data.betterado_git_commit_statuses.test"
	latest := "data.betterado_git_commit_statuses.latest"
	commit := "data.betterado_git_commit.test"
	config := hclGitCommitStatusesDataSource(repoName, filePath, message)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitCommitRepositoryGone,
		Steps: []resource.TestStep{
			// A commit nobody posted a status on has none.
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "repository_id", "betterado_git_repository.test", "id"),
					resource.TestCheckResourceAttrWith(tf, "id", gitCommitIDHasRepositoryPrefix),
					resource.TestCheckResourceAttr(tf, "statuses.#", "0"),
					resource.TestCheckResourceAttr(commit, "statuses.#", "0"),
					postGitCommitStatuses(tf, contextName),
				),
			},
			// The data sources are read again and see what was posted.
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "statuses.#", "3"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "statuses.*", map[string]string{
						"context_name":  contextName,
						"context_genre": "betterado-test",
						"state":         "succeeded",
						"description":   "second",
						"target_url":    "https://example.invalid/" + contextName,
					}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "statuses.*", map[string]string{
						"context_name": contextName + "-other",
						"state":        "failed",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "statuses.*", map[string]string{
						"context_name": contextName,
						"state":        "pending",
					}),
					resource.TestCheckResourceAttrSet(tf, "statuses.0.id"),
					resource.TestCheckResourceAttrSet(tf, "statuses.0.creation_date"),
					resource.TestCheckResourceAttrSet(tf, "statuses.0.created_by"),
					// latest_only keeps the newest status of each context.
					resource.TestCheckResourceAttr(latest, "statuses.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(latest, "statuses.*", map[string]string{
						"context_name": contextName,
						"state":        "succeeded",
					}),
					// The commit data source carries the same statuses.
					resource.TestCheckResourceAttr(commit, "statuses.#", "3"),
					checkGitCommitStatusesLive(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

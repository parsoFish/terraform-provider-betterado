//go:build (all || resource_boards_github_connection_repos) && !exclude_resource_boards_github_connection_repos

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// boardsGithubRepoAccSecondEnv names a second GitHub repository URL for the update test.
const boardsGithubRepoAccSecondEnv = "AZDO_TEST_BOARDS_GITHUB_REPO_URL_2"

// boardsGithubReposAccHCL attaches the repositories to the connection of the shared fixture project.
func boardsGithubReposAccHCL(connection string, repoURLs ...string) string {
	quoted := make([]string, len(repoURLs))
	for i, u := range repoURLs {
		quoted[i] = fmt.Sprintf("%q", u)
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

resource "betterado_boards_github_connection_repos" "test" {
  project_id      = data.betterado_project.project.id
  connection_id   = "%s"
  repository_urls = [%s]
}
`, SharedFixtureProjectName, connection, strings.Join(quoted, ", "))
}

// boardsGithubReposAccDestroyed asserts the repositories are no longer attached
// after destroy. A connection that is gone counts as detached; any other error
// (authentication, server, network) fails the check.
func boardsGithubReposAccDestroyed(project, connection string, repoURLs ...string) error {
	return testutils.EventuallyGone(func() error {
		attached, err := boardsGithubReposAccAttached(project, connection)
		if err != nil {
			if utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, boardsGithubReposAccGoneTypeKey) {
				return nil
			}
			return fmt.Errorf("reading the repositories of connection %s after destroy: %w", connection, err)
		}
		for _, u := range repoURLs {
			for _, a := range attached {
				if a == strings.ToLower(strings.TrimRight(u, "/")) {
					return fmt.Errorf("repository %s is still attached after destroy", u)
				}
			}
		}
		return nil
	})
}

// boardsGithubReposAccGoneTypeKey is the type key of the 500 answer for a connection that does not exist.
const boardsGithubReposAccGoneTypeKey = "GitHubBoardsConnectionDoesNotExistException"

// boardsGithubReposAccAttached lists the repository URLs attached to the connection, straight from the API.
func boardsGithubReposAccAttached(project, connection string) ([]string, error) {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(connection)
	if err != nil {
		return nil, err
	}
	repos, err := clients.WorkItemTrackingClient.GetGithubConnectionRepositories(context.Background(), workitemtracking.GetGithubConnectionRepositoriesArgs{Project: &project, ConnectionId: &id})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range *repos {
		if r.GitHubRepositoryUrl != nil {
			out = append(out, strings.ToLower(strings.TrimRight(*r.GitHubRepositoryUrl, "/")))
		}
	}
	return out, nil
}

// boardsGithubReposAccCheckAttached asserts the repository is (want true) or is not attached to the connection.
func boardsGithubReposAccCheckAttached(node, repoURL string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		return testutils.EventuallyGone(func() error {
			attached, err := boardsGithubReposAccAttached(res.Primary.Attributes["project_id"], res.Primary.Attributes["connection_id"])
			if err != nil {
				return err
			}
			found := false
			for _, a := range attached {
				found = found || a == strings.ToLower(strings.TrimRight(repoURL, "/"))
			}
			if found != want {
				return fmt.Errorf("repository %s attached = %v, want %v (attached: %v)", repoURL, found, want, attached)
			}
			return nil
		})
	}
}

// TestAccBoardsGithubConnectionRepos_basic attaches a GitHub repository to an
// existing Boards GitHub connection, imports the resource and detaches the
// repository on destroy. A connection is made in the portal with a GitHub
// account, so the test needs one: it skips without both variables.
func TestAccBoardsGithubConnectionRepos_basic(t *testing.T) {
	connection, repoURL := os.Getenv(boardsGithubAccConnectionEnv), os.Getenv(boardsGithubAccRepoEnv)
	if connection == "" || repoURL == "" {
		t.Skipf("%s and %s not set: a Boards GitHub connection needs a GitHub account and is made in the portal", boardsGithubAccConnectionEnv, boardsGithubAccRepoEnv)
	}
	node := "betterado_boards_github_connection_repos.test"
	project := ResolveFixtureProjectID(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return boardsGithubReposAccDestroyed(project, connection, repoURL)
		},
		Steps: []resource.TestStep{
			{
				Config: boardsGithubReposAccHCL(connection, repoURL),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "connection_id", connection),
					resource.TestCheckResourceAttr(node, "repository_urls.#", "1"),
					resource.TestCheckTypeSetElemAttr(node, "repository_urls.*", repoURL),
					boardsGithubReposAccCheckAttached(node, repoURL, true),
					boardsGithubReposAccCaptureEvidence(project, connection),
				),
			},
			{
				Config:             boardsGithubReposAccHCL(connection, repoURL),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// boardsGithubReposAccCaptureEvidence records the live repositories of the connection once per run.
func boardsGithubReposAccCaptureEvidence(project, connection string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return err
		}
		id, err := uuid.Parse(connection)
		if err != nil {
			return err
		}
		repos, err := clients.WorkItemTrackingClient.GetGithubConnectionRepositories(context.Background(), workitemtracking.GetGithubConnectionRepositoriesArgs{Project: &project, ConnectionId: &id})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/githubconnections/%s/repos?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, connection)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-boards_github_connection_repos", url, repos)
		return nil
	}
}

// TestAccBoardsGithubConnectionRepos_update changes the managed set: it adds a
// second repository, then drops the first, and asserts each attach and detach
// by reading the connection back. It needs a second GitHub repository
// (AZDO_TEST_BOARDS_GITHUB_REPO_URL_2) next to the first.
func TestAccBoardsGithubConnectionRepos_update(t *testing.T) {
	connection, repoURL, repoURL2 := os.Getenv(boardsGithubAccConnectionEnv), os.Getenv(boardsGithubAccRepoEnv), os.Getenv(boardsGithubRepoAccSecondEnv)
	if connection == "" || repoURL == "" || repoURL2 == "" {
		t.Skipf("%s, %s and %s not set: a Boards GitHub connection needs a GitHub account and is made in the portal", boardsGithubAccConnectionEnv, boardsGithubAccRepoEnv, boardsGithubRepoAccSecondEnv)
	}
	node := "betterado_boards_github_connection_repos.test"
	project := ResolveFixtureProjectID(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			return boardsGithubReposAccDestroyed(project, connection, repoURL, repoURL2)
		},
		Steps: []resource.TestStep{
			{
				Config: boardsGithubReposAccHCL(connection, repoURL),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "repository_urls.#", "1"),
					boardsGithubReposAccCheckAttached(node, repoURL, true),
					boardsGithubReposAccCheckAttached(node, repoURL2, false),
				),
			},
			// Add the second repository.
			{
				Config: boardsGithubReposAccHCL(connection, repoURL, repoURL2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "repository_urls.#", "2"),
					resource.TestCheckTypeSetElemAttr(node, "repository_urls.*", repoURL),
					resource.TestCheckTypeSetElemAttr(node, "repository_urls.*", repoURL2),
					boardsGithubReposAccCheckAttached(node, repoURL, true),
					boardsGithubReposAccCheckAttached(node, repoURL2, true),
				),
			},
			// Drop the first: it is detached, the second stays.
			{
				Config: boardsGithubReposAccHCL(connection, repoURL2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "repository_urls.#", "1"),
					resource.TestCheckTypeSetElemAttr(node, "repository_urls.*", repoURL2),
					boardsGithubReposAccCheckAttached(node, repoURL, false),
					boardsGithubReposAccCheckAttached(node, repoURL2, true),
				),
			},
			{
				Config:             boardsGithubReposAccHCL(connection, repoURL2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBoardsGithubConnectionRepos_unknownConnection: attaching to a connection
// the project does not have fails with a clear error. The service is asked for the
// connection's repositories first and answers that it does not exist, so nothing is written.
func TestAccBoardsGithubConnectionRepos_unknownConnection(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      boardsGithubReposAccHCL(boardsGithubAccUnknownConnection, "https://github.com/octocat/hello-world"),
				ExpectError: regexp.MustCompile(`Error attaching repositories`),
			},
		},
	})
}

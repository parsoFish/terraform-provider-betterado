//go:build (all || resource_boards_github_connection_repos) && !exclude_resource_boards_github_connection_repos

package acceptancetests

import (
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
)

// boardsGithubReposAccHCL attaches the repository to the connection of the shared fixture project.
func boardsGithubReposAccHCL(connection, repoURL string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

resource "betterado_boards_github_connection_repos" "test" {
  project_id      = data.betterado_project.project.id
  connection_id   = "%s"
  repository_urls = ["%s"]
}
`, SharedFixtureProjectName, connection, repoURL)
}

// boardsGithubReposAccAttached lists the repository URLs attached to the connection, straight from the API.
func boardsGithubReposAccAttached(project, connection string) ([]string, error) {
	clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(connection)
	if err != nil {
		return nil, err
	}
	repos, err := clients.WorkItemTrackingClient.GetGithubConnectionRepositories(clients.Ctx, workitemtracking.GetGithubConnectionRepositoriesArgs{Project: &project, ConnectionId: &id})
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

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			attached, err := boardsGithubReposAccAttached(ResolveFixtureProjectID(t), connection)
			if err != nil {
				return nil // the connection itself is gone
			}
			for _, a := range attached {
				if a == strings.ToLower(strings.TrimRight(repoURL, "/")) {
					return fmt.Errorf("repository %s is still attached after destroy", repoURL)
				}
			}
			return nil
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

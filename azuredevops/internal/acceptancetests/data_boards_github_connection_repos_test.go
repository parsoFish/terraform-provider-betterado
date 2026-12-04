//go:build (all || data_boards_github_connection_repos) && !exclude_data_boards_github_connection_repos

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// boardsGithubAccRepoEnv names the variable holding the web URL of a GitHub
// repository the connection in AZDO_TEST_BOARDS_GITHUB_CONNECTION_ID can attach.
const boardsGithubAccRepoEnv = "AZDO_TEST_BOARDS_GITHUB_REPO_URL"

// boardsGithubAccUnknownConnection is a well-formed connection ID no project has.
const boardsGithubAccUnknownConnection = "9d8a1c3e-1111-4222-8333-444455556666"

// TestAccBoardsGithubConnectionReposDataSource_basic lists the repositories of an
// existing connection. It needs a connection made in the portal with a GitHub account.
func TestAccBoardsGithubConnectionReposDataSource_basic(t *testing.T) {
	connection := os.Getenv(boardsGithubAccConnectionEnv)
	if connection == "" {
		t.Skipf("%s not set: a Boards GitHub connection needs a GitHub account and is made in the portal", boardsGithubAccConnectionEnv)
	}
	tf := "data.betterado_boards_github_connection_repos.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_boards_github_connection_repos" "test" {
  project_id    = data.betterado_project.project.id
  connection_id = "%s"
}
`, SharedFixtureProjectName, connection)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "connection_id", connection),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "repositories.#"),
				),
			},
		},
	})
}

// TestAccBoardsGithubConnectionReposDataSource_unknownConnection: a connection the
// project does not have is an error, read against the live service.
func TestAccBoardsGithubConnectionReposDataSource_unknownConnection(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_boards_github_connection_repos" "missing" {
  project_id    = data.betterado_project.project.id
  connection_id = "%s"
}
`, SharedFixtureProjectName, boardsGithubAccUnknownConnection),
				ExpectError: regexp.MustCompile(`Error reading Boards GitHub connection repositories`),
			},
		},
	})
}

//go:build (all || data_boards_github_connections) && !exclude_data_boards_github_connections

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// boardsGithubAccConnectionEnv names the variable holding the ID of an existing
// Boards GitHub connection of the shared fixture project. A connection is made in
// the Azure DevOps portal with a GitHub account, so there is none to create.
const boardsGithubAccConnectionEnv = "AZDO_TEST_BOARDS_GITHUB_CONNECTION_ID"

// TestAccBoardsGithubConnectionsDataSource_basic lists the Boards GitHub
// connections of the shared fixture project. The list read works without a
// connection (it is empty); when AZDO_TEST_BOARDS_GITHUB_CONNECTION_ID names an
// existing connection of that project, the test also asserts its attributes.
func TestAccBoardsGithubConnectionsDataSource_basic(t *testing.T) {
	tf := "data.betterado_boards_github_connections.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_boards_github_connections" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)
	wantID := os.Getenv(boardsGithubAccConnectionEnv)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tf, "connections.#"),
					func(s *terraform.State) error {
						res := s.RootModule().Resources[tf]
						url := fmt.Sprintf("%s/%s/_apis/githubconnections?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.Attributes["project_id"])
						_ = testutils.CaptureLiveEvidence("acceptance-data-boards_github_connections", url, res.Primary.Attributes)
						if wantID == "" {
							return nil
						}
						for k, v := range res.Primary.Attributes {
							if strings.HasSuffix(k, ".id") && strings.HasPrefix(k, "connections.") && v == wantID {
								prefix := strings.TrimSuffix(k, ".id")
								for _, attr := range []string{"name", "authorization_type", "is_connection_valid"} {
									if res.Primary.Attributes[prefix+"."+attr] == "" {
										return fmt.Errorf("connection %s has no %s", wantID, attr)
									}
								}
								return nil
							}
						}
						return fmt.Errorf("connection %s (from %s) is not listed for the project", wantID, boardsGithubAccConnectionEnv)
					},
				),
			},
		},
	})
}

//go:build all || data_boards || data_board_charts || data_team_iterations || resource_board_options

package acceptancetests

import (
	"fmt"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// boardListsAccFixture is the project and the default team of the fixture project that the board
// list tests read. A team made by the test cannot be used: until a backlog iteration is chosen
// for it the service refuses every board read (TF400497), and the default team has one.
func boardListsAccFixture() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}
`, SharedFixtureProjectName)
}

// boardListsAccClient builds the client the checks read the service with.
func boardListsAccClient() (*client.AggregatedClient, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	return clients, nil
}

// boardListsAccAttrs returns the attributes of a data source of the state.
func boardListsAccAttrs(s *terraform.State, tfNode string) (map[string]string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", tfNode)
	}
	return rs.Primary.Attributes, nil
}

// boardListsAccURL builds the URL of a read the checks make, for the live evidence.
func boardListsAccURL(path string) string {
	return strings.TrimSuffix(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/" + path
}

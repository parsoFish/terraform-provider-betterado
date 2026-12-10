//go:build (all || data_board_column_suggested_values) && !exclude_data_board_column_suggested_values

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// checkBoardColumnSuggestedValuesLive asserts the data source lists, in order, the names the
// service returns for the project.
func checkBoardColumnSuggestedValuesLive(tfNode, project string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("building ADO client: %w", err)
		}
		live, err := clients.WorkClient.GetColumnSuggestedValues(context.Background(), work.GetColumnSuggestedValuesArgs{Project: converter.String(project)})
		if err != nil {
			return fmt.Errorf("reading the suggested values: %w", err)
		}
		if live == nil || len(*live) == 0 {
			return fmt.Errorf("the service returned no suggested column names")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-board-column-suggested-values",
			os.Getenv("AZDO_ORG_SERVICE_URL")+"/"+project+"/_apis/work/boardcolumns?api-version=7.1-preview.1", live)
		if got := rs.Primary.Attributes["values.#"]; got != strconv.Itoa(len(*live)) {
			return fmt.Errorf("state lists %s names, the service returns %d", got, len(*live))
		}
		for i, v := range *live {
			if v.Name == nil || rs.Primary.Attributes[fmt.Sprintf("values.%d.name", i)] != *v.Name {
				return fmt.Errorf("values.%d.name is %q, the service returns %v", i, rs.Primary.Attributes[fmt.Sprintf("values.%d.name", i)], v.Name)
			}
		}
		return nil
	}
}

// TestAccBoardColumnSuggestedValuesDataSource_basic reads the column names of the fixture
// project, and of the whole organization.
func TestAccBoardColumnSuggestedValuesDataSource_basic(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_board_column_suggested_values" "project" {
  project_id = data.betterado_project.project.id
}

data "betterado_board_column_suggested_values" "organization" {}
`, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_board_column_suggested_values.project", "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr("data.betterado_board_column_suggested_values.organization", "id", "organization"),
					checkBoardColumnSuggestedValuesLive("data.betterado_board_column_suggested_values.project", SharedFixtureProjectName),
					// Other tests add boards and columns to other projects while this one runs, so the
					// organization-wide list is only asserted to be filled.
					resource.TestCheckResourceAttrSet("data.betterado_board_column_suggested_values.organization", "values.0.name"),
				),
			},
		},
	})
}

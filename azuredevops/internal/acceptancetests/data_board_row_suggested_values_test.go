//go:build (all || data_board_row_suggested_values) && !exclude_data_board_row_suggested_values

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// checkBoardRowSuggestedValuesLive asserts the data source lists, in order, the names the service
// returns for the project. The list is empty until a board of the project has a named row.
func checkBoardRowSuggestedValuesLive(tfNode, project string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		live, err := clients.WorkClient.GetRowSuggestedValues(context.Background(), adowork.GetRowSuggestedValuesArgs{Project: converter.String(project)})
		if err != nil {
			return fmt.Errorf("reading the suggested values: %w", err)
		}
		if live == nil {
			return fmt.Errorf("the service returned no list")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-board-row-suggested-values",
			os.Getenv("AZDO_ORG_SERVICE_URL")+"/"+project+"/_apis/work/boardrows?api-version=7.1-preview.1", live)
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

// TestAccBoardRowSuggestedValuesDataSource_basic reads the row names of the fixture project, and of
// the whole organization.
func TestAccBoardRowSuggestedValuesDataSource_basic(t *testing.T) {
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_board_row_suggested_values" "project" {
  project_id = data.betterado_project.project.id
}

data "betterado_board_row_suggested_values" "organization" {}
`, SharedFixtureProjectName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_board_row_suggested_values.project", "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr("data.betterado_board_row_suggested_values.organization", "id", "organization"),
					checkBoardRowSuggestedValuesLive("data.betterado_board_row_suggested_values.project", SharedFixtureProjectName),
					// Other tests add boards with rows to other projects while this one runs, so the
					// organization-wide list is only asserted to be present.
					resource.TestCheckResourceAttrSet("data.betterado_board_row_suggested_values.organization", "values.#"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

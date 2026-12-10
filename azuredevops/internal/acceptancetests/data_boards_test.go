//go:build (all || data_boards) && !exclude_data_boards

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBoardsDataSource_basic lists the boards of the fixture project's default team and
// compares every element with what the service returns for the same team.
func TestAccBoardsDataSource_basic(t *testing.T) {
	tf := "data.betterado_boards.test"
	config := boardListsAccFixture() + `
data "betterado_boards" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(tf, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "data.betterado_team.default", "id"),
					resource.TestCheckResourceAttrSet(tf, "boards.0.id"),
					resource.TestCheckResourceAttr(tf, "boards.0.name", "Stories"),
					boardsAccCheckMatchesService(tf),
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

// boardsAccCheckMatchesService compares the boards of the data source with the service's answer.
func boardsAccCheckMatchesService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := boardListsAccAttrs(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := boardListsAccClient()
		if err != nil {
			return err
		}
		live, err := clients.WorkClient.GetBoards(context.Background(), adowork.GetBoardsArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the boards: %w", err)
		}
		if live == nil || len(*live) == 0 {
			return fmt.Errorf("the service returned no boards")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-boards",
			boardListsAccURL(attrs["project_id"]+"/"+attrs["team_id"]+"/_apis/work/boards?api-version=7.1-preview.1"), live)
		if got := attrs["boards.#"]; got != strconv.Itoa(len(*live)) {
			return fmt.Errorf("state lists %s boards, the service returns %d", got, len(*live))
		}
		for i, board := range *live {
			if board.Id == nil || board.Name == nil {
				return fmt.Errorf("the service returned a board without an id or a name: %+v", board)
			}
			if got := attrs[fmt.Sprintf("boards.%d.id", i)]; got != board.Id.String() {
				return fmt.Errorf("boards.%d.id is %q, the service returns %q", i, got, board.Id.String())
			}
			if got := attrs[fmt.Sprintf("boards.%d.name", i)]; got != *board.Name {
				return fmt.Errorf("boards.%d.name is %q, the service returns %q", i, got, *board.Name)
			}
		}
		return nil
	}
}

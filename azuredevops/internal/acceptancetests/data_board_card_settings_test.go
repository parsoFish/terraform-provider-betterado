//go:build (all || data_board_card_settings) && !exclude_data_board_card_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBoardCardSettingsDataSource_cards sets the card fields of the Features
// board of the fixture project's default team through the resource, and reads
// them back through the data source, once by board name and once by board id.
// The service's own answer is compared with what the data source reports.
func TestAccBoardCardSettingsDataSource_cards(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	teamID := boardCardSettingsDefaultTeamID(t, projectID)
	boardID := lookupBoardCardSettingsBoardID(t, projectID, teamID, "Features")
	before := readBoardCardSettingsBefore(t, projectID, "Features")
	ds := "data.betterado_board_card_settings.by_name"
	byID := "data.betterado_board_card_settings.by_id"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardCardSettingsRestored(before),
		Steps: []resource.TestStep{
			// The fields are written first and read back by the service's own answer,
			// which waits for the write to show: a data source read in the same apply
			// can land before it does.
			{
				Config: hclBoardCardSettingsDataSource(projectID, boardID, false),
				Check:  checkBoardCardSettingsMatchService("betterado_board_card_settings.test"),
			},
			{
				Config: hclBoardCardSettingsDataSource(projectID, boardID, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(ds, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}/Features$`)),
					resource.TestCheckResourceAttr(ds, "board", "Features"),
					resource.TestCheckResourceAttr(ds, "cards.#", "3"),
					resource.TestCheckResourceAttr(ds, "cards.0.work_item_type", "Feature"),
					resource.TestCheckResourceAttr(ds, "cards.0.field_identifier", "System.Title"),
					resource.TestCheckNoResourceAttr(ds, "cards.0.display_format"),
					resource.TestCheckResourceAttr(ds, "cards.1.field_identifier", "System.AssignedTo"),
					resource.TestCheckResourceAttr(ds, "cards.1.display_format", "AvatarOnly"),
					resource.TestCheckResourceAttr(ds, "cards.2.field_identifier", "System.Tags"),
					resource.TestCheckResourceAttr(byID, "cards.#", "3"),
					resource.TestCheckResourceAttrPair(byID, "cards.1.display_format", ds, "cards.1.display_format"),
					checkBoardCardSettingsMatchService(ds),
				),
			},
			{
				Config:             hclBoardCardSettingsDataSource(projectID, boardID, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclBoardCardSettingsDataSource(projectID, featuresBoardID string, withDataSources bool) string {
	config := hclBoardCardSettingsBase(projectID) + `
resource "betterado_board_card_settings" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  board      = "Features"

  cards = [
    { work_item_type = "Feature", field_identifier = "System.Title" },
    { work_item_type = "Feature", field_identifier = "System.AssignedTo", display_format = "AvatarOnly" },
    { work_item_type = "Feature", field_identifier = "System.Tags" },
  ]
}
`
	if !withDataSources {
		return config
	}
	return config + fmt.Sprintf(`
data "betterado_board_card_settings" "by_name" {
  project_id = betterado_board_card_settings.test.project_id
  team_id    = betterado_board_card_settings.test.team_id
  board      = betterado_board_card_settings.test.board
  depends_on = [betterado_board_card_settings.test]
}

data "betterado_board_card_settings" "by_id" {
  project_id = betterado_board_card_settings.test.project_id
  team_id    = betterado_board_card_settings.test.team_id
  board      = %[1]q
  depends_on = [betterado_board_card_settings.test]
}
`, featuresBoardID)
}

// lookupBoardCardSettingsBoardID reads the id of a board of the fixture
// project's default team, so the data source can be asked for it by id.
func lookupBoardCardSettingsBoardID(t *testing.T, projectID, teamID, boardName string) string {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	board, err := clients.WorkClient.GetBoard(context.Background(), adowork.GetBoardArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Id:      converter.String(boardName),
	})
	if err != nil || board == nil || board.Id == nil {
		t.Fatalf("reading board %q: %v", boardName, err)
	}
	return board.Id.String()
}

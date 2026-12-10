//go:build (all || resource_board_options) && !exclude_resource_board_options

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The Set Board Options call takes a map the API reference does not document and answers with no
// way to read it back, and its effect on a board cannot be undone from here. The test therefore
// runs only when the operator names the options to write, in two JSON objects of string values.
const (
	boardOptionsAccEnvInitial = "AZDO_TEST_BOARD_OPTIONS"
	boardOptionsAccEnvUpdated = "AZDO_TEST_BOARD_OPTIONS_UPDATED"
)

// boardOptionsAccFromEnv reads a JSON object of string values from an environment variable.
func boardOptionsAccFromEnv(t *testing.T, name string) string {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		t.Skipf("board options are undocumented and cannot be read back: %s not set", name)
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || len(parsed) == 0 {
		t.Fatalf("%s must be a JSON object of string values with at least one key: %v", name, err)
	}
	return raw
}

func boardOptionsAccConfig(optionsJSON string) string {
	return boardListsAccFixture() + fmt.Sprintf(`
resource "betterado_board_options" "test" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
  board      = "Stories"
  options    = jsondecode(%q)
}
`, optionsJSON)
}

// TestAccBoardOptions_basic writes the operator's options to the Stories board of the fixture
// project's default team, changes them, and imports the resource. The service has no read for the
// options, so the checks assert the state and that the board is still there after the destroy.
func TestAccBoardOptions_basic(t *testing.T) {
	initial := boardOptionsAccFromEnv(t, boardOptionsAccEnvInitial)
	updated := boardOptionsAccFromEnv(t, boardOptionsAccEnvUpdated)
	tf := "betterado_board_options.test"

	// Serial: the options belong to the one board of the shared default team.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             boardOptionsAccCheckBoardRemains,
		Steps: []resource.TestStep{
			{
				Config: boardOptionsAccConfig(initial),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "data.betterado_team.default", "id"),
					resource.TestCheckResourceAttr(tf, "board", "Stories"),
					resource.TestCheckResourceAttrSet(tf, "id"),
					boardOptionsAccCheckBoard(tf),
				),
			},
			{
				Config:             boardOptionsAccConfig(initial),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: boardOptionsAccConfig(updated),
				Check:  boardOptionsAccCheckBoard(tf),
			},
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"options"},
			},
		},
	})
}

// boardOptionsAccCheckBoard reads the board the resource addresses, the nearest thing to a
// read-back the API offers.
func boardOptionsAccCheckBoard(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := boardListsAccAttrs(s, tfNode)
		if err != nil {
			return err
		}
		clients, err := boardListsAccClient()
		if err != nil {
			return err
		}
		board, err := clients.WorkClient.GetBoard(context.Background(), adowork.GetBoardArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
			Id:      converter.String(attrs["board"]),
		})
		if err != nil {
			return fmt.Errorf("reading the board: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-board-options",
			boardListsAccURL(attrs["project_id"]+"/"+attrs["team_id"]+"/_apis/work/boards/"+attrs["board"]+"?api-version=7.1-preview.1"), board)
		return nil
	}
}

// boardOptionsAccCheckBoardRemains asserts that destroying the resource left the board in place:
// the API cannot delete board options, and a board cannot be deleted at all.
func boardOptionsAccCheckBoardRemains(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_board_options" {
			continue
		}
		clients, err := boardListsAccClient()
		if err != nil {
			return err
		}
		return testutils.EventuallyGone(func() error {
			board, err := clients.WorkClient.GetBoard(context.Background(), adowork.GetBoardArgs{
				Project: converter.String(rs.Primary.Attributes["project_id"]),
				Team:    converter.String(rs.Primary.Attributes["team_id"]),
				Id:      converter.String(rs.Primary.Attributes["board"]),
			})
			if err != nil {
				return fmt.Errorf("the board must still exist after the destroy: %w", err)
			}
			if board == nil || board.Id == nil {
				return fmt.Errorf("the board must still exist after the destroy")
			}
			return nil
		})
	}
	return nil
}

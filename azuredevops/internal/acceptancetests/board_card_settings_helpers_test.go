//go:build all || resource_board_card_settings || data_board_card_settings

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBoardCardSettingsBase(projectID string) string {
	return fmt.Sprintf(`
data "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}
`, projectID, SharedFixtureProjectName+" Team")
}

// readBoardCardSettingsBefore reads the card fields the board has before the
// test, so CheckDestroy can assert that destroy puts them back.
func readBoardCardSettingsBefore(t *testing.T, projectID, board string) map[string][]adowork.FieldSetting {
	t.Helper()
	got, err := getBoardCardSettingsLive(projectID, boardCardSettingsDefaultTeamID(t, projectID), board)
	if err != nil {
		t.Fatalf("reading the card settings before the test: %v", err)
	}
	if got.Cards == nil {
		return map[string][]adowork.FieldSetting{}
	}
	return *got.Cards
}

// boardCardSettingsDefaultTeamID reads the id of the fixture project's default team.
func boardCardSettingsDefaultTeamID(t *testing.T, projectID string) string {
	t.Helper()
	clients, err := testutils.GetDirectClient()
	if err != nil {
		t.Fatalf("building the client: %v", err)
	}
	team, err := clients.CoreClient.GetTeam(context.Background(), core.GetTeamArgs{
		ProjectId: converter.String(projectID),
		TeamId:    converter.String(SharedFixtureProjectName + " Team"),
	})
	if err != nil || team == nil || team.Id == nil {
		t.Fatalf("reading the default team of the fixture project: %v", err)
	}
	return team.Id.String()
}

// checkBoardCardSettingsMatchService compares the state with the card fields
// the service holds for the board, field by field, and captures the response as
// live evidence. The service is eventually consistent after a write, so a
// mismatch is checked again for a while before it fails the step.
func checkBoardCardSettingsMatchService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		captured := false
		return testutils.EventuallyGone(func() error {
			got, err := getBoardCardSettingsLive(attrs["project_id"], attrs["team_id"], attrs["board"])
			if err != nil {
				return err
			}
			if !captured {
				captured = true
				url := fmt.Sprintf("%s/%s/%s/_apis/work/boards/%s/cardsettings?api-version=7.1-preview.2",
					os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"], attrs["team_id"], attrs["board"])
				_ = testutils.CaptureLiveEvidence("acceptance-resource-board-card-settings", url, got)
			}
			return boardCardSettingsDiffFromService(attrs, got)
		})
	}
}

// boardCardSettingsDiffFromService returns the first difference between the
// state attributes of a card settings resource or data source and the service's
// answer.
func boardCardSettingsDiffFromService(attrs map[string]string, got *adowork.BoardCardSettings) error {
	byType := map[string][]adowork.FieldSetting{}
	if got.Cards != nil {
		byType = *got.Cards
	}
	total := 0
	for _, fields := range byType {
		total += len(fields)
	}
	if attrs["cards.#"] != strconv.Itoa(total) {
		return fmt.Errorf("state holds %s card fields, the service holds %d", attrs["cards.#"], total)
	}
	seen := map[string]int{}
	for i := 0; i < total; i++ {
		p := fmt.Sprintf("cards.%d.", i)
		wit := attrs[p+"work_item_type"]
		idx := seen[wit]
		seen[wit]++
		if idx >= len(byType[wit]) {
			return fmt.Errorf("state card field %d is the %dth of type %q, the service holds %d", i, idx+1, wit, len(byType[wit]))
		}
		field := byType[wit][idx]
		if converter.ToString(field.FieldIdentifier, "") != attrs[p+"field_identifier"] {
			return fmt.Errorf("%sfield_identifier is %q, the service says %q", p, attrs[p+"field_identifier"], converter.ToString(field.FieldIdentifier, ""))
		}
		if converter.ToString(field.DisplayFormat, "") != attrs[p+"display_format"] {
			return fmt.Errorf("%sdisplay_format is %q, the service says %q", p, attrs[p+"display_format"], converter.ToString(field.DisplayFormat, ""))
		}
	}
	return nil
}

func getBoardCardSettingsLive(projectID, teamID, board string) (*adowork.BoardCardSettings, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the client: %w", err)
	}
	got, err := clients.WorkClient.GetBoardCardSettings(context.Background(), adowork.GetBoardCardSettingsArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
		Board:   converter.String(board),
	})
	if err != nil {
		return nil, fmt.Errorf("reading card settings of board %q: %w", board, err)
	}
	if got == nil {
		return nil, fmt.Errorf("the service returned no card settings for board %q", board)
	}
	return got, nil
}

// checkBoardCardSettingsRestored asserts that the board shows the fields it had
// before the test once the resource is destroyed.
func checkBoardCardSettingsRestored(before map[string][]adowork.FieldSetting) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "betterado_board_card_settings" {
				continue
			}
			attrs := rs.Primary.Attributes
			return testutils.EventuallyGone(func() error {
				got, err := getBoardCardSettingsLive(attrs["project_id"], attrs["team_id"], attrs["board"])
				if err != nil {
					return err
				}
				now := map[string][]adowork.FieldSetting{}
				if got.Cards != nil {
					now = *got.Cards
				}
				for wit, want := range before {
					have := now[wit]
					if len(have) != len(want) {
						return fmt.Errorf("type %q has %d card fields after destroy, it had %d before", wit, len(have), len(want))
					}
					for i := range want {
						if converter.ToString(have[i].FieldIdentifier, "") != converter.ToString(want[i].FieldIdentifier, "") ||
							converter.ToString(have[i].DisplayFormat, "") != converter.ToString(want[i].DisplayFormat, "") {
							return fmt.Errorf("type %q field %d is %+v after destroy, it was %+v before", wit, i, have[i], want[i])
						}
					}
				}
				return nil
			})
		}
		return nil
	}
}

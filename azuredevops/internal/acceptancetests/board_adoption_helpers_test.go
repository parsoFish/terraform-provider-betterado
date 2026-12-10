//go:build all || resource_board_card_rules || data_board_card_rules || resource_board_chart || data_board_chart || resource_board_columns || resource_board_rows || resource_taskboard_columns

package acceptancetests

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// boardAdoptionAccDefaultTeamID reads the id of the fixture project's default
// team. The resources over a board's settings adopt them on create and put them
// back on destroy, so their tests record what the board holds before they start
// and check, after the destroy, that it holds that again.
func boardAdoptionAccDefaultTeamID(t *testing.T, projectID string) string {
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

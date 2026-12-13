//go:build (all || data_board_card_rules) && !exclude_data_board_card_rules

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBoardCardRulesDataSource_rules sets two rules on the Features board of
// the fixture project's default team through the resource, and reads them back
// through the data source, once by board name and once by board id. The
// service's own answer is compared with what the data source reports.
func TestAccBoardCardRulesDataSource_rules(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	ruleName := testutils.GenerateResourceName()
	boardID := lookupBoardCardRulesBoardID(t, projectID, "Features")
	teamID := boardAdoptionAccDefaultTeamID(t, projectID)
	prior := boardCardRulesAccRecord(t, projectID, teamID, "Features")
	ds := "data.betterado_board_card_rules.by_name"
	byID := "data.betterado_board_card_rules.by_id"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBoardCardRulesRestored(projectID, teamID, "Features", prior),
		Steps: []resource.TestStep{
			// The rules are written first and read back by the service's own answer,
			// which waits for the write to show: a data source read in the same apply
			// can land before it does.
			{
				Config: hclBoardCardRulesDataSource(projectID, ruleName, boardID, false),
				Check:  checkBoardCardRulesMatchService("betterado_board_card_rules.test"),
			},
			{
				Config: hclBoardCardRulesDataSource(projectID, ruleName, boardID, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(ds, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}/Features$`)),
					resource.TestCheckResourceAttr(ds, "board", "Features"),
					resource.TestCheckResourceAttr(ds, "rules.#", "2"),
					resource.TestCheckResourceAttr(ds, "rules.0.kind", "fill"),
					resource.TestCheckResourceAttr(ds, "rules.0.name", ruleName+"-fill"),
					resource.TestCheckResourceAttr(ds, "rules.0.is_enabled", "true"),
					resource.TestCheckResourceAttr(ds, "rules.0.filter", "[System.WorkItemType] = 'Feature' and [System.State] = 'New'"),
					resource.TestCheckResourceAttr(ds, "rules.0.settings.background-color", "#ffcccc"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.#", "2"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.0.field_name", "System.WorkItemType"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.0.index", "1"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.0.operator", "="),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.0.value", "Feature"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.1.field_name", "System.State"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.1.index", "2"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.1.logical_operator", "AND"),
					resource.TestCheckResourceAttr(ds, "rules.0.clauses.1.value", "New"),
					resource.TestCheckResourceAttr(ds, "rules.1.kind", "tagStyle"),
					resource.TestCheckResourceAttr(ds, "rules.1.name", ruleName+"-tag"),
					resource.TestCheckResourceAttr(ds, "rules.1.is_enabled", "false"),
					resource.TestCheckResourceAttr(ds, "rules.1.settings.background-color", "#ccffcc"),
					resource.TestCheckResourceAttr(byID, "rules.#", "2"),
					resource.TestCheckResourceAttrPair(byID, "rules.0.name", ds, "rules.0.name"),
					checkBoardCardRulesMatchService(ds),
				),
			},
			{
				Config:             hclBoardCardRulesDataSource(projectID, ruleName, boardID, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclBoardCardRulesDataSource(projectID, name, featuresBoardID string, withDataSources bool) string {
	config := hclBoardCardRulesBase(projectID) + fmt.Sprintf(`
resource "betterado_board_card_rules" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  board      = "Features"

  rules = [
    {
      kind   = "fill"
      name   = "%[1]s-fill"
      filter = "[System.WorkItemType] = 'Feature' and [System.State] = 'New'"
      settings = {
        "background-color" = "#ffcccc"
      }
    },
    {
      kind       = "tagStyle"
      name       = "%[1]s-tag"
      is_enabled = false
      settings = {
        "background-color" = "#ccffcc"
      }
    },
  ]
}

`, name)
	if !withDataSources {
		return config
	}
	return config + fmt.Sprintf(`
data "betterado_board_card_rules" "by_name" {
  project_id = betterado_board_card_rules.test.project_id
  team_id    = betterado_board_card_rules.test.team_id
  board      = betterado_board_card_rules.test.board
  depends_on = [betterado_board_card_rules.test]
}

data "betterado_board_card_rules" "by_id" {
  project_id = betterado_board_card_rules.test.project_id
  team_id    = betterado_board_card_rules.test.team_id
  board      = %[1]q
  depends_on = [betterado_board_card_rules.test]
}
`, featuresBoardID)
}

// lookupBoardCardRulesBoardID reads the id of a board of the fixture project's
// default team, so the data source can be asked for it by id.
func lookupBoardCardRulesBoardID(t *testing.T, projectID, boardName string) string {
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
	board, err := clients.WorkClient.GetBoard(context.Background(), adowork.GetBoardArgs{
		Project: converter.String(projectID),
		Team:    converter.String(team.Id.String()),
		Id:      converter.String(boardName),
	})
	if err != nil || board == nil || board.Id == nil {
		t.Fatalf("reading board %q: %v", boardName, err)
	}
	return board.Id.String()
}

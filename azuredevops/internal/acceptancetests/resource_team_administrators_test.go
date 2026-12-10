//go:build (all || resource_team_administrators) && !exclude_resource_team_administrators

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const teamAdministratorsNode = "betterado_team_administrators.team_administrators"

// teamAdministratorsTeamsTop is how many teams of a project the destroy check
// asks for in one list call.
const teamAdministratorsTeamsTop = 1000

// TestAccTeamAdministrators_CreateAndUpdate creates a team inside the
// betterado-standing-demo fixture project so that the captured evidence
// honestly references the standing-demo project GUID in its URL.
func TestAccTeamAdministrators_CreateAndUpdate(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	config1 := hclTeamAdministratorsInFixtureProject(projectID, teamName, 1)
	config2 := hclTeamAdministratorsInFixtureProject(projectID, teamName, 2)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamAdministratorsTeamGone,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamAdministratorsNode, "project_id"),
					resource.TestCheckResourceAttrSet(teamAdministratorsNode, "team_id"),
					resource.TestCheckResourceAttr(teamAdministratorsNode, "mode", "overwrite"),
					resource.TestCheckResourceAttr(teamAdministratorsNode, "administrators.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(teamAdministratorsNode, "administrators.*", "data.betterado_group.contributors", "descriptor"),
					captureTeamAdministratorsEvidence(teamAdministratorsNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config1,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamAdministratorsNode, "project_id"),
					resource.TestCheckResourceAttrSet(teamAdministratorsNode, "team_id"),
					resource.TestCheckResourceAttr(teamAdministratorsNode, "administrators.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(teamAdministratorsNode, "administrators.*", "data.betterado_group.contributors", "descriptor"),
					resource.TestCheckTypeSetElemAttrPair(teamAdministratorsNode, "administrators.*", "data.betterado_group.readers", "descriptor"),
				),
			},
			{
				Config:             config2,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<project_id>/<team_id>/<mode>": in overwrite mode every
			// administrator is adopted, so the imported state equals the stored one.
			{
				ResourceName:      teamAdministratorsNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: teamAdministratorsImportID("overwrite"),
			},
		},
	})
}

// TestAccTeamAdministrators_AddModeImport imports in the default add mode, where
// the administrators are every current administrator of the team.
func TestAccTeamAdministrators_AddModeImport(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	config := hclTeamAdministratorsAddMode(projectID, testutils.GenerateResourceName())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamAdministratorsTeamGone,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamAdministratorsNode, "mode", "add"),
					resource.TestCheckResourceAttr(teamAdministratorsNode, "administrators.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(teamAdministratorsNode, "administrators.*", "data.betterado_group.contributors", "descriptor"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      teamAdministratorsNode,
				ImportState:       true,
				ImportStateIdFunc: teamAdministratorsImportID(""),
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected one imported state, got %d", len(states))
					}
					attrs := states[0].Attributes
					if attrs["mode"] != "add" {
						return fmt.Errorf("imported mode = %q, want add", attrs["mode"])
					}
					// The managed administrator is among the adopted ones; the
					// team's creator may be listed as well.
					for key, value := range attrs {
						if strings.HasPrefix(key, "administrators.") && key != "administrators.#" && value != "" {
							return nil
						}
					}
					return fmt.Errorf("the import adopted no administrator: %v", attrs)
				},
			},
		},
	})
}

// teamAdministratorsImportID builds "<project_id>/<team_id>[/<mode>]" from the state.
func teamAdministratorsImportID(mode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[teamAdministratorsNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", teamAdministratorsNode)
		}
		id := rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["team_id"]
		if mode != "" {
			id += "/" + mode
		}
		return id, nil
	}
}

// checkTeamAdministratorsTeamGone asserts through the API that the team of
// every betterado_team_administrators is gone. A deleted team leaves the
// project's team list at once while a GET by id can answer for minutes, so the
// list is the authority.
func checkTeamAdministratorsTeamGone(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("checkTeamAdministratorsTeamGone: building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team_administrators" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"]
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(context.Background(), adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(teamAdministratorsTeamsTop),
			})
			if listErr != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, listErr)
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s is still listed in project %s", teamID, projectID)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// captureTeamAdministratorsEvidence captures live evidence of the team_administrators resource
// for the forge demo pipeline. Best-effort: never fails the test check.
func captureTeamAdministratorsEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		if orgURL == "" {
			return nil
		}
		projectID := rs.Primary.Attributes["project_id"]
		teamID := rs.Primary.Attributes["team_id"]
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil
		}
		team, err := clients.CoreClient.GetTeam(context.Background(), adocore.GetTeamArgs{
			ProjectId: &projectID,
			TeamId:    &teamID,
		})
		if err != nil || team == nil {
			return nil
		}
		apiURL := fmt.Sprintf("%s/_apis/projects/%s/teams/%s?api-version=7.1", orgURL, projectID, teamID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_team_administrators", apiURL, team)
		return nil
	}
}

// hclTeamAdministratorsInFixtureProject creates a team in the fixture project and
// assigns adminCount administrators from the project's built-in groups.
func hclTeamAdministratorsInFixtureProject(projectID, teamName string, adminCount int) string {
	adminsHCL := `data.betterado_group.contributors.descriptor`
	if adminCount >= 2 {
		adminsHCL = `data.betterado_group.contributors.descriptor,
    data.betterado_group.readers.descriptor`
	}
	return fmt.Sprintf(`
resource "betterado_team" "team" {
  project_id = %q
  name       = %q
}

data "betterado_group" "contributors" {
  project_id = %q
  name       = "Contributors"
}

data "betterado_group" "readers" {
  project_id = %q
  name       = "Readers"
}

resource "betterado_team_administrators" "team_administrators" {
  project_id = betterado_team.team.project_id
  team_id    = betterado_team.team.id
  mode       = "overwrite"
  administrators = [
    %s
  ]
}
`, projectID, teamName, projectID, projectID, adminsHCL)
}

// hclTeamAdministratorsAddMode manages one administrator of a fixture-project
// team in the default add mode.
func hclTeamAdministratorsAddMode(projectID, teamName string) string {
	return fmt.Sprintf(`
resource "betterado_team" "team" {
  project_id = %q
  name       = %q
}

data "betterado_group" "contributors" {
  project_id = %q
  name       = "Contributors"
}

resource "betterado_team_administrators" "team_administrators" {
  project_id = betterado_team.team.project_id
  team_id    = betterado_team.team.id
  administrators = [
    data.betterado_group.contributors.descriptor
  ]
}
`, projectID, teamName, projectID)
}

// TestAccTeamAdministrators_CreateAndUpdate_Overwrite shrinks the set in
// overwrite mode: the administrator that is no longer listed is removed. It runs
// on the fixture project, as a project of its own would count against the
// organisation's project cap.
func TestAccTeamAdministrators_CreateAndUpdate_Overwrite(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	both := hclTeamAdministratorsInFixtureProject(projectID, teamName, 2)
	readersOnly := hclTeamAdministratorsReadersOnly(projectID, teamName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamAdministratorsTeamGone,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamAdministratorsNode, "project_id"),
					resource.TestCheckResourceAttrSet(teamAdministratorsNode, "team_id"),
					resource.TestCheckResourceAttr(teamAdministratorsNode, "administrators.#", "2"),
				),
			},
			{
				Config:             both,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: readersOnly,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(teamAdministratorsNode, "administrators.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(teamAdministratorsNode, "administrators.*", "data.betterado_group.readers", "descriptor"),
				),
			},
			{
				Config:             readersOnly,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      teamAdministratorsNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: teamAdministratorsImportID("overwrite"),
			},
		},
	})
}

// hclTeamAdministratorsReadersOnly makes the project's Readers group the only
// administrator of a fixture-project team, in overwrite mode.
func hclTeamAdministratorsReadersOnly(projectID, teamName string) string {
	return fmt.Sprintf(`
resource "betterado_team" "team" {
  project_id = %q
  name       = %q
}

data "betterado_group" "contributors" {
  project_id = %q
  name       = "Contributors"
}

data "betterado_group" "readers" {
  project_id = %q
  name       = "Readers"
}

resource "betterado_team_administrators" "team_administrators" {
  project_id = betterado_team.team.project_id
  team_id    = betterado_team.team.id
  mode       = "overwrite"
  administrators = [
    data.betterado_group.readers.descriptor
  ]
}
`, projectID, teamName, projectID, projectID)
}

//go:build (all || resource_team_field_values) && !exclude_resource_team_field_values

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamFieldValuesAccFixture is the project, a team of its own and two areas under the
// project's root area. The team starts with no area paths: that is the state the
// service gives a team created through the API.
func teamFieldValuesAccFixture(teamName, areaOne, areaTwo string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = %[2]q
}

resource "betterado_area" "one" {
  project_id = data.betterado_project.project.id
  name       = %[3]q
}

resource "betterado_area" "two" {
  project_id = data.betterado_project.project.id
  name       = %[4]q
}
`, SharedFixtureProjectName, teamName, areaOne, areaTwo)
}

// teamFieldValuesAccAreaPath is the area path of a first-level area of the fixture project.
func teamFieldValuesAccAreaPath(area string) string {
	return SharedFixtureProjectName + `\` + area
}

// teamFieldValuesAccResourceConfig lists the two areas on the team: area one as the
// default with its children, area two as it is by default.
func teamFieldValuesAccResourceConfig(teamName, areaOne, areaTwo string) string {
	return teamFieldValuesAccFixture(teamName, areaOne, areaTwo) + `
resource "betterado_team_field_values" "test" {
  project_id    = data.betterado_project.project.id
  team_id       = betterado_team.test.id
  default_value = "${data.betterado_project.project.name}\\${betterado_area.one.name}"

  values = [
    {
      value            = "${data.betterado_project.project.name}\\${betterado_area.one.name}"
      include_children = true
    },
    {
      value = "${data.betterado_project.project.name}\\${betterado_area.two.name}"
    },
  ]
}
`
}

// teamFieldValuesAccUpdatedConfig moves the default to area two, takes the children of
// area one off the team and adds the project's root area.
func teamFieldValuesAccUpdatedConfig(teamName, areaOne, areaTwo string) string {
	return teamFieldValuesAccFixture(teamName, areaOne, areaTwo) + `
resource "betterado_team_field_values" "test" {
  project_id    = data.betterado_project.project.id
  team_id       = betterado_team.test.id
  default_value = "${data.betterado_project.project.name}\\${betterado_area.two.name}"

  values = [
    {
      value            = "${data.betterado_project.project.name}\\${betterado_area.one.name}"
      include_children = false
    },
    {
      value            = "${data.betterado_project.project.name}\\${betterado_area.two.name}"
      include_children = true
    },
    {
      value = data.betterado_project.project.name
    },
  ]
}
`
}

// teamFieldValuesAccLive reads the area paths straight from the API.
func teamFieldValuesAccLive(s *terraform.State, tfNode string) (*adowork.TeamFieldValues, string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building the client: %w", err)
	}
	projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"]
	got, err := clients.WorkClient.GetTeamFieldValues(clients.Ctx, adowork.GetTeamFieldValuesArgs{
		Project: converter.String(projectID),
		Team:    converter.String(teamID),
	})
	if err != nil {
		return nil, "", fmt.Errorf("reading the area paths of team %s: %w", teamID, err)
	}
	url := fmt.Sprintf("%s/%s/%s/_apis/work/teamsettings/teamfieldvalues?api-version=7.1-preview.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), SharedFixtureProjectName, teamID)
	return got, url, nil
}

// teamFieldValuesAccCheckLive asserts what the service holds: the default, the field
// and each area path with its include_children.
func teamFieldValuesAccCheckLive(tfNode, wantDefault string, want map[string]bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, url, err := teamFieldValuesAccLive(s, tfNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-team-field-values", url, got)
		if got.DefaultValue == nil || !strings.EqualFold(*got.DefaultValue, wantDefault) {
			return fmt.Errorf("live defaultValue = %v, want %q", got.DefaultValue, wantDefault)
		}
		if got.Field == nil || got.Field.ReferenceName == nil || *got.Field.ReferenceName != "System.AreaPath" {
			return fmt.Errorf("live field = %+v, want System.AreaPath", got.Field)
		}
		live := map[string]bool{}
		if got.Values != nil {
			for _, value := range *got.Values {
				if value.Value == nil {
					continue
				}
				live[strings.ToLower(*value.Value)] = value.IncludeChildren != nil && *value.IncludeChildren
			}
		}
		if len(live) != len(want) {
			return fmt.Errorf("live area paths = %v, want %v", live, want)
		}
		for path, includeChildren := range want {
			if got, ok := live[strings.ToLower(path)]; !ok || got != includeChildren {
				return fmt.Errorf("live area paths = %v, want %v", live, want)
			}
		}
		return nil
	}
}

// teamFieldValuesAccImportID is the "<project_id>/<team_id>" import address.
func teamFieldValuesAccImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["team_id"], nil
	}
}

// teamFieldValuesAccCheckDestroyed asserts through the API that the teams of the test are
// gone. The resource leaves the area paths on the team (the service refuses a team
// without any), so they go with the team. A deleted team disappears from the project's
// team list at once, but a GET by id can keep serving it for minutes, so the list is
// the authority, as it is for betterado_team.
func teamFieldValuesAccCheckDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("teamFieldValuesAccCheckDestroyed: building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team_field_values" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.Attributes["team_id"]
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(clients.Ctx, adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(teamTopForDestroyCheck),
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

// TestAccTeamFieldValuesResource_basic gives a new team two area paths, one with its
// children, and asserts what the service holds; then moves the default, flips
// include_children and adds a third area path in place, and imports it.
func TestAccTeamFieldValuesResource_basic(t *testing.T) {
	teamName, areaOne, areaTwo := testutils.GenerateResourceName(), testutils.GenerateResourceName(), testutils.GenerateResourceName()
	tf := "betterado_team_field_values.test"
	one, two := teamFieldValuesAccAreaPath(areaOne), teamFieldValuesAccAreaPath(areaTwo)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamFieldValuesAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: teamFieldValuesAccResourceConfig(teamName, areaOne, areaTwo),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(tf, "default_value", one),
					resource.TestCheckResourceAttr(tf, "field_reference_name", "System.AreaPath"),
					resource.TestCheckResourceAttr(tf, "values.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "values.*", map[string]string{"value": one, "include_children": "true"}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "values.*", map[string]string{"value": two, "include_children": "false"}),
					teamFieldValuesAccCheckLive(tf, one, map[string]bool{one: true, two: false}),
				),
			},
			{
				Config:             teamFieldValuesAccResourceConfig(teamName, areaOne, areaTwo),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: teamFieldValuesAccUpdatedConfig(teamName, areaOne, areaTwo),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "default_value", two),
					resource.TestCheckResourceAttr(tf, "values.#", "3"),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "values.*", map[string]string{"value": one, "include_children": "false"}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "values.*", map[string]string{"value": two, "include_children": "true"}),
					resource.TestCheckTypeSetElemNestedAttrs(tf, "values.*", map[string]string{"value": SharedFixtureProjectName, "include_children": "false"}),
					teamFieldValuesAccCheckLive(tf, two, map[string]bool{one: false, two: true, SharedFixtureProjectName: false}),
				),
			},
			{
				Config:             teamFieldValuesAccUpdatedConfig(teamName, areaOne, areaTwo),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: teamFieldValuesAccImportID(tf),
			},
		},
	})
}

// TestAccTeamFieldValuesResource_defaultMustBeAValue asserts the provider rejects, at
// plan time, a default that is not one of the area paths.
func TestAccTeamFieldValuesResource_defaultMustBeAValue(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_team_field_values" "test" {
  project_id    = "00000000-0000-0000-0000-000000000000"
  team_id       = "11111111-1111-1111-1111-111111111111"
  default_value = "Contoso Web\\Api"

  values = [
    {
      value = "Contoso Web\\Web"
    },
  ]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Default is not one of the area paths`),
			},
		},
	})
}

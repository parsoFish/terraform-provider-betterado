//go:build (all || data_teams) && !exclude_data_teams

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// teamsOrganisationOptInEnv names the opt-in for the organisation-scoped
// listing: the unscoped read walks every team of every project, so it is run
// only against an organisation the operator states holds fixture projects only.
const teamsOrganisationOptInEnv = "AZDO_TEST_TEAMS_ORG_FIXTURE_ONLY"

// TestAccTeams_DataSource_basic reads the teams of the betterado-standing-demo
// fixture project so that the captured evidence honestly references the standing-demo
// project GUID in its URL.
func TestAccTeams_DataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)

	tfNode := "data.betterado_teams.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTeamsDataSourceFixture(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "teams.#"),
					captureTeamsDataSourceEvidence(tfNode),
				),
			},
		},
	})
}

// captureTeamsDataSourceEvidence captures live evidence of the data_teams data source
// for the forge demo pipeline. Best-effort: never fails the test check.
func captureTeamsDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if orgURL == "" {
			return nil
		}
		projectID := rs.Primary.Attributes["project_id"]
		apiURL := fmt.Sprintf("%s/_apis/projects/%s/teams?api-version=7.1", orgURL, projectID)
		attrs := map[string]string{
			"project_id":  projectID,
			"teams_count": rs.Primary.Attributes["teams.#"],
		}
		_ = testutils.CaptureLiveEvidence("data-teams", apiURL, attrs)
		return nil
	}
}

// hclTeamsDataSourceFixture reads the teams from the betterado-standing-demo
// fixture project without creating any new project.
func hclTeamsDataSourceFixture(projectID string) string {
	return fmt.Sprintf(`
data "betterado_teams" "test" {
  project_id = %q
}
`, projectID)
}

// TestAccTeams_DataSource_listFields creates two teams in the fixture project
// and reads them back through the list: the read-only fields of every listed
// team, then the top, skip and mine selections.
func TestAccTeams_DataSource_listFields(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	nameA, nameB := testutils.GenerateResourceName(), testutils.GenerateResourceName()

	tfNode := "data.betterado_teams.test"
	teamsListed := func(name string) map[string]string {
		return map[string]string{
			"name":        name,
			"project_id":  projectID,
			"description": "listed by the teams data source",
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamsDataSourceList(projectID, nameA, nameB, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "teams.*", teamsListed(nameA)),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "teams.*", teamsListed(nameB)),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "teams.*", map[string]string{
						"name":         nameA,
						"project_name": SharedFixtureProjectName,
					}),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "teams.*.id", "betterado_team.a", "id"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "teams.*.descriptor", "betterado_team.a", "descriptor"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "teams.*.identity_descriptor", "betterado_team.a", "identity_descriptor"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "teams.*.identity_url", "betterado_team.a", "identity_url"),
					resource.TestCheckNoResourceAttr(tfNode, "top"),
					resource.TestCheckNoResourceAttr(tfNode, "mine"),
				),
			},
			{
				Config:             hclTeamsDataSourceList(projectID, nameA, nameB, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclTeamsDataSourceList(projectID, nameA, nameB, "top = 1\n  skip = 1"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "top", "1"),
					resource.TestCheckResourceAttr(tfNode, "skip", "1"),
					resource.TestCheckResourceAttr(tfNode, "teams.#", "1"),
				),
			},
			{
				Config: hclTeamsDataSourceList(projectID, nameA, nameB, "mine = true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "mine", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "teams.#"),
				),
			},
		},
	})
}

func hclTeamsDataSourceList(projectID, nameA, nameB, extra string) string {
	return fmt.Sprintf(`
resource "betterado_team" "a" {
  project_id  = %[1]q
  name        = %[2]q
  description = "listed by the teams data source"
}

resource "betterado_team" "b" {
  project_id  = %[1]q
  name        = %[3]q
  description = "listed by the teams data source"
}

data "betterado_teams" "test" {
  project_id = %[1]q
  %[4]s
  depends_on = [betterado_team.a, betterado_team.b]
}
`, projectID, nameA, nameB, extra)
}

// TestAccTeams_DataSource_organisationScope reads the teams without a
// project_id (the GetAllTeams route) and finds a team created in the fixture
// project among them. It skips unless the operator opts in, because the
// unscoped read touches every project of the organisation.
func TestAccTeams_DataSource_organisationScope(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	if os.Getenv(teamsOrganisationOptInEnv) == "" {
		t.Skip("Skip test due to " + teamsOrganisationOptInEnv + " not set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	tfNode := "data.betterado_teams.all"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamsDataSourceOrganisation(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "teams.#"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "teams.*", map[string]string{
						"name":         name,
						"project_id":   projectID,
						"project_name": SharedFixtureProjectName,
					}),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "teams.*.id", "betterado_team.a", "id"),
					resource.TestCheckTypeSetElemAttrPair(tfNode, "teams.*.descriptor", "betterado_team.a", "descriptor"),
				),
			},
			{
				Config:             hclTeamsDataSourceOrganisation(projectID, name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclTeamsDataSourceOrganisation(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_team" "a" {
  project_id  = %[1]q
  name        = %[2]q
  description = "listed by the organisation-scoped teams data source"
}

data "betterado_teams" "all" {
  depends_on = [betterado_team.a]
}
`, projectID, name)
}

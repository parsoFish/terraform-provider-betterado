//go:build (all || data_team) && !exclude_data_team

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTeam_DataSource_Basic reads the default team of the betterado-standing-demo
// fixture project so that the captured evidence honestly references the standing-demo
// project GUID in its URL.
func TestAccTeam_DataSource_Basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)

	tfNode := "data.betterado_team.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTeamDataSourceFixture(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "team_id", tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "administrators.#"),
					resource.TestCheckResourceAttrSet(tfNode, "members.#"),
					resource.TestCheckResourceAttr(tfNode, "project_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttrSet(tfNode, "identity_url"),
					resource.TestMatchResourceAttr(tfNode, "identity_descriptor", identityDescriptorPattern),
					captureTeamDataSourceEvidence(tfNode),
				),
			},
		},
	})
}

// TestAccTeam_DataSource_byTeamID looks a team up by its id, and by its name,
// and expects the same team and the same read-only attributes from both.
func TestAccTeam_DataSource_byTeamID(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	resTeam := "betterado_team.test"
	byID := "data.betterado_team.by_id"
	byName := "data.betterado_team.by_name"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTeamDataSourceByID(projectID, teamName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", resTeam, "id"),
					resource.TestCheckResourceAttrPair(byID, "team_id", resTeam, "id"),
					resource.TestCheckResourceAttr(byID, "name", teamName),
					resource.TestCheckResourceAttr(byID, "description", "looked up by id"),
					resource.TestCheckResourceAttrPair(byID, "descriptor", resTeam, "descriptor"),
					resource.TestCheckResourceAttrPair(byID, "project_name", resTeam, "project_name"),
					resource.TestCheckResourceAttrPair(byID, "identity_url", resTeam, "identity_url"),
					resource.TestCheckResourceAttrPair(byID, "identity_descriptor", resTeam, "identity_descriptor"),
					resource.TestMatchResourceAttr(byID, "identity_descriptor", identityDescriptorPattern),
					resource.TestCheckResourceAttrPair(byName, "team_id", resTeam, "id"),
					resource.TestCheckResourceAttrPair(byName, "identity_descriptor", resTeam, "identity_descriptor"),
				),
			},
		},
	})
}

// captureTeamDataSourceEvidence captures live evidence of the data_team data source
// for the forge demo pipeline. Best-effort: never fails the test check.
func captureTeamDataSourceEvidence(tfNode string) resource.TestCheckFunc {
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
		teamID := rs.Primary.Attributes["id"]
		apiURL := fmt.Sprintf("%s/_apis/projects/%s/teams/%s?api-version=7.1", orgURL, projectID, teamID)
		attrs := map[string]string{
			"id":                  teamID,
			"name":                rs.Primary.Attributes["name"],
			"project_id":          projectID,
			"project_name":        rs.Primary.Attributes["project_name"],
			"identity_url":        rs.Primary.Attributes["identity_url"],
			"identity_descriptor": rs.Primary.Attributes["identity_descriptor"],
		}
		_ = testutils.CaptureLiveEvidence("data-team", apiURL, attrs)
		return nil
	}
}

// hclTeamDataSourceFixture reads the default team from the betterado-standing-demo
// fixture project without creating any new project.
func hclTeamDataSourceFixture(projectID string) string {
	return fmt.Sprintf(`
data "betterado_team" "test" {
  project_id = %q
  name       = "betterado-standing-demo Team"
}
`, projectID)
}

func hclTeamDataSourceByID(projectID, teamName string) string {
	return fmt.Sprintf(`
resource "betterado_team" "test" {
  project_id  = %q
  name        = %q
  description = "looked up by id"
}

data "betterado_team" "by_id" {
  project_id = betterado_team.test.project_id
  team_id    = betterado_team.test.id
}

data "betterado_team" "by_name" {
  project_id = betterado_team.test.project_id
  name       = betterado_team.test.name

  depends_on = [betterado_team.test]
}
`, projectID, teamName)
}

//go:build (all || data_team_members) && !exclude_data_team_members

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const teamMembersDSAccNode = "data.betterado_team_members.test"

// teamMembersDSAccCheck asserts that the data source lists the Contributors
// group, with its identity details, and as many members as the service reports.
func teamMembersDSAccCheck(s *terraform.State) error {
	ds, ok := s.RootModule().Resources[teamMembersDSAccNode]
	if !ok {
		return fmt.Errorf("%s not found in state", teamMembersDSAccNode)
	}
	group, ok := s.RootModule().Resources["data.betterado_group.contributors"]
	if !ok {
		return fmt.Errorf("the contributors group is not in state")
	}
	wantDescriptor := group.Primary.Attributes["descriptor"]

	found := false
	for k, v := range ds.Primary.Attributes {
		if !strings.HasSuffix(k, ".descriptor") || !strings.HasPrefix(k, "members.") || v != wantDescriptor {
			continue
		}
		found = true
		prefix := strings.TrimSuffix(k, "descriptor")
		for _, attr := range []string{"id", "display_name", "unique_name", "is_team_admin"} {
			if ds.Primary.Attributes[prefix+attr] == "" {
				return fmt.Errorf("member %s has no %s", wantDescriptor, attr)
			}
		}
		if got := ds.Primary.Attributes[prefix+"display_name"]; !strings.Contains(got, "Contributors") {
			return fmt.Errorf("display_name of the contributors group is %q", got)
		}
		if got := ds.Primary.Attributes[prefix+"is_team_admin"]; got != "false" {
			return fmt.Errorf("the contributors group is not a team admin, got is_team_admin=%q", got)
		}
	}
	if !found {
		return fmt.Errorf("the contributors group %s is not among the members of the team", wantDescriptor)
	}

	clients, err := teamMembersAccClient()
	if err != nil {
		return err
	}
	live, err := teamMembersAccLive(clients, ds.Primary.Attributes["project_id"], ds.Primary.Attributes["team_id"])
	if err != nil {
		return err
	}
	if want := fmt.Sprint(len(live)); ds.Primary.Attributes["members.#"] != want {
		return fmt.Errorf("the data source lists %s members, the service reports %s", ds.Primary.Attributes["members.#"], want)
	}
	return nil
}

// TestAccTeamMembers_DataSource_Basic reads the members of a team created in
// the betterado-standing-demo fixture project.
func TestAccTeamMembers_DataSource_Basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	managed := hclTeamMembersAcc(projectID, teamName, "", "contributors")
	withData := managed + `
data "betterado_team_members" "test" {
  project_id = betterado_team.team.project_id
  team_id    = betterado_team.team.id
  depends_on = [betterado_team_members.team_members]
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             teamMembersAccCheckDestroy,
		Steps: []resource.TestStep{
			// The members are written first and read in a later step: the service's
			// membership reads lag a write.
			{
				Config: managed,
				Check:  teamMembersAccCheckLive(teamMembersAccNode, false),
			},
			{
				Config: withData,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(teamMembersDSAccNode, "id"),
					resource.TestCheckResourceAttrPair(teamMembersDSAccNode, "project_id", "betterado_team.team", "project_id"),
					resource.TestCheckResourceAttrPair(teamMembersDSAccNode, "team_id", "betterado_team.team", "id"),
					resource.TestCheckResourceAttrSet(teamMembersDSAccNode, "members.#"),
					teamMembersDSAccCheck,
					teamMembersAccEvidenceDataSource(teamMembersDSAccNode),
				),
			},
		},
	})
}

// teamMembersAccEvidenceDataSource captures the members API response behind the data source.
func teamMembersAccEvidenceDataSource(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		clients, err := teamMembersAccClient()
		if err != nil {
			return nil
		}
		live, err := teamMembersAccLive(clients, ds.Primary.Attributes["project_id"], ds.Primary.Attributes["team_id"])
		if err != nil {
			return nil
		}
		url := fmt.Sprintf("%s/_apis/projects/%s/teams/%s/members?api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), ds.Primary.Attributes["project_id"], ds.Primary.Attributes["team_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-team-members", url, live)
		return nil
	}
}

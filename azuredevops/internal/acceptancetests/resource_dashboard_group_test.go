//go:build (all || resource_dashboard_group) && !exclude_resource_dashboard_group

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// checkDashboardGroupLive asserts, against the service, the name and position of each dashboard (by Terraform
// address) and that the group carries a team permission; it records the live evidence once.
func checkDashboardGroupLive(groupNode string, want map[string][2]interface{}) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		group, url, err := dashboardGroupAccRead(s, groupNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-dashboard_group", url, group) //nolint:errcheck
		if group.TeamDashboardPermission == nil || *group.TeamDashboardPermission == "" {
			return fmt.Errorf("the service reports no team dashboard permission")
		}
		byID := map[string]azdodashboard.DashboardGroupEntry{}
		if group.DashboardEntries != nil {
			for _, entry := range *group.DashboardEntries {
				byID[strings.ToLower(entry.Id.String())] = entry
			}
		}
		for node, expected := range want {
			res, ok := s.RootModule().Resources[node]
			if !ok {
				return fmt.Errorf("did not find %s in the Terraform state", node)
			}
			entry, ok := byID[strings.ToLower(res.Primary.ID)]
			if !ok {
				return fmt.Errorf("dashboard %s (%s) is not in the team's group", node, res.Primary.ID)
			}
			if entry.Name == nil || *entry.Name != expected[0] {
				return fmt.Errorf("dashboard %s has name %v on the service, expected %v", node, entry.Name, expected[0])
			}
			if entry.Position == nil || *entry.Position != expected[1] {
				return fmt.Errorf("dashboard %s has position %v on the service, expected %v", node, entry.Position, expected[1])
			}
		}
		return nil
	}
}

func importDashboardGroupID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("not found: %s", node)
		}
		return fmt.Sprintf("%s/%s", res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"]), nil
	}
}

func TestAccDashboardGroup_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_dashboard_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardGroupDestroyed,
		Steps: []resource.TestStep{
			{
				// Positions are swapped against the order the dashboards were created in.
				Config: hclDashboardGroup(name, name+"-a", 2, name+"-b", 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttrPair(node, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttrSet(node, "team_dashboard_permission"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.#", "2"),
					resource.TestCheckResourceAttrPair(node, "dashboard_entries.0.dashboard_id", "betterado_dashboard.a", "id"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.name", name+"-a"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.position", "2"),
					resource.TestCheckResourceAttrPair(node, "dashboard_entries.1.dashboard_id", "betterado_dashboard.b", "id"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.position", "1"),
					checkDashboardGroupLive(node, map[string][2]interface{}{
						"betterado_dashboard.a": {name + "-a", 2},
						"betterado_dashboard.b": {name + "-b", 1},
					}),
				),
			},
			// Idempotency: re-plan produces no diff.
			{
				Config:             hclDashboardGroup(name, name+"-a", 2, name+"-b", 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: a new name and the other position for both dashboards.
			{
				Config: hclDashboardGroup(name, name+"-a-renamed", 1, name+"-b-renamed", 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.name", name+"-a-renamed"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.position", "1"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.name", name+"-b-renamed"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.position", "2"),
					checkDashboardGroupLive(node, map[string][2]interface{}{
						"betterado_dashboard.a": {name + "-a-renamed", 1},
						"betterado_dashboard.b": {name + "-b-renamed", 2},
					}),
				),
			},
			{
				Config:             hclDashboardGroup(name, name+"-a-renamed", 1, name+"-b-renamed", 2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateIdFunc: importDashboardGroupID(node),
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccDashboardGroup_unknownDashboard(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      hclDashboardGroupUnknownDashboard(name),
				ExpectError: regexp.MustCompile(`is not in the team's dashboard group`),
			},
		},
	})
}

func hclDashboardGroup(name, nameA string, positionA int, nameB string, positionB int) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_dashboard_group" "test" {
  project_id = data.betterado_project.test.id
  team_id    = betterado_team.test.id

  dashboard_entries = [
    {
      dashboard_id = betterado_dashboard.a.id
      name         = %[2]q
      position     = %[3]d
    },
    {
      dashboard_id = betterado_dashboard.b.id
      name         = %[4]q
      position     = %[5]d
    },
  ]
}
`, hclDashboardGroupTeam(name), nameA, positionA, nameB, positionB)
}

func hclDashboardGroupUnknownDashboard(name string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_dashboard_group" "test" {
  project_id = data.betterado_project.test.id
  team_id    = betterado_team.test.id

  dashboard_entries = [
    {
      dashboard_id = "00000000-0000-4000-8000-000000000000"
      position     = 1
    },
  ]

  depends_on = [betterado_dashboard.b]
}
`, hclDashboardGroupTeam(name))
}

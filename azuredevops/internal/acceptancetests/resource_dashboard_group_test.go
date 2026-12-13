//go:build (all || resource_dashboard_group) && !exclude_resource_dashboard_group

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/dashboardgroup"
)

// checkDashboardGroupLive asserts, against the service, the name and position of each dashboard (by Terraform
// address) and that the group carries a team permission.
func checkDashboardGroupLive(groupNode string, want map[string][2]interface{}) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		group, err := dashboardGroupAccRead(s, groupNode)
		if err != nil {
			return err
		}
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

// dashboardGroupAccPrior is the name and position a dashboard had before the group resource adopted it.
type dashboardGroupAccPrior struct {
	name     string
	position int
}

// dashboardGroupAccTeamEntries reads, through the API, the entries of the team's group by dashboard address.
func dashboardGroupAccTeamEntries(s *terraform.State, dashboards ...string) (map[string]dashboardGroupAccPrior, error) {
	team, ok := s.RootModule().Resources["betterado_team.test"]
	if !ok {
		return nil, fmt.Errorf("did not find betterado_team.test in the Terraform state")
	}
	clients, err := dashboardGroupAccClient()
	if err != nil {
		return nil, fmt.Errorf("getting client: %w", err)
	}
	group, err := clients.DashboardGroupClient.GetDashboardGroup(context.Background(), dashboardgroup.GetDashboardGroupArgs{
		Project: converter.String(team.Primary.Attributes["project_id"]),
		Team:    converter.String(team.Primary.ID),
	})
	if err != nil {
		return nil, err
	}
	byID := map[string]azdodashboard.DashboardGroupEntry{}
	if group.DashboardEntries != nil {
		for _, entry := range *group.DashboardEntries {
			byID[strings.ToLower(entry.Id.String())] = entry
		}
	}
	out := map[string]dashboardGroupAccPrior{}
	for _, node := range dashboards {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil, fmt.Errorf("did not find %s in the Terraform state", node)
		}
		entry, ok := byID[strings.ToLower(res.Primary.ID)]
		if !ok || entry.Name == nil || entry.Position == nil {
			return nil, fmt.Errorf("dashboard %s is not in the team's group with a name and a position", node)
		}
		out[node] = dashboardGroupAccPrior{name: *entry.Name, position: *entry.Position}
	}
	return out, nil
}

// dashboardGroupAccRecordPrior records the names and positions the dashboards have before the group
// resource adopts them.
func dashboardGroupAccRecordPrior(prior *map[string]dashboardGroupAccPrior) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := dashboardGroupAccTeamEntries(s, "betterado_dashboard.a", "betterado_dashboard.b")
		*prior = got
		return err
	}
}

// dashboardGroupAccCheckRestored asserts, through the API, that destroying the group resource (the team
// and its dashboards stay) put back the names and positions recorded before it adopted them.
func dashboardGroupAccCheckRestored(prior *map[string]dashboardGroupAccPrior) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			got, err := dashboardGroupAccTeamEntries(s, "betterado_dashboard.a", "betterado_dashboard.b")
			if err != nil {
				return err
			}
			for node, want := range *prior {
				if got[node] != want {
					return fmt.Errorf("dashboard %s is %+v after the group was destroyed, it was %+v before the group resource adopted it", node, got[node], want)
				}
			}
			return nil
		})
	}
}

// importedDashboardGroupHasEntries asserts that the imported group lists each wanted dashboard (by its
// unique name) with its position, and ignores any other dashboard of the team.
func importedDashboardGroupHasEntries(positionByName map[string]int) resource.ImportStateCheckFunc {
	return func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("expected one imported instance, got %d", len(states))
		}
		attrs := states[0].Attributes
		found := map[string]string{}
		for key, entryName := range attrs {
			if !strings.HasPrefix(key, "dashboard_entries.") || !strings.HasSuffix(key, ".name") {
				continue
			}
			found[entryName] = attrs[strings.TrimSuffix(key, ".name")+".position"]
		}
		for entryName, position := range positionByName {
			got, ok := found[entryName]
			if !ok {
				return fmt.Errorf("the imported group has no dashboard named %s", entryName)
			}
			if got != fmt.Sprint(position) {
				return fmt.Errorf("the imported dashboard %s has position %s, expected %d", entryName, got, position)
			}
		}
		return nil
	}
}

func TestAccDashboardGroup_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_dashboard_group.test"
	var prior map[string]dashboardGroupAccPrior

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardGroupDestroyed,
		Steps: []resource.TestStep{
			// The team and its dashboards alone: the names and positions the group resource will adopt are recorded.
			{
				Config: hclDashboardGroupTeam(name),
				Check:  dashboardGroupAccRecordPrior(&prior),
			},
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
				Config: hclDashboardGroup(name, name+"-a-new", 1, name+"-b-new", 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.name", name+"-a-new"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.position", "1"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.name", name+"-b-new"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.position", "2"),
					checkDashboardGroupLive(node, map[string][2]interface{}{
						"betterado_dashboard.a": {name + "-a-new", 1},
						"betterado_dashboard.b": {name + "-b-new", 2},
					}),
				),
			},
			{
				Config:             hclDashboardGroup(name, name+"-a-new", 1, name+"-b-new", 2),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateIdFunc: importDashboardGroupID(node),
				ImportStateVerify: true,
				// An imported group has no list of managed dashboards, so it reports every dashboard of the
				// team, including any the project already had; the entries are checked for the dashboards
				// this test made instead.
				ImportStateVerifyIgnore: []string{"dashboard_entries"},
				ImportStateCheck: importedDashboardGroupHasEntries(map[string]int{
					name + "-a-new": 1,
					name + "-b-new": 2,
				}),
			},
			// Destroying the group resource (the team and its dashboards stay) puts the recorded names and positions back.
			{
				Config: hclDashboardGroupTeam(name),
				Check:  dashboardGroupAccCheckRestored(&prior),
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
				ExpectError: regexp.MustCompile(`not in the team's\s+dashboard\s+group`),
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

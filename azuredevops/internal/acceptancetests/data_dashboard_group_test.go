//go:build (all || data_dashboard_group) && !exclude_data_dashboard_group

package acceptancetests

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// checkDashboardGroupDataMatchesService compares what the data source reports with the service.
func checkDashboardGroupDataMatchesService(dataNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		group, url, err := dashboardGroupAccRead(s, dataNode)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-dashboard_group", url, group) //nolint:errcheck
		res := s.RootModule().Resources[dataNode]
		if group.TeamDashboardPermission == nil ||
			res.Primary.Attributes["team_dashboard_permission"] != string(*group.TeamDashboardPermission) {
			return fmt.Errorf("team_dashboard_permission is %q, the service reports %v",
				res.Primary.Attributes["team_dashboard_permission"], group.TeamDashboardPermission)
		}
		return nil
	}
}

// dataDashboardGroupDefaultName is the name of the dashboard the service gives every team.
const dataDashboardGroupDefaultName = "Overview"

// checkDataDashboardGroupEntries asserts what the data source lists for the team of hclDashboardGroupTeam. The
// data source reports the group as the service lists it, and the service builds a team's default dashboard
// ("Overview") on the first read of its group, so whether the list holds it, and where it sits, depends on
// whether another read got there first. The two dashboards the test created are pinned by id (name, refresh interval, and a
// listed before b); the list may hold nothing else but the default.
func checkDataDashboardGroupEntries(node, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("did not find %s in the Terraform state", node)
		}
		pinned := map[string]string{
			"betterado_dashboard.a": name + "-a",
			"betterado_dashboard.b": name + "-b",
		}
		count, err := strconv.Atoi(res.Primary.Attributes["dashboard_entries.#"])
		if err != nil {
			return fmt.Errorf("dashboard_entries.# is %q: %w", res.Primary.Attributes["dashboard_entries.#"], err)
		}
		positions := map[string]int{}
		seen := 0
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("dashboard_entries.%d.", i)
			id := res.Primary.Attributes[prefix+"dashboard_id"]
			entryName := res.Primary.Attributes[prefix+"name"]
			address := dataDashboardGroupPinnedNode(s, pinned, id)
			if address == "" {
				if entryName != dataDashboardGroupDefaultName {
					return fmt.Errorf("dashboard_entries.%d is %q (%s): neither a dashboard of the test nor the team's default %q",
						i, entryName, id, dataDashboardGroupDefaultName)
				}
				continue
			}
			seen++
			if entryName != pinned[address] {
				return fmt.Errorf("%s is listed as %q, expected %q", address, entryName, pinned[address])
			}
			position, err := strconv.Atoi(res.Primary.Attributes[prefix+"position"])
			if err != nil {
				return fmt.Errorf("%s: position is %q: %w", address, res.Primary.Attributes[prefix+"position"], err)
			}
			if position < 1 {
				return fmt.Errorf("%s is listed at position %d, expected 1 or more", address, position)
			}
			if res.Primary.Attributes[prefix+"refresh_interval"] != "0" {
				return fmt.Errorf("%s has refresh_interval %q, expected 0", address, res.Primary.Attributes[prefix+"refresh_interval"])
			}
			positions[address] = position
		}
		if seen != len(pinned) {
			return fmt.Errorf("the list holds %d of the %d dashboards the test created", seen, len(pinned))
		}
		if count > len(pinned)+1 {
			return fmt.Errorf("dashboard_entries.# is %d: the two dashboards of the test and at most the default were expected", count)
		}
		if positions["betterado_dashboard.a"] >= positions["betterado_dashboard.b"] {
			return fmt.Errorf("dashboard a is at position %d, not before dashboard b at %d",
				positions["betterado_dashboard.a"], positions["betterado_dashboard.b"])
		}
		return nil
	}
}

// dataDashboardGroupPinnedNode names the pinned dashboard that has the id, or "".
func dataDashboardGroupPinnedNode(s *terraform.State, pinned map[string]string, id string) string {
	for node := range pinned {
		if r, ok := s.RootModule().Resources[node]; ok && strings.EqualFold(r.Primary.ID, id) {
			return node
		}
	}
	return ""
}

func TestAccDataDashboardGroup_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "data.betterado_dashboard_group.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataDashboardGroup(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "team_dashboard_permission"),
					checkDataDashboardGroupEntries(node, name),
					checkDashboardGroupDataMatchesService(node),
				),
			},
		},
	})
}

func hclDataDashboardGroup(name string) string {
	return fmt.Sprintf(`
%[1]s

data "betterado_dashboard_group" "test" {
  project_id = data.betterado_project.test.id
  team_id    = betterado_team.test.id

  depends_on = [betterado_dashboard.b]
}
`, hclDashboardGroupTeam(name))
}

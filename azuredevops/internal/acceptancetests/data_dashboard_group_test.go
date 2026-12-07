//go:build (all || data_dashboard_group) && !exclude_data_dashboard_group

package acceptancetests

import (
	"fmt"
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
					resource.TestCheckResourceAttr(node, "dashboard_entries.#", "2"),
					resource.TestCheckResourceAttrPair(node, "dashboard_entries.0.dashboard_id", "betterado_dashboard.a", "id"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.name", name+"-a"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.position", "1"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.0.refresh_interval", "0"),
					resource.TestCheckResourceAttrPair(node, "dashboard_entries.1.dashboard_id", "betterado_dashboard.b", "id"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.name", name+"-b"),
					resource.TestCheckResourceAttr(node, "dashboard_entries.1.position", "2"),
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

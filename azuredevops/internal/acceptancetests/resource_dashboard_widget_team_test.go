//go:build (all || resource_dashboard_widget) && !exclude_resource_dashboard_widget

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// TestAccDashboardWidget_team puts a widget on a dashboard of a team. The service refuses
// to delete the last dashboard of a team (VS402433) and removes a team's dashboards with
// the team, so the final step forgets the dashboard (a removed block that does not
// destroy it) after the widget is destroyed, and the team's own destroy takes the
// dashboard with it.
func TestAccDashboardWidget_team(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_dashboard_widget.test"

	first := dashboardWidgetWant{name: name, row: 1, column: 1, rows: 2, cols: 2, settings: `{"markdown":"team first"}`, versionMajor: 1, versionMinor: 0}
	second := dashboardWidgetWant{name: name + "-b", row: 2, column: 3, rows: 3, cols: 4, settings: `{"markdown":"team second"}`, versionMajor: 1, versionMinor: 0}

	// The widget's route, kept for the destroy check: the team's own destroy removes the
	// dashboard, so the state no longer names the widget by then.
	var widgetArgs dashboard.GetWidgetArgs
	remember := func(s *terraform.State) error {
		args, err := dashboardWidgetArgsOf(s, tfNode)
		if err != nil {
			return err
		}
		widgetArgs = args
		return nil
	}

	checks := func(want dashboardWidgetWant) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrPair(tfNode, "team_id", "betterado_team.test", "id"),
			resource.TestCheckResourceAttr(tfNode, "name", want.name),
			resource.TestCheckResourceAttr(tfNode, "position_row", fmt.Sprint(want.row)),
			resource.TestCheckResourceAttr(tfNode, "position_column", fmt.Sprint(want.column)),
			resource.TestCheckResourceAttr(tfNode, "size_row_span", fmt.Sprint(want.rows)),
			resource.TestCheckResourceAttr(tfNode, "size_column_span", fmt.Sprint(want.cols)),
			resource.TestCheckResourceAttr(tfNode, "settings", want.settings),
			checkDashboardWidgetLive(tfNode, want.verify),
			remember,
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(*terraform.State) error {
			if widgetArgs.WidgetId == nil {
				return fmt.Errorf("the team widget was never read back")
			}
			clients, err := getDashboardWidgetDirectClient()
			if err != nil {
				return fmt.Errorf("getting client: %w", err)
			}
			return testutils.EventuallyGone(func() error {
				_, err := clients.DashboardClient.GetWidget(context.Background(), widgetArgs)
				if err == nil {
					return fmt.Errorf("widget %s still exists", widgetArgs.WidgetId)
				}
				if !utils.ResponseWasNotFound(err) {
					return fmt.Errorf("unexpected error looking up widget %s: %w", widgetArgs.WidgetId, err)
				}
				return nil
			})
		},
		Steps: []resource.TestStep{
			{Config: hclDashboardWidgetTeam(name, first), Check: checks(first)},
			{Config: hclDashboardWidgetTeam(name, first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateIdFunc: importDashboardWidgetID(tfNode), ImportStateVerify: true},
			{Config: hclDashboardWidgetTeam(name, second), Check: checks(second)},
			{Config: hclDashboardWidgetTeam(name, second), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateIdFunc: importDashboardWidgetID(tfNode), ImportStateVerify: true},
			{Config: hclDashboardWidgetTeamForgetDashboard(name)},
		},
	})
}

func hclDashboardWidgetTeamBase(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s widget"
}
`, name, SharedFixtureProjectName)
}

func hclDashboardWidgetTeam(name string, w dashboardWidgetWant) string {
	return hclDashboardWidgetTeamBase(name) + fmt.Sprintf(`
resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  team_id    = betterado_team.test.id
  name       = "%[1]s"
}

resource "betterado_dashboard_widget" "test" {
  project_id             = data.betterado_project.test.id
  team_id                = betterado_team.test.id
  dashboard_id           = betterado_dashboard.test.id
  name                   = %[2]q
  contribution_id        = %[3]q
  position_row           = %[4]d
  position_column        = %[5]d
  size_row_span          = %[6]d
  size_column_span       = %[7]d
  settings               = %[8]q
  settings_version_major = %[9]d
  settings_version_minor = %[10]d
}
`, name, w.name, dashboardWidgetMarkdownContribution,
		w.row, w.column, w.rows, w.cols, w.settings, w.versionMajor, w.versionMinor)
}

// hclDashboardWidgetTeamForgetDashboard drops the widget (destroyed) and the dashboard
// (forgotten, not destroyed: it is the team's last one) from the configuration.
func hclDashboardWidgetTeamForgetDashboard(name string) string {
	return hclDashboardWidgetTeamBase(name) + `
removed {
  from = betterado_dashboard.test

  lifecycle {
    destroy = false
  }
}
`
}

//go:build (all || data_dashboard_widgets) && !exclude_data_dashboard_widgets

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	dashboardWidgetsAccMarkdown = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget"
	dashboardWidgetsAccSettings = `{"content":"listed by the data source"}`
)

// TestAccDataDashboardWidgets_widgets reads the widgets of a dashboard before
// and after a widget is placed on it. The widget is placed straight through the
// API (the dashboard is destroyed with the test, and takes its widgets with it),
// so the data source is tested on its own and not through a widget resource.
func TestAccDataDashboardWidgets_widgets(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_dashboard_widgets.test"
	config := hclDashboardWidgetsAcc(name)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardsAccDashboardGone,
		Steps: []resource.TestStep{
			// A new dashboard holds no widget. The check then places one on the dashboard.
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_dashboard.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "widgets.#", "0"),
					placeDashboardWidgetsAccWidget("betterado_dashboard.test", "Notes"),
				),
			},
			// The data source is read again on the next apply and lists the widget.
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "widgets.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.name", "Notes"),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.contribution_id", dashboardWidgetsAccMarkdown),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.position_row", "2"),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.position_column", "3"),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.size_row_span", "2"),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.size_column_span", "4"),
					resource.TestCheckResourceAttr(tfNode, "widgets.0.settings", dashboardWidgetsAccSettings),
					resource.TestCheckResourceAttrSet(tfNode, "widgets.0.id"),
					resource.TestCheckResourceAttrSet(tfNode, "widgets.0.etag"),
					resource.TestCheckResourceAttrSet(tfNode, "widgets.0.type_id"),
					resource.TestCheckResourceAttrSet(tfNode, "etag"),
					checkDashboardWidgetsAccMatchesAPI(tfNode),
				),
			},
			// Idempotency: re-plan produces no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// placeDashboardWidgetsAccWidget places one Markdown widget on the dashboard.
func placeDashboardWidgetsAccWidget(dashboardNode, widgetName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[dashboardNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dashboardNode)
		}
		dashboardID, err := uuid.Parse(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("dashboard ID %q: %w", rs.Primary.ID, err)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		row, column, rowSpan, columnSpan := 2, 3, 2, 4
		major, minor, patch := 1, 0, 0
		_, err = clients.DashboardClient.CreateWidget(context.Background(), azdodashboard.CreateWidgetArgs{
			Project:     converter.String(rs.Primary.Attributes["project_id"]),
			DashboardId: &dashboardID,
			Widget: &azdodashboard.Widget{
				Name:            converter.String(widgetName),
				ContributionId:  converter.String(dashboardWidgetsAccMarkdown),
				Position:        &azdodashboard.WidgetPosition{Row: &row, Column: &column},
				Size:            &azdodashboard.WidgetSize{RowSpan: &rowSpan, ColumnSpan: &columnSpan},
				Settings:        converter.String(dashboardWidgetsAccSettings),
				SettingsVersion: &azdodashboard.SemanticVersion{Major: &major, Minor: &minor, Patch: &patch},
			},
		})
		if err != nil {
			return fmt.Errorf("placing a widget on dashboard %s: %w", dashboardID, err)
		}
		return nil
	}
}

// checkDashboardWidgetsAccMatchesAPI reads the widgets straight from the API and
// asserts the state holds the same widget ids and the same list ETag.
func checkDashboardWidgetsAccMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		dashboardID, err := uuid.Parse(rs.Primary.Attributes["dashboard_id"])
		if err != nil {
			return fmt.Errorf("dashboard_id %q: %w", rs.Primary.Attributes["dashboard_id"], err)
		}
		project := rs.Primary.Attributes["project_id"]
		got, err := clients.DashboardClient.GetWidgets(context.Background(), azdodashboard.GetWidgetsArgs{
			Project:     converter.String(project),
			DashboardId: &dashboardID,
		})
		if err != nil {
			return fmt.Errorf("reading the widgets from the API: %w", err)
		}
		if got == nil || got.Widgets == nil || len(*got.Widgets) != 1 || (*got.Widgets)[0].Id == nil {
			return fmt.Errorf("the API returned %+v, want exactly one widget", got)
		}
		if id := rs.Primary.Attributes["widgets.0.id"]; id != (*got.Widgets)[0].Id.String() {
			return fmt.Errorf("widget id: state %q, API %s", id, (*got.Widgets)[0].Id)
		}
		if got.ETag == nil || len(*got.ETag) == 0 || (*got.ETag)[0] == "" {
			return fmt.Errorf("the API returned no ETag for a dashboard that holds a widget")
		}
		if etag := rs.Primary.Attributes["etag"]; etag != (*got.ETag)[0] {
			return fmt.Errorf("etag: state %q, API %q", etag, (*got.ETag)[0])
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/dashboard/dashboards/%s/widgets?api-version=7.1-preview.2", orgURL, project, dashboardID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-dashboard-widgets", url, got)
		return nil
	}
}

func hclDashboardWidgetsAcc(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
}

data "betterado_dashboard_widgets" "test" {
  project_id   = data.betterado_project.project.id
  dashboard_id = betterado_dashboard.test.id
}
`, name, SharedFixtureProjectName)
}

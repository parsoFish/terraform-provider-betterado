//go:build (all || data_dashboard_widget) && !exclude_data_dashboard_widget

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDashboardWidgetDataSource_basic reads back a widget created next to it.
func TestAccDashboardWidgetDataSource_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	resNode := "betterado_dashboard_widget.test"
	dsNode := "data.betterado_dashboard_widget.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardWidgetDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardWidgetDataSource(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsNode, "id", resNode, "id"),
					resource.TestCheckResourceAttr(dsNode, "name", name),
					resource.TestCheckResourceAttr(dsNode, "contribution_id", dashboardWidgetMarkdownContribution),
					resource.TestCheckResourceAttr(dsNode, "position_row", "2"),
					resource.TestCheckResourceAttr(dsNode, "position_column", "3"),
					resource.TestCheckResourceAttr(dsNode, "size_row_span", "1"),
					resource.TestCheckResourceAttr(dsNode, "size_column_span", "4"),
					resource.TestCheckResourceAttr(dsNode, "settings", `{"markdown":"from the data source"}`),
					resource.TestCheckResourceAttr(dsNode, "settings_version_major", "1"),
					resource.TestCheckResourceAttrPair(dsNode, "etag", resNode, "etag"),
					resource.TestCheckResourceAttrSet(dsNode, "type_id"),
					resource.TestCheckResourceAttrSet(dsNode, "dashboard_etag"),
					resource.TestCheckResourceAttrSet(dsNode, "loading_image_url"),
					resource.TestCheckResourceAttrSet(dsNode, "configuration_contribution_id"),
					resource.TestCheckResourceAttr(dsNode, "is_name_configurable", "false"),
					checkDashboardWidgetLive(resNode, func(w *dashboard.Widget) error {
						if w.Name == nil || *w.Name != name {
							return fmt.Errorf("the service holds name %v, want %q", w.Name, name)
						}
						return nil
					}),
				),
			},
		},
	})
}

func hclDashboardWidgetDataSource(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s"
}

resource "betterado_dashboard_widget" "test" {
  project_id             = data.betterado_project.test.id
  dashboard_id           = betterado_dashboard.test.id
  name                   = "%[1]s"
  contribution_id        = %[3]q
  position_row           = 2
  position_column        = 3
  size_row_span          = 1
  size_column_span       = 4
  settings               = jsonencode({ markdown = "from the data source" })
  settings_version_major = 1
}

data "betterado_dashboard_widget" "test" {
  project_id   = data.betterado_project.test.id
  dashboard_id = betterado_dashboard.test.id
  id           = betterado_dashboard_widget.test.id
}
`, name, SharedFixtureProjectName, dashboardWidgetMarkdownContribution)
}

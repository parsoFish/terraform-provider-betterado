//go:build (all || data_dashboard_widget_type) && !exclude_data_dashboard_widget_type

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dashboardWidgetTypeAccMarkdown is the contribution ID of the built-in
// Markdown widget, present in every organisation.
const dashboardWidgetTypeAccMarkdown = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget"

func TestAccDataDashboardWidgetType_markdown(t *testing.T) {
	tfNode := "data.betterado_dashboard_widget_type.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDashboardWidgetTypeAccMarkdown(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", dashboardWidgetTypeAccMarkdown),
					resource.TestCheckResourceAttr(tfNode, "contribution_id", dashboardWidgetTypeAccMarkdown),
					resource.TestCheckResourceAttr(tfNode, "name", "Markdown"),
					resource.TestCheckResourceAttr(tfNode, "publisher_name", "ms"),
					resource.TestCheckResourceAttr(tfNode, "configuration_required", "true"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "supported_scopes.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "supported_scopes.0", "project_Team"),
					resource.TestCheckResourceAttr(tfNode, "lightbox_options.resizable", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "uri"),
					resource.TestCheckResourceAttrSet(tfNode, "description"),
					resource.TestCheckResourceAttrSet(tfNode, "allowed_sizes.#"),
					resource.TestCheckResourceAttrSet(tfNode, "allowed_sizes.0.column_span"),
					resource.TestCheckResourceAttrSet(tfNode, "allowed_sizes.0.row_span"),
					resource.TestCheckResourceAttrSet(tfNode, "configuration_contribution_id"),
					checkDashboardWidgetTypeAccLive(tfNode),
				),
			},
			// Idempotency: re-plan produces no diff.
			{
				Config:             hclDashboardWidgetTypeAccMarkdown(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataDashboardWidgetType_organisation reads the same entry without a
// project: the catalogue is organisation-wide.
func TestAccDataDashboardWidgetType_organisation(t *testing.T) {
	tfNode := "data.betterado_dashboard_widget_type.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_dashboard_widget_type" "test" {
  contribution_id = %q
}
`, dashboardWidgetTypeAccMarkdown),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", "Markdown"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "allowed_sizes.#"),
				),
			},
		},
	})
}

func TestAccDataDashboardWidgetType_unknownContribution(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_dashboard_widget_type" "test" {
  contribution_id = "no.such.publisher.NoSuchWidget"
}
`,
				ExpectError: regexp.MustCompile(`VS402439|No widget metadata`),
			},
		},
	})
}

// checkDashboardWidgetTypeAccLive reads the catalogue entry straight from the
// API and asserts the state holds what the service holds.
func checkDashboardWidgetTypeAccLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		got, err := clients.DashboardClient.GetWidgetMetadata(context.Background(), azdodashboard.GetWidgetMetadataArgs{
			ContributionId: converter.String(dashboardWidgetTypeAccMarkdown),
			Project:        converter.String(rs.Primary.Attributes["project_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the widget type from the API: %w", err)
		}
		if got == nil || got.WidgetMetadata == nil {
			return fmt.Errorf("the API returned no metadata for %s", dashboardWidgetTypeAccMarkdown)
		}
		m := got.WidgetMetadata

		if m.Name == nil || rs.Primary.Attributes["name"] != *m.Name {
			return fmt.Errorf("name: state %q, API %v", rs.Primary.Attributes["name"], m.Name)
		}
		if m.AllowedSizes == nil || rs.Primary.Attributes["allowed_sizes.#"] != strconv.Itoa(len(*m.AllowedSizes)) {
			return fmt.Errorf("allowed_sizes: state holds %s, API %v", rs.Primary.Attributes["allowed_sizes.#"], m.AllowedSizes)
		}
		if m.LightboxOptions == nil || m.LightboxOptions.Width == nil ||
			rs.Primary.Attributes["lightbox_options.width"] != strconv.Itoa(*m.LightboxOptions.Width) {
			return fmt.Errorf("lightbox_options.width: state %q, API %v", rs.Primary.Attributes["lightbox_options.width"], m.LightboxOptions)
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/dashboard/widgettypes/%s?api-version=7.1-preview.1",
			orgURL, rs.Primary.Attributes["project_id"], dashboardWidgetTypeAccMarkdown)
		_ = testutils.CaptureLiveEvidence("acceptance-data-dashboard-widget-type", url, got)
		return nil
	}
}

func hclDashboardWidgetTypeAccMarkdown() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_dashboard_widget_type" "test" {
  project_id      = data.betterado_project.project.id
  contribution_id = %q
}
`, SharedFixtureProjectName, dashboardWidgetTypeAccMarkdown)
}

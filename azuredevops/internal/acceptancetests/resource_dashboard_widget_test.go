//go:build (all || resource_dashboard_widget) && !exclude_resource_dashboard_widget

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func captureDashboardWidgetEvidence(tfNode string) resource.TestCheckFunc {
	return checkDashboardWidgetLive(tfNode, func(w *dashboard.Widget) error {
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		getURL := fmt.Sprintf("%s/{project}/_apis/dashboard/dashboards/{dashboardId}/widgets/%s?api-version=7.1-preview.2", orgURL, w.Id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-dashboard-widget", getURL, w)
		return nil
	})
}

func importDashboardWidgetID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("not found: %s", tfNode)
		}
		a := res.Primary.Attributes
		if a["team_id"] != "" {
			return fmt.Sprintf("%s/%s/%s/%s", a["project_id"], a["team_id"], a["dashboard_id"], res.Primary.ID), nil
		}
		return fmt.Sprintf("%s/%s/%s", a["project_id"], a["dashboard_id"], res.Primary.ID), nil
	}
}

// dashboardWidgetWant is what the service must hold for the widget.
type dashboardWidgetWant struct {
	name                       string
	row, column, rows, cols    int
	settings                   string
	versionMajor, versionMinor int
}

func (w dashboardWidgetWant) verify(got *dashboard.Widget) error {
	str := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	num := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	if str(got.Name) != w.name {
		return fmt.Errorf("name %q, want %q", str(got.Name), w.name)
	}
	if got.Position == nil || num(got.Position.Row) != w.row || num(got.Position.Column) != w.column {
		return fmt.Errorf("position %+v, want row %d column %d", got.Position, w.row, w.column)
	}
	if got.Size == nil || num(got.Size.RowSpan) != w.rows || num(got.Size.ColumnSpan) != w.cols {
		return fmt.Errorf("size %+v, want rowSpan %d columnSpan %d", got.Size, w.rows, w.cols)
	}
	if !dashboardWidgetSameJSON(str(got.Settings), w.settings) {
		return fmt.Errorf("settings %s, want %s", str(got.Settings), w.settings)
	}
	if got.SettingsVersion == nil || num(got.SettingsVersion.Major) != w.versionMajor || num(got.SettingsVersion.Minor) != w.versionMinor {
		return fmt.Errorf("settingsVersion %+v, want %d.%d", got.SettingsVersion, w.versionMajor, w.versionMinor)
	}
	return nil
}

func TestAccDashboardWidget_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_dashboard_widget.test"

	first := dashboardWidgetWant{name: name, row: 1, column: 1, rows: 2, cols: 2, settings: `{"markdown":"first"}`, versionMajor: 1, versionMinor: 0}
	second := dashboardWidgetWant{name: name + "-b", row: 2, column: 3, rows: 3, cols: 4, settings: `{"markdown":"second"}`, versionMajor: 2, versionMinor: 1}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardWidgetDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardWidgetBasic(name, first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "dashboard_id", "betterado_dashboard.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttr(tfNode, "contribution_id", dashboardWidgetMarkdownContribution),
					resource.TestCheckResourceAttr(tfNode, "position_row", "1"),
					resource.TestCheckResourceAttr(tfNode, "position_column", "1"),
					resource.TestCheckResourceAttr(tfNode, "size_row_span", "2"),
					resource.TestCheckResourceAttr(tfNode, "size_column_span", "2"),
					resource.TestCheckResourceAttr(tfNode, "settings", first.settings),
					resource.TestCheckResourceAttr(tfNode, "settings_version_major", "1"),
					resource.TestCheckResourceAttr(tfNode, "settings_version_minor", "0"),
					resource.TestCheckResourceAttrSet(tfNode, "etag"),
					checkDashboardWidgetLive(tfNode, first.verify),
					captureDashboardWidgetEvidence(tfNode),
				),
			},
			{
				Config:             hclDashboardWidgetBasic(name, first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importDashboardWidgetID(tfNode),
				ImportStateVerify: true,
			},
			{
				Config: hclDashboardWidgetBasic(name, second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", second.name),
					resource.TestCheckResourceAttr(tfNode, "position_row", "2"),
					resource.TestCheckResourceAttr(tfNode, "position_column", "3"),
					resource.TestCheckResourceAttr(tfNode, "size_row_span", "3"),
					resource.TestCheckResourceAttr(tfNode, "size_column_span", "4"),
					resource.TestCheckResourceAttr(tfNode, "settings", second.settings),
					resource.TestCheckResourceAttr(tfNode, "settings_version_major", "2"),
					resource.TestCheckResourceAttr(tfNode, "settings_version_minor", "1"),
					checkDashboardWidgetLive(tfNode, second.verify),
				),
			},
			{
				Config:             hclDashboardWidgetBasic(name, second),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importDashboardWidgetID(tfNode),
				ImportStateVerify: true,
			},
		},
	})
}

func hclDashboardWidgetBasic(name string, w dashboardWidgetWant) string {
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
  name                   = %[3]q
  contribution_id        = %[4]q
  position_row           = %[5]d
  position_column        = %[6]d
  size_row_span          = %[7]d
  size_column_span       = %[8]d
  settings               = %[9]q
  settings_version_major = %[10]d
  settings_version_minor = %[11]d
}
`, name, SharedFixtureProjectName, w.name, dashboardWidgetMarkdownContribution,
		w.row, w.column, w.rows, w.cols, w.settings, w.versionMajor, w.versionMinor)
}

// TestAccDashboardWidget_minimal sets only what is required: the service places the
// widget itself and defaults the rest, and the plan stays empty.
func TestAccDashboardWidget_minimal(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_dashboard_widget.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardWidgetDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardWidgetMinimal(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", name),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "position_row"),
					resource.TestCheckResourceAttrSet(tfNode, "position_column"),
					resource.TestCheckResourceAttr(tfNode, "size_row_span", "1"),
					resource.TestCheckResourceAttr(tfNode, "size_column_span", "2"),
					resource.TestCheckResourceAttrSet(tfNode, "settings_version_major"),
					resource.TestCheckResourceAttrSet(tfNode, "etag"),
					resource.TestCheckResourceAttrSet(tfNode, "dashboard_etag"),
					resource.TestCheckResourceAttr(tfNode, "is_name_configurable", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "type_id"),
					resource.TestCheckResourceAttrSet(tfNode, "loading_image_url"),
					resource.TestCheckResourceAttrSet(tfNode, "configuration_contribution_id"),
					resource.TestCheckResourceAttrSet(tfNode, "configuration_contribution_relative_id"),
					checkDashboardWidgetLive(tfNode, func(w *dashboard.Widget) error {
						if w.TypeId == nil || *w.TypeId == "" || w.ConfigurationContributionId == nil {
							return fmt.Errorf("the service holds no type id or configuration contribution: %+v", w)
						}
						return nil
					}),
				),
			},
			{
				Config:             hclDashboardWidgetMinimal(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importDashboardWidgetID(tfNode),
				ImportStateVerify: true,
			},
		},
	})
}

// dashboardWidgetOptions is the second group of writable attributes of a widget.
type dashboardWidgetOptions struct {
	artifactID   string
	versionPatch int
}

func (o dashboardWidgetOptions) verify(w *dashboard.Widget) error {
	if w.ArtifactId == nil || *w.ArtifactId != o.artifactID {
		return fmt.Errorf("artifactId %v, want %q", w.ArtifactId, o.artifactID)
	}
	if w.SettingsVersion == nil || w.SettingsVersion.Patch == nil || *w.SettingsVersion.Patch != o.versionPatch {
		return fmt.Errorf("settingsVersion %+v, want patch %d", w.SettingsVersion, o.versionPatch)
	}
	return nil
}

// TestAccDashboardWidget_options sets the attributes whose service defaults differ
// (artifact_id, settings version patch), then changes each.
func TestAccDashboardWidget_options(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_dashboard_widget.test"

	first := dashboardWidgetOptions{artifactID: "artifact-" + name, versionPatch: 3}
	second := dashboardWidgetOptions{artifactID: "other-" + name, versionPatch: 4}

	checks := func(o dashboardWidgetOptions) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, "artifact_id", o.artifactID),
			resource.TestCheckResourceAttr(tfNode, "settings_version_patch", fmt.Sprint(o.versionPatch)),
			checkDashboardWidgetLive(tfNode, o.verify),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardWidgetDestroyed,
		Steps: []resource.TestStep{
			{Config: hclDashboardWidgetOptions(name, first), Check: checks(first)},
			{Config: hclDashboardWidgetOptions(name, first), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateIdFunc: importDashboardWidgetID(tfNode), ImportStateVerify: true},
			{Config: hclDashboardWidgetOptions(name, second), Check: checks(second)},
			{Config: hclDashboardWidgetOptions(name, second), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tfNode, ImportState: true, ImportStateIdFunc: importDashboardWidgetID(tfNode), ImportStateVerify: true},
		},
	})
}

func hclDashboardWidgetMinimal(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s"
}

resource "betterado_dashboard_widget" "test" {
  project_id       = data.betterado_project.test.id
  dashboard_id     = betterado_dashboard.test.id
  name             = "%[1]s"
  contribution_id  = %[3]q
  size_row_span    = 1
  size_column_span = 2
}
`, name, SharedFixtureProjectName, dashboardWidgetMarkdownContribution)
}

func hclDashboardWidgetOptions(name string, o dashboardWidgetOptions) string {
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
  artifact_id            = %[4]q
  settings_version_patch = %[5]d
  size_row_span          = 1
  size_column_span       = 1
}
`, name, SharedFixtureProjectName, dashboardWidgetMarkdownContribution,
		o.artifactID, o.versionPatch)
}

// TestAccDashboardWidget_siblings puts two widgets on one dashboard: Terraform writes
// them concurrently, and the service answers a write that loses against the other
// with a version conflict the resource has to ride out, on create and on update.
func TestAccDashboardWidget_siblings(t *testing.T) {
	name := testutils.GenerateResourceName()
	nodeA, nodeB := "betterado_dashboard_widget.a", "betterado_dashboard_widget.b"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardWidgetDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardWidgetSiblings(name, "one"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeA, "name", name+"-a-one"),
					resource.TestCheckResourceAttr(nodeB, "name", name+"-b-one"),
					checkDashboardWidgetLive(nodeA, func(w *dashboard.Widget) error { return dashboardWidgetNameIs(w, name+"-a-one") }),
					checkDashboardWidgetLive(nodeB, func(w *dashboard.Widget) error { return dashboardWidgetNameIs(w, name+"-b-one") }),
				),
			},
			{
				Config: hclDashboardWidgetSiblings(name, "two"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeA, "name", name+"-a-two"),
					resource.TestCheckResourceAttr(nodeB, "name", name+"-b-two"),
					checkDashboardWidgetLive(nodeA, func(w *dashboard.Widget) error { return dashboardWidgetNameIs(w, name+"-a-two") }),
					checkDashboardWidgetLive(nodeB, func(w *dashboard.Widget) error { return dashboardWidgetNameIs(w, name+"-b-two") }),
				),
			},
			{
				Config:             hclDashboardWidgetSiblings(name, "two"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func dashboardWidgetNameIs(w *dashboard.Widget, want string) error {
	if w.Name == nil || *w.Name != want {
		return fmt.Errorf("the service holds name %v, want %q", w.Name, want)
	}
	return nil
}

func hclDashboardWidgetSiblings(name, suffix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s"
}

resource "betterado_dashboard_widget" "a" {
  project_id       = data.betterado_project.test.id
  dashboard_id     = betterado_dashboard.test.id
  name             = "%[1]s-a-%[4]s"
  contribution_id  = %[3]q
  position_row     = 1
  position_column  = 1
  size_row_span    = 1
  size_column_span = 2
}

resource "betterado_dashboard_widget" "b" {
  project_id       = data.betterado_project.test.id
  dashboard_id     = betterado_dashboard.test.id
  name             = "%[1]s-b-%[4]s"
  contribution_id  = %[3]q
  position_row     = 3
  position_column  = 1
  size_row_span    = 1
  size_column_span = 2
}
`, name, SharedFixtureProjectName, dashboardWidgetMarkdownContribution, suffix)
}

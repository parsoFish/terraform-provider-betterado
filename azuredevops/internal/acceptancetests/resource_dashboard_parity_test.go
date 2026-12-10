//go:build (all || resource_dashboard) && !exclude_resource_dashboard

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// dashboardParityGet reads the dashboard the resource at tfNode manages, straight
// from the service.
func dashboardParityGet(s *terraform.State, tfNode string) (*dashboard.Dashboard, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := getDirectDashboardClient()
	if err != nil {
		return nil, fmt.Errorf("getting client: %w", err)
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("parsing dashboard id %q: %w", res.Primary.ID, err)
	}
	args := dashboard.GetDashboardArgs{
		Project:     converter.String(res.Primary.Attributes["project_id"]),
		DashboardId: &id,
	}
	if team := res.Primary.Attributes["team_id"]; team != "" {
		args.Team = converter.String(team)
	}
	return clients.DashboardClient.GetDashboard(context.Background(), args)
}

// dashboardParityCheckService asserts what the service holds for the dashboard.
func dashboardParityCheckService(tfNode, wantName, wantDescription string, wantPosition int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := dashboardParityGet(s, tfNode)
		if err != nil {
			return err
		}
		if got.Name == nil || *got.Name != wantName {
			return fmt.Errorf("service name is %v, want %q", got.Name, wantName)
		}
		description := ""
		if got.Description != nil {
			description = *got.Description
		}
		if description != wantDescription {
			return fmt.Errorf("service description is %q, want %q", description, wantDescription)
		}
		if wantPosition > 0 && (got.Position == nil || *got.Position != wantPosition) {
			return fmt.Errorf("service position is %v, want %d", got.Position, wantPosition)
		}
		return nil
	}
}

// dashboardParityCheckETagMatches asserts the etag and modified_date in state
// are the ones the service reports.
func dashboardParityCheckETagMatches(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := dashboardParityGet(s, tfNode)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		if got.ETag == nil || attrs["etag"] != *got.ETag {
			return fmt.Errorf("state etag is %q, service etag is %v", attrs["etag"], got.ETag)
		}
		if got.ModifiedBy == nil || attrs["modified_by"] != got.ModifiedBy.String() {
			return fmt.Errorf("state modified_by is %q, service modifiedBy is %v", attrs["modified_by"], got.ModifiedBy)
		}
		return nil
	}
}

// dashboardParityDeleteOutOfBand removes the dashboard behind tfNode without
// Terraform, to see the next plan notice it.
func dashboardParityDeleteOutOfBand(t *testing.T, tfNode string, state **terraform.State) func() {
	return func() {
		res, ok := (*state).RootModule().Resources[tfNode]
		if !ok {
			t.Fatalf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectDashboardClient()
		if err != nil {
			t.Fatalf("getting client: %v", err)
		}
		id := uuid.MustParse(res.Primary.ID)
		if err := clients.DashboardClient.DeleteDashboard(context.Background(), dashboard.DeleteDashboardArgs{
			Project:     converter.String(res.Primary.Attributes["project_id"]),
			DashboardId: &id,
		}); err != nil {
			t.Fatalf("deleting dashboard %s: %v", id, err)
		}
	}
}

// dashboardParityTeamHCL is a team with a first dashboard and a second one whose
// position and name are under test. The first dashboard is destroyed last so
// that the second never is the last of its team.
func dashboardParityTeamHCL(name, secondName, secondAttrs string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[2]s dashboard"
}

resource "betterado_dashboard" "first" {
  project_id = data.betterado_project.test.id
  name       = "%[2]s-a"
  team_id    = betterado_team.test.id
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = %[3]q
  team_id    = betterado_team.test.id
  %[4]s

  depends_on = [betterado_dashboard.first]
}
`, SharedFixtureProjectName, name, secondName, secondAttrs)
}

// TestAccDashboard_team_position sets a non-default position on create, moves the
// dashboard on update (through the group, the single-dashboard update ignores
// it) and reads the position back from the service.
func TestAccDashboard_team_position(t *testing.T) {
	name := testutils.GenerateResourceName()
	second := name + "-b"
	renamed := name + "-c"

	tfNode := "betterado_dashboard.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardDestroyed,
		Steps: []resource.TestStep{
			{
				Config: dashboardParityTeamHCL(name, second, "position = 3"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "position", "3"),
					dashboardParityCheckService(tfNode, second, "", 3),
					dashboardParityCheckETagMatches(tfNode),
				),
			},
			{
				Config:             dashboardParityTeamHCL(name, second, "position = 3"),
				ExpectNonEmptyPlan: false,
				PlanOnly:           true,
			},
			{
				// Move and rename in one apply.
				Config: dashboardParityTeamHCL(name, renamed, "position = 2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "position", "2"),
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					dashboardParityCheckService(tfNode, renamed, "", 2),
				),
			},
			{
				Config:             dashboardParityTeamHCL(name, renamed, "position = 2"),
				ExpectNonEmptyPlan: false,
				PlanOnly:           true,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateIdFunc: importDashboardId(tfNode),
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccDashboard_descriptionSurvivesAnUpdate renames a dashboard with the
// description left out of the configuration: the description the service holds
// must not be blanked.
func TestAccDashboard_descriptionSurvivesAnUpdate(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-r"

	tfNode := "betterado_dashboard.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardProjectComplete(name),
				Check: resource.ComposeTestCheckFunc(
					dashboardParityCheckService(tfNode, name, "description", 0),
				),
			},
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}
`, renamed, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "description", "description"),
					resource.TestCheckResourceAttr(tfNode, "refresh_interval", "5"),
					dashboardParityCheckService(tfNode, renamed, "description", 0),
					dashboardParityCheckETagMatches(tfNode),
				),
			},
		},
	})
}

// TestAccDashboard_refreshIntervalAcceptsAnyValue: the service takes any
// refresh interval, so the provider must not restrict it to the portal's 0 and 5.
func TestAccDashboard_refreshIntervalAcceptsAnyValue(t *testing.T) {
	name := testutils.GenerateResourceName()

	tfNode := "betterado_dashboard.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id       = data.betterado_project.test.id
  name             = %[1]q
  refresh_interval = 10
}
`, name, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "refresh_interval", "10"),
				),
			},
		},
	})
}

// TestAccDashboard_deletedOutsideTerraform deletes the dashboard behind
// Terraform's back: the next apply must recreate it rather than fail.
func TestAccDashboard_deletedOutsideTerraform(t *testing.T) {
	name := testutils.GenerateResourceName()

	tfNode := "betterado_dashboard.test"
	var last *terraform.State
	remember := func(s *terraform.State) error {
		last = s
		return nil
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardProjectBasic(name),
				Check:  resource.ComposeTestCheckFunc(checkDashboardExist(name), remember),
			},
			{
				PreConfig: dashboardParityDeleteOutOfBand(t, tfNode, &last),
				Config:    hclDashboardProjectBasic(name),
				Check:     resource.ComposeTestCheckFunc(checkDashboardExist(name), remember),
			},
		},
	})
}

// dashboardParityAddWidget adds a widget to the dashboard behind tfNode without
// Terraform, as the portal would.
func dashboardParityAddWidget(t *testing.T, tfNode string, state **terraform.State) func() {
	return func() {
		res, ok := (*state).RootModule().Resources[tfNode]
		if !ok {
			t.Fatalf("resource %s not found in state", tfNode)
		}
		clients, err := getDirectDashboardClient()
		if err != nil {
			t.Fatalf("getting client: %v", err)
		}
		id := uuid.MustParse(res.Primary.ID)
		row, column, rowSpan, columnSpan := 1, 1, 1, 2
		_, err = clients.DashboardClient.CreateWidget(context.Background(), dashboard.CreateWidgetArgs{
			Project:     converter.String(res.Primary.Attributes["project_id"]),
			DashboardId: &id,
			Widget: &dashboard.Widget{
				Name:           converter.String("Work links"),
				ContributionId: converter.String("ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.WorkLinksWidget"),
				Position:       &dashboard.WidgetPosition{Row: &row, Column: &column},
				Size:           &dashboard.WidgetSize{RowSpan: &rowSpan, ColumnSpan: &columnSpan},
			},
		})
		if err != nil {
			t.Fatalf("adding a widget to dashboard %s: %v", id, err)
		}
	}
}

// dashboardParityCheckWidgets asserts the service holds this many widgets on
// the dashboard.
func dashboardParityCheckWidgets(tfNode string, want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got, err := dashboardParityGet(s, tfNode)
		if err != nil {
			return err
		}
		n := 0
		if got.Widgets != nil {
			n = len(*got.Widgets)
		}
		if n != want {
			return fmt.Errorf("service holds %d widgets on the dashboard, want %d", n, want)
		}
		return nil
	}
}

// TestAccDashboard_updateKeepsWidgets adds a widget outside Terraform and then
// updates the dashboard: the update must neither wipe the widget nor miss it in
// widget_ids.
func TestAccDashboard_updateKeepsWidgets(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-r"

	tfNode := "betterado_dashboard.test"
	var last *terraform.State
	remember := func(s *terraform.State) error {
		last = s
		return nil
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardProjectBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "widget_ids.#", "0"),
					remember,
				),
			},
			{
				PreConfig: dashboardParityAddWidget(t, tfNode, &last),
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
}
`, renamed, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "widget_ids.#", "1"),
					dashboardParityCheckWidgets(tfNode, 1),
				),
			},
			{
				Config:             hclDashboardProjectBasic(renamed),
				ExpectNonEmptyPlan: false,
				PlanOnly:           true,
			},
		},
	})
}

// TestAccDashboard_invalidInputs: what the service rejects at apply is rejected
// at plan.
func TestAccDashboard_invalidInputs(t *testing.T) {
	valid := uuid.NewString()
	cases := map[string]struct {
		name, project, team string
		want                string
	}{
		"empty name":     {name: "", project: valid, team: valid, want: `(?s)1\s+to\s+32\s+characters`},
		"blank name":     {name: "   ", project: valid, team: valid, want: `(?s)white\s+space\s+only`},
		"name too long":  {name: strings.Repeat("n", 33), project: valid, team: valid, want: `(?s)1\s+to\s+32\s+characters`},
		"project not id": {name: "x", project: "Fabrikam", team: valid, want: `(?s)Invalid\s+UUID.*"Fabrikam"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
		"team not id":    {name: "x", project: valid, team: "Contoso Web", want: `(?s)Invalid\s+UUID.*"Contoso\s+Web"\s+given\s+for\s+"team_id"\s+is\s+not\s+a\s+UUID`},
		"project path":   {name: "x", project: valid + "/x", team: valid, want: `(?s)Invalid\s+UUID.*given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`},
	}
	var steps []resource.TestStep
	for _, c := range cases {
		steps = append(steps, resource.TestStep{
			PlanOnly: true,
			Config: fmt.Sprintf(`
resource "betterado_dashboard" "test" {
  name       = %[1]q
  project_id = %[2]q
  team_id    = %[3]q
}
`, c.name, c.project, c.team),
			ExpectError: regexp.MustCompile(c.want),
		})
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

// dashboardParityGlobalParametersEnv names a project-scoped dashboard, in the
// shared fixture project, that carries global parameters. The service only
// reports them for a dashboard configured in the portal, so the test cannot
// create one and skips without it.
const dashboardParityGlobalParametersEnv = "AZDO_TEST_DASHBOARD_GLOBAL_PARAMETERS_ID"

// TestAccDashboard_globalParametersConfig reads a dashboard that has global
// parameters and asserts global_parameters_config surfaces them as JSON.
// Requires: AZDO_TEST_DASHBOARD_GLOBAL_PARAMETERS_ID, the ID of such a dashboard
// in the shared fixture project; the test skips when it is not set.
func TestAccDashboard_globalParametersConfig(t *testing.T) {
	dashboardID := os.Getenv(dashboardParityGlobalParametersEnv)
	if dashboardID == "" {
		t.Skip("Skip test due to " + dashboardParityGlobalParametersEnv + " not set")
	}
	const tfNode = "data.betterado_dashboard.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckDashboard(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

data "betterado_dashboard" "test" {
  project_id   = data.betterado_project.test.id
  dashboard_id = %[2]q
}
`, SharedFixtureProjectName, dashboardID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "global_parameters_config"),
					func(s *terraform.State) error {
						raw := s.RootModule().Resources[tfNode].Primary.Attributes["global_parameters_config"]
						var parsed map[string]interface{}
						if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
							return fmt.Errorf("global_parameters_config %q is not a JSON object: %w", raw, err)
						}
						if len(parsed) == 0 {
							return fmt.Errorf("global_parameters_config is an empty object")
						}
						return nil
					},
				),
			},
		},
	})
}

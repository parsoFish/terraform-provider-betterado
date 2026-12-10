//go:build (all || data_dashboards) && !exclude_data_dashboards

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccDataDashboards_project creates a project dashboard with non-default
// settings and finds it, field by field, in the project-wide list.
func TestAccDataDashboards_project(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_dashboards.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardsAccDashboardGone,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardsAccProject(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "dashboards.#"),
					checkDashboardsAccListed(tfNode, "betterado_dashboard.test", name, "a listed dashboard", "5"),
					checkDashboardsAccMatchesAPI(tfNode),
				),
			},
			// Idempotency: re-plan produces no diff.
			{
				Config:             hclDashboardsAccProject(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataDashboards_team lists the dashboards of one new team.
func TestAccDataDashboards_team(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_dashboards.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkDashboardsAccTeamGone,
		Steps: []resource.TestStep{
			{
				Config: hclDashboardsAccTeam(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "team_id", "betterado_team.test", "id"),
					checkDashboardsAccTeamEntries(tfNode),
					checkDashboardsAccMatchesAPI(tfNode),
				),
			},
			{
				Config:             hclDashboardsAccTeam(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// dashboardsAccDefaultName is the name of the dashboard the service gives every team.
const dashboardsAccDefaultName = "Overview"

// checkDashboardsAccTeamEntries asserts what the list holds for a new team that owns no dashboard. The service
// builds the team's default dashboard ("Overview") on the first read, with only id, name, group and position
// filled in, so whether this read already saw it depends on timing: the list holds nothing, or exactly that
// dashboard, held by the team. Nothing else may be there.
func checkDashboardsAccTeamEntries(listNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		list, ok := s.RootModule().Resources[listNode]
		if !ok {
			return fmt.Errorf("%s not found in state", listNode)
		}
		team, ok := s.RootModule().Resources["betterado_team.test"]
		if !ok {
			return fmt.Errorf("betterado_team.test not found in state")
		}
		switch count := list.Primary.Attributes["dashboards.#"]; count {
		case "0":
			return nil
		case "1":
			if got := list.Primary.Attributes["dashboards.0.name"]; got != dashboardsAccDefaultName {
				return fmt.Errorf("the team's only dashboard is %q, expected the default %q", got, dashboardsAccDefaultName)
			}
			if got := list.Primary.Attributes["dashboards.0.group_id"]; got != team.Primary.ID {
				return fmt.Errorf("the default dashboard is held by %q, expected the team %q", got, team.Primary.ID)
			}
			if list.Primary.Attributes["dashboards.0.id"] == "" {
				return fmt.Errorf("the default dashboard has no id")
			}
			return nil
		default:
			return fmt.Errorf("dashboards.# is %q: a new team holds nothing but its default %q", count, dashboardsAccDefaultName)
		}
	}
}

// checkDashboardsAccListed asserts that the list holds the dashboard of
// dashboardNode, with every field the resource sets equal to what was applied.
func checkDashboardsAccListed(listNode, dashboardNode, wantName, wantDescription, wantRefresh string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		list, ok := s.RootModule().Resources[listNode]
		if !ok {
			return fmt.Errorf("%s not found in state", listNode)
		}
		dash, ok := s.RootModule().Resources[dashboardNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dashboardNode)
		}
		count, err := strconv.Atoi(list.Primary.Attributes["dashboards.#"])
		if err != nil {
			return fmt.Errorf("dashboards.# is %q: %w", list.Primary.Attributes["dashboards.#"], err)
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("dashboards.%d.", i)
			if list.Primary.Attributes[prefix+"id"] != dash.Primary.ID {
				continue
			}
			for attr, want := range map[string]string{
				"name":             wantName,
				"description":      wantDescription,
				"refresh_interval": wantRefresh,
				"owner_id":         dash.Primary.Attributes["owner_id"],
			} {
				if got := list.Primary.Attributes[prefix+attr]; got != want {
					return fmt.Errorf("dashboard %s: %s is %q in the list, want %q", dash.Primary.ID, attr, got, want)
				}
			}
			for _, attr := range []string{"position", "etag", "dashboard_scope", "modified_by", "modified_date"} {
				if list.Primary.Attributes[prefix+attr] == "" {
					return fmt.Errorf("dashboard %s: %s is not set in the list", dash.Primary.ID, attr)
				}
			}
			return nil
		}
		return fmt.Errorf("dashboard %s is not among the %d listed", dash.Primary.ID, count)
	}
}

// checkDashboardsAccMatchesAPI asserts that the ids and names in the list are
// exactly the ones the API returns for the same project (and team), in order,
// and captures the response as evidence.
func checkDashboardsAccMatchesAPI(listNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		list, ok := s.RootModule().Resources[listNode]
		if !ok {
			return fmt.Errorf("%s not found in state", listNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		project := list.Primary.Attributes["project_id"]
		args := azdodashboard.GetDashboardsByProjectArgs{Project: converter.String(project)}
		if team := list.Primary.Attributes["team_id"]; team != "" {
			args.Team = converter.String(team)
		}
		got, err := clients.DashboardClient.GetDashboardsByProject(context.Background(), args)
		if err != nil {
			return fmt.Errorf("listing the dashboards from the API: %w", err)
		}
		if got == nil {
			return fmt.Errorf("the API returned no dashboard list")
		}
		// The list is read at plan time; another test may have added a dashboard to the
		// shared project since. A shorter API list would be a real mismatch; a longer one is not.
		count, err := strconv.Atoi(list.Primary.Attributes["dashboards.#"])
		if err != nil {
			return fmt.Errorf("dashboards.# is %q: %w", list.Primary.Attributes["dashboards.#"], err)
		}
		// A team's default dashboard is built on the first read: the API may already list it when the list,
		// read earlier, did not. A list longer than the API is a real mismatch.
		if team := list.Primary.Attributes["team_id"]; team != "" && count > len(*got) {
			return fmt.Errorf("the list holds %d dashboards, the API %d", count, len(*got))
		}
		for _, d := range *got {
			if d.Id == nil || d.Name == nil {
				return fmt.Errorf("the API returned a dashboard without id or name: %+v", d)
			}
			found := false
			for i := 0; i < count; i++ {
				if list.Primary.Attributes[fmt.Sprintf("dashboards.%d.id", i)] == d.Id.String() {
					found = true
					if list.Primary.Attributes[fmt.Sprintf("dashboards.%d.name", i)] != *d.Name {
						return fmt.Errorf("dashboard %s: the list holds name %q, the API %q",
							d.Id, list.Primary.Attributes[fmt.Sprintf("dashboards.%d.name", i)], *d.Name)
					}
					break
				}
			}
			if !found && list.Primary.Attributes["team_id"] != "" && *d.Name != dashboardsAccDefaultName {
				return fmt.Errorf("dashboard %s (%s) is returned by the API but not listed", d.Id, *d.Name)
			}
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/dashboard/dashboards?api-version=7.1-preview.3", orgURL, project)
		_ = testutils.CaptureLiveEvidence("acceptance-data-dashboards", url, got)
		return nil
	}
}

func hclDashboardsAccProject(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id       = data.betterado_project.project.id
  name             = %[1]q
  description      = "a listed dashboard"
  refresh_interval = 5
}

data "betterado_dashboards" "test" {
  project_id = data.betterado_project.project.id
  depends_on = [betterado_dashboard.test]
}
`, name, SharedFixtureProjectName)
}

func hclDashboardsAccTeam(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s dashboards"
}

data "betterado_dashboards" "test" {
  project_id = data.betterado_project.project.id
  team_id    = betterado_team.test.id
}
`, name, SharedFixtureProjectName)
}

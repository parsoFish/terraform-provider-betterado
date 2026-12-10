//go:build (all || data_dashboard) && !exclude_data_dashboard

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
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func dashboardDataAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

func dashboardDataAccDestroyed(s *terraform.State) error {
	clients, err := dashboardDataAccClient()
	if err != nil {
		return fmt.Errorf("getting client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_dashboard" {
			continue
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("parsing dashboard id %q: %w", res.Primary.ID, err)
		}
		args := dashboard.GetDashboardArgs{Project: converter.String(res.Primary.Attributes["project_id"]), DashboardId: &id}
		if team := res.Primary.Attributes["team_id"]; team != "" {
			args.Team = converter.String(team)
		}
		// The last dashboard of a team goes with the team, whose deletion lags by
		// minutes when several teams are deleted at once.
		attempts := 1
		if args.Team != nil {
			attempts = 8
		}
		for attempt := 1; ; attempt++ {
			err = testutils.EventuallyGone(func() error {
				if _, err := clients.DashboardClient.GetDashboard(context.Background(), args); err == nil {
					return fmt.Errorf("Dashboard with ID %s should not exist", id)
				}
				return nil
			})
			if err == nil || attempt >= attempts {
				break
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// dashboardDataAccEvidence captures the service's answer for the dashboard the
// data source read, once per resource type.
func dashboardDataAccEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		clients, err := dashboardDataAccClient()
		if err != nil {
			return err
		}
		id, err := uuid.Parse(res.Primary.Attributes["dashboard_id"])
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		args := dashboard.GetDashboardArgs{Project: &projectID, DashboardId: &id}
		if team := res.Primary.Attributes["team_id"]; team != "" {
			args.Team = converter.String(team)
		}
		got, err := clients.DashboardClient.GetDashboard(context.Background(), args)
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/dashboard/dashboards/%s?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-data-dashboard", url, got)
		return nil
	}
}

func dashboardDataAccAttrsMatch(resourceNode, dataNode string) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{}
	for _, attr := range []string{
		"name", "description", "refresh_interval", "position", "owner_id",
		"dashboard_scope", "etag", "modified_by", "modified_date", "widget_ids.#",
	} {
		checks = append(checks, resource.TestCheckResourceAttrPair(dataNode, attr, resourceNode, attr))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func TestAccDashboardDataSource_project(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             dashboardDataAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_dashboard" "test" {
  project_id       = data.betterado_project.test.id
  name             = %[1]q
  description      = "read back"
  refresh_interval = 5
}

data "betterado_dashboard" "test" {
  project_id   = data.betterado_project.test.id
  dashboard_id = betterado_dashboard.test.id
}
`, name, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "name", name),
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "description", "read back"),
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "refresh_interval", "5"),
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "dashboard_scope", "project"),
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "widget_ids.#", "0"),
					resource.TestCheckResourceAttrPair("data.betterado_dashboard.test", "id", "betterado_dashboard.test", "id"),
					dashboardDataAccAttrsMatch("betterado_dashboard.test", "data.betterado_dashboard.test"),
					dashboardDataAccEvidence("data.betterado_dashboard.test"),
				),
			},
		},
	})
}

func TestAccDashboardDataSource_team(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             dashboardDataAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_team" "test" {
  project_id = data.betterado_project.test.id
  name       = "%[1]s dashboard"
}

resource "betterado_dashboard" "test" {
  project_id = data.betterado_project.test.id
  name       = %[1]q
  team_id    = betterado_team.test.id
}

data "betterado_dashboard" "test" {
  project_id   = data.betterado_project.test.id
  team_id      = betterado_team.test.id
  dashboard_id = betterado_dashboard.test.id
}
`, name, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "name", name),
					resource.TestCheckResourceAttr("data.betterado_dashboard.test", "dashboard_scope", "project_Team"),
					resource.TestCheckResourceAttrPair("data.betterado_dashboard.test", "team_id", "betterado_team.test", "id"),
					dashboardDataAccAttrsMatch("betterado_dashboard.test", "data.betterado_dashboard.test"),
				),
			},
		},
	})
}

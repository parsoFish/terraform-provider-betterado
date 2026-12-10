//go:build (all || data_workitem_templates) && !exclude_data_workitem_templates

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// hclWorkItemTemplatesDataSource reads the templates of the fixture project's
// default team, unfiltered and for one work item type.
func hclWorkItemTemplatesDataSource() string {
	return witCatalogAccProject() + fmt.Sprintf(`
data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%s Team"
}

data "betterado_workitem_templates" "all" {
  project_id = data.betterado_project.project.id
  team_id    = data.betterado_team.default.id
}

data "betterado_workitem_templates" "tasks" {
  project_id          = data.betterado_project.project.id
  team_id             = data.betterado_team.default.id
  work_item_type_name = "Task"
}
`, SharedFixtureProjectName)
}

func witTemplatesCountFromAPI(projectID, teamID, typeName string) func() (int, error) {
	return func() (int, error) {
		clients, err := witCatalogAccClient()
		if err != nil {
			return 0, err
		}
		args := workitemtracking.GetTemplatesArgs{Project: &projectID, Team: &teamID}
		if typeName != "" {
			args.Workitemtypename = &typeName
		}
		templates, err := clients.WorkItemTrackingClient.GetTemplates(context.Background(), args)
		if err != nil || templates == nil {
			return 0, fmt.Errorf("GetTemplates: %v", err)
		}
		return len(*templates), nil
	}
}

func TestAccWorkItemTemplatesDataSource_read(t *testing.T) {
	const all = "data.betterado_workitem_templates.all"
	const tasks = "data.betterado_workitem_templates.tasks"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemTemplatesDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(all, "team_id", "data.betterado_team.default", "id"),
					resource.TestCheckResourceAttrSet(all, "id"),
					resource.TestCheckResourceAttrSet(all, "templates.#"),
					resource.TestCheckResourceAttr(tasks, "work_item_type_name", "Task"),
					resource.TestCheckResourceAttrSet(tasks, "templates.#"),
					checkWorkItemTemplatesMatchAPI(all, ""),
					checkWorkItemTemplatesMatchAPI(tasks, "Task"),
					captureWorkItemTemplatesEvidence(all),
				),
			},
			// Idempotency: re-planning the same configuration produces no diff.
			{
				Config:   hclWorkItemTemplatesDataSource(),
				PlanOnly: true,
			},
		},
	})
}

// checkWorkItemTemplatesMatchAPI asserts the template count equals what the
// live API returns for the same project, team and work item type.
func checkWorkItemTemplatesMatchAPI(node, typeName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		return witCatalogAccCount(node, "templates",
			witTemplatesCountFromAPI(res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"], typeName))(s)
	}
}

// captureWorkItemTemplatesEvidence persists a live GET of the team templates as
// demo evidence. Best-effort: a failure never fails the test.
func captureWorkItemTemplatesEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		clients, err := witCatalogAccClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		projectID, teamID := res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"]
		templates, err := clients.WorkItemTrackingClient.GetTemplates(context.Background(), workitemtracking.GetTemplatesArgs{Project: &projectID, Team: &teamID})
		if err != nil || templates == nil {
			return nil //nolint:nilerr
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/wit/templates?api-version=7.1", witCatalogAccOrgURL(), projectID, teamID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-templates", url, templates)
		return nil
	}
}

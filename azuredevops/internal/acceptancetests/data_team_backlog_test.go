//go:build (all || data_team_backlog) && !exclude_data_team_backlog

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const teamBacklogAccTeamListTop = 1000

// TestAccTeamBacklogDataSource_levels reads the requirement, task and portfolio
// backlog levels of a team created for the test and asserts every attribute
// against the service's own answer, plus the values the Agile process fixes.
func TestAccTeamBacklogDataSource_levels(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	stories := "data.betterado_team_backlog.stories"
	tasks := "data.betterado_team_backlog.tasks"
	features := "data.betterado_team_backlog.features"
	config := hclTeamBacklogLevels(projectID, teamName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamBacklogFixtureTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(stories, "id", "Microsoft.RequirementCategory"),
					resource.TestCheckResourceAttr(stories, "name", "Stories"),
					resource.TestCheckResourceAttr(stories, "type", "requirement"),
					resource.TestCheckResourceAttr(stories, "default_work_item_type.name", "User Story"),
					resource.TestCheckResourceAttr(tasks, "type", "task"),
					resource.TestCheckResourceAttr(tasks, "default_work_item_type.name", "Task"),
					resource.TestCheckResourceAttr(features, "type", "portfolio"),
					resource.TestCheckResourceAttr(features, "name", "Features"),
					resource.TestCheckResourceAttr(features, "default_work_item_type.name", "Feature"),
					resource.TestCheckResourceAttrSet(stories, "rank"),
					resource.TestMatchResourceAttr(stories, "color", regexp.MustCompile(`^[0-9A-Fa-f]{6,8}$`)),
					resource.TestCheckResourceAttrSet(stories, "is_hidden"),
					resource.TestCheckResourceAttrSet(stories, "work_item_count_limit"),
					resource.TestCheckResourceAttr(stories, "work_item_types.0.name", "User Story"),
					resource.TestCheckResourceAttr(stories, "add_panel_fields.0.reference_name", "System.Title"),
					resource.TestCheckResourceAttr(stories, "add_panel_fields.0.name", "Title"),
					resource.TestCheckResourceAttrSet(stories, "column_fields.0.field_reference_name"),
					resource.TestCheckResourceAttrSet(stories, "column_fields.0.field_name"),
					resource.TestCheckResourceAttrSet(stories, "column_fields.0.width"),
					checkTeamBacklogMatchesService(stories),
					checkTeamBacklogMatchesService(tasks),
					checkTeamBacklogMatchesService(features),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccTeamBacklogDataSource_unknownLevel asks for a backlog level the
// process does not have and expects the service's refusal as an error.
func TestAccTeamBacklogDataSource_unknownLevel(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_team" "default" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_team_backlog" "missing" {
  project_id = %[1]q
  team_id    = data.betterado_team.default.id
  backlog_id = "Microsoft.NoSuchCategory"
}
`, projectID, SharedFixtureProjectName+" Team"),
				ExpectError: regexp.MustCompile(`(?s)reading team backlog level.*Microsoft\.NoSuchCategory`),
			},
		},
	})
}

func hclTeamBacklogLevels(projectID, teamName string) string {
	return fmt.Sprintf(`
resource "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_team_backlog" "stories" {
  project_id = betterado_team.test.project_id
  team_id    = betterado_team.test.id
  backlog_id = "Microsoft.RequirementCategory"
}

data "betterado_team_backlog" "tasks" {
  project_id = betterado_team.test.project_id
  team_id    = betterado_team.test.id
  backlog_id = "Microsoft.TaskCategory"
}

data "betterado_team_backlog" "features" {
  project_id = betterado_team.test.project_id
  team_id    = betterado_team.test.id
  backlog_id = "Microsoft.FeatureCategory"
}
`, projectID, teamName)
}

// checkTeamBacklogMatchesService compares every attribute of the data source
// with what the service returns for the same backlog level, and captures the
// response as live evidence.
func checkTeamBacklogMatchesService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		level, err := clients.WorkClient.GetBacklog(clients.Ctx, adowork.GetBacklogArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
			Id:      converter.String(attrs["backlog_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading backlog level %s: %w", attrs["backlog_id"], err)
		}
		if level == nil || level.Id == nil {
			return fmt.Errorf("the service returned no backlog level %s", attrs["backlog_id"])
		}
		if tfNode == "data.betterado_team_backlog.stories" {
			url := fmt.Sprintf("%s/%s/%s/_apis/work/backlogs/%s?api-version=7.1-preview.1",
				os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"], attrs["team_id"], attrs["backlog_id"])
			_ = testutils.CaptureLiveEvidence("acceptance-data-team-backlog", url, level)
		}

		want := map[string]string{"id": *level.Id}
		if level.Name != nil {
			want["name"] = *level.Name
		}
		if level.Type != nil {
			want["type"] = string(*level.Type)
		}
		if level.Color != nil {
			want["color"] = *level.Color
		}
		if level.Rank != nil {
			want["rank"] = strconv.Itoa(*level.Rank)
		}
		if level.IsHidden != nil {
			want["is_hidden"] = strconv.FormatBool(*level.IsHidden)
		}
		if level.WorkItemCountLimit != nil {
			want["work_item_count_limit"] = strconv.Itoa(*level.WorkItemCountLimit)
		}
		if level.DefaultWorkItemType != nil && level.DefaultWorkItemType.Name != nil {
			want["default_work_item_type.name"] = *level.DefaultWorkItemType.Name
		}
		if level.WorkItemTypes != nil {
			want["work_item_types.#"] = strconv.Itoa(len(*level.WorkItemTypes))
			for i, w := range *level.WorkItemTypes {
				if w.Name != nil {
					want[fmt.Sprintf("work_item_types.%d.name", i)] = *w.Name
				}
			}
		}
		if level.AddPanelFields != nil {
			want["add_panel_fields.#"] = strconv.Itoa(len(*level.AddPanelFields))
			for i, f := range *level.AddPanelFields {
				if f.ReferenceName != nil {
					want[fmt.Sprintf("add_panel_fields.%d.reference_name", i)] = *f.ReferenceName
				}
				if f.Name != nil {
					want[fmt.Sprintf("add_panel_fields.%d.name", i)] = *f.Name
				}
			}
		}
		if level.ColumnFields != nil {
			want["column_fields.#"] = strconv.Itoa(len(*level.ColumnFields))
			for i, c := range *level.ColumnFields {
				if c.Width != nil {
					want[fmt.Sprintf("column_fields.%d.width", i)] = strconv.Itoa(*c.Width)
				}
				if c.ColumnFieldReference != nil {
					if c.ColumnFieldReference.ReferenceName != nil {
						want[fmt.Sprintf("column_fields.%d.field_reference_name", i)] = *c.ColumnFieldReference.ReferenceName
					}
					if c.ColumnFieldReference.Name != nil {
						want[fmt.Sprintf("column_fields.%d.field_name", i)] = *c.ColumnFieldReference.Name
					}
				}
			}
		}
		for k, v := range want {
			if attrs[k] != v {
				return fmt.Errorf("%s: %s is %q, the service says %q", tfNode, k, attrs[k], v)
			}
		}
		return nil
	}
}

// checkTeamBacklogFixtureTeamDestroyed asserts the team the test created is no
// longer listed in the fixture project.
func checkTeamBacklogFixtureTeamDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building the client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_team" {
			continue
		}
		projectID, teamID := rs.Primary.Attributes["project_id"], rs.Primary.ID
		err := testutils.EventuallyGone(func() error {
			teams, listErr := clients.CoreClient.GetTeams(clients.Ctx, adocore.GetTeamsArgs{
				ProjectId: converter.String(projectID),
				Top:       converter.Int(teamBacklogAccTeamListTop),
			})
			if listErr != nil {
				return fmt.Errorf("listing the teams of project %s: %w", projectID, listErr)
			}
			if teams != nil {
				for _, team := range *teams {
					if team.Id != nil && strings.EqualFold(team.Id.String(), teamID) {
						return fmt.Errorf("team %s is still listed in project %s", teamID, projectID)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

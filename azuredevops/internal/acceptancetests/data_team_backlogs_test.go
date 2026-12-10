//go:build (all || data_team_backlogs) && !exclude_data_team_backlogs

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
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const teamBacklogsTF = "data.betterado_team_backlogs.test"

// TestAccTeamBacklogsDataSource_levels lists the backlog levels of the fixture
// project's default team and asserts every attribute of every level against the
// service's own answer, plus the levels the Agile process fixes. A team created
// by the test cannot be used: until a backlog iteration is chosen for it the
// service refuses every backlog read (TF400497).
func TestAccTeamBacklogsDataSource_levels(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	config := fmt.Sprintf(`
data "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_team_backlogs" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
}
`, projectID, SharedFixtureProjectName+" Team")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(teamBacklogsTF, "id", regexp.MustCompile(`^[0-9a-f-]{36}/[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.id"),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.name"),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.rank"),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.work_item_count_limit"),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.default_work_item_type.name"),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.add_panel_fields.0.reference_name"),
					resource.TestCheckResourceAttrSet(teamBacklogsTF, "backlogs.0.column_fields.0.field_reference_name"),
					checkTeamBacklogsLevelPresent("Microsoft.RequirementCategory", "Stories", "requirement", "User Story"),
					checkTeamBacklogsLevelPresent("Microsoft.TaskCategory", "Tasks", "task", "Task"),
					checkTeamBacklogsLevelPresent("Microsoft.FeatureCategory", "Features", "portfolio", "Feature"),
					checkTeamBacklogsMatchService(),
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

// checkTeamBacklogsLevelPresent asserts the data source lists the level with the
// given id and that its name, type and default work item type are the given ones.
func checkTeamBacklogsLevelPresent(id, name, levelType, defaultType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := teamBacklogsAttributes(s)
		if err != nil {
			return err
		}
		n, _ := strconv.Atoi(attrs["backlogs.#"])
		for i := 0; i < n; i++ {
			if attrs[fmt.Sprintf("backlogs.%d.id", i)] != id {
				continue
			}
			for key, want := range map[string]string{
				"name": name, "type": levelType, "default_work_item_type.name": defaultType,
			} {
				if got := attrs[fmt.Sprintf("backlogs.%d.%s", i, key)]; got != want {
					return fmt.Errorf("backlog level %s: %s = %q, want %q", id, key, got, want)
				}
			}
			return nil
		}
		return fmt.Errorf("backlog level %s is not listed (%d levels)", id, n)
	}
}

// checkTeamBacklogsMatchService compares every level the data source lists with
// the service's answer for the same team, and captures the response as live
// evidence.
func checkTeamBacklogsMatchService() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := teamBacklogsAttributes(s)
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		levels, err := clients.WorkClient.GetBacklogs(context.Background(), adowork.GetBacklogsArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the backlog levels from the service: %w", err)
		}
		if levels == nil {
			return fmt.Errorf("the service returned no backlog levels")
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/backlogs?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["team_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-team-backlogs", url, levels)

		if got := attrs["backlogs.#"]; got != strconv.Itoa(len(*levels)) {
			return fmt.Errorf("backlogs.# = %s, the service lists %d", got, len(*levels))
		}
		for i, level := range *levels {
			prefix := fmt.Sprintf("backlogs.%d.", i)
			want := map[string]string{
				"id":                    converter.ToString(level.Id, ""),
				"name":                  converter.ToString(level.Name, ""),
				"rank":                  strconv.Itoa(converter.ToInt(level.Rank, 0)),
				"color":                 converter.ToString(level.Color, ""),
				"is_hidden":             strconv.FormatBool(converter.ToBool(level.IsHidden, false)),
				"work_item_count_limit": strconv.Itoa(converter.ToInt(level.WorkItemCountLimit, 0)),
			}
			if level.Type != nil {
				want["type"] = string(*level.Type)
			}
			if level.DefaultWorkItemType != nil {
				want["default_work_item_type.name"] = converter.ToString(level.DefaultWorkItemType.Name, "")
			}
			if level.WorkItemTypes != nil {
				want["work_item_types.#"] = strconv.Itoa(len(*level.WorkItemTypes))
			}
			if level.AddPanelFields != nil {
				want["add_panel_fields.#"] = strconv.Itoa(len(*level.AddPanelFields))
			}
			if level.ColumnFields != nil {
				want["column_fields.#"] = strconv.Itoa(len(*level.ColumnFields))
			}
			for key, w := range want {
				if got := attrs[prefix+key]; got != w {
					return fmt.Errorf("%s%s = %q, the service says %q", prefix, key, got, w)
				}
			}
		}
		return nil
	}
}

func teamBacklogsAttributes(s *terraform.State) (map[string]string, error) {
	rs, ok := s.RootModule().Resources[teamBacklogsTF]
	if !ok {
		return nil, fmt.Errorf("data source %s not found in state", teamBacklogsTF)
	}
	return rs.Primary.Attributes, nil
}

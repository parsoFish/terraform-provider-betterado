//go:build (all || data_team_backlog_configuration) && !exclude_data_team_backlog_configuration

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"sort"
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

// TestAccTeamBacklogConfigurationDataSource_default reads the backlog
// configuration of the fixture project's default team, asserts the values the
// Agile process fixes, and compares every attribute with the service's own
// answer. A team created by the test cannot be used: until a backlog iteration
// is chosen for it the service refuses every backlog read (TF400497).
func TestAccTeamBacklogConfigurationDataSource_default(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)

	node := "data.betterado_team_backlog_configuration.test"
	config := hclTeamBacklogConfiguration(projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "requirement_backlog.id", "Microsoft.RequirementCategory"),
					resource.TestCheckResourceAttr(node, "requirement_backlog.name", "Stories"),
					resource.TestCheckResourceAttr(node, "requirement_backlog.type", "requirement"),
					resource.TestCheckResourceAttr(node, "requirement_backlog.default_work_item_type.name", "User Story"),
					resource.TestMatchResourceAttr(node, "requirement_backlog.color", regexp.MustCompile(`^[0-9A-Fa-f]{6,8}$`)),
					resource.TestCheckResourceAttr(node, "task_backlog.id", "Microsoft.TaskCategory"),
					resource.TestCheckResourceAttr(node, "task_backlog.type", "task"),
					resource.TestCheckResourceAttr(node, "task_backlog.default_work_item_type.name", "Task"),
					resource.TestCheckResourceAttr(node, "task_backlog.add_panel_fields.0.reference_name", "System.Title"),
					resource.TestCheckResourceAttrSet(node, "task_backlog.column_fields.0.field_reference_name"),
					resource.TestCheckResourceAttrSet(node, "portfolio_backlogs.#"),
					resource.TestCheckResourceAttr(node, "portfolio_backlogs.0.type", "portfolio"),
					resource.TestCheckResourceAttrSet(node, "bugs_behavior"),
					resource.TestCheckResourceAttrSet(node, "is_bugs_behavior_configured"),
					resource.TestCheckResourceAttrSet(node, "hidden_backlogs.#"),
					resource.TestCheckResourceAttr(node, "backlog_fields.type_fields.Order", "Microsoft.VSTS.Common.StackRank"),
					resource.TestCheckResourceAttr(node, "work_item_type_mapped_states.#", "5"),
					resource.TestCheckResourceAttrSet(node, "work_item_type_mapped_states.0.work_item_type_name"),
					resource.TestCheckResourceAttr(node, "work_item_type_mapped_states.3.work_item_type_name", "Task"),
					resource.TestCheckResourceAttr(node, "work_item_type_mapped_states.3.states.New", "Proposed"),
					resource.TestCheckResourceAttr(node, "work_item_type_mapped_states.3.states.Closed", "Completed"),
					checkTeamBacklogConfigurationMatchesService(node),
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

// TestAccTeamBacklogConfigurationDataSource_newTeam reads the backlog
// configuration of a team the test creates, whose team settings are the
// defaults of the process.
func TestAccTeamBacklogConfigurationDataSource_newTeam(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	teamName := testutils.GenerateResourceName()

	node := "data.betterado_team_backlog_configuration.test"
	config := fmt.Sprintf(`
resource "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_team_backlog_configuration" "test" {
  project_id = betterado_team.test.project_id
  team_id    = betterado_team.test.id
}
`, projectID, teamName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTeamBacklogConfigurationTeamDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "team_id", "betterado_team.test", "id"),
					resource.TestCheckResourceAttr(node, "requirement_backlog.id", "Microsoft.RequirementCategory"),
					resource.TestCheckResourceAttr(node, "task_backlog.id", "Microsoft.TaskCategory"),
					resource.TestCheckResourceAttrSet(node, "bugs_behavior"),
					resource.TestCheckResourceAttr(node, "work_item_type_mapped_states.#", "5"),
					checkTeamBacklogConfigurationMatchesService(node),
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

// checkTeamBacklogConfigurationTeamDestroyed asserts through the API that the
// team of the test is gone from the project's team list.
func checkTeamBacklogConfigurationTeamDestroyed(s *terraform.State) error {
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
				Top:       converter.Int(1000),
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

func hclTeamBacklogConfiguration(projectID string) string {
	return fmt.Sprintf(`
data "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_team_backlog_configuration" "test" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
}
`, projectID, SharedFixtureProjectName+" Team")
}

// checkTeamBacklogConfigurationMatchesService compares every attribute of the
// data source with what the service returns for the same team, and captures
// the response as live evidence.
func checkTeamBacklogConfigurationMatchesService(tfNode string) resource.TestCheckFunc {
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
		conf, err := clients.WorkClient.GetBacklogConfigurations(clients.Ctx, adowork.GetBacklogConfigurationsArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the backlog configuration: %w", err)
		}
		if conf == nil {
			return fmt.Errorf("the service returned no backlog configuration")
		}
		url := fmt.Sprintf("%s/%s/%s/_apis/work/backlogconfiguration?api-version=7.1-preview.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"], attrs["team_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-team-backlog-configuration", url, conf)

		want := map[string]string{}
		if conf.BugsBehavior != nil {
			want["bugs_behavior"] = string(*conf.BugsBehavior)
		}
		if conf.IsBugsBehaviorConfigured != nil {
			want["is_bugs_behavior_configured"] = strconv.FormatBool(*conf.IsBugsBehaviorConfigured)
		}
		if conf.HiddenBacklogs != nil {
			want["hidden_backlogs.#"] = strconv.Itoa(len(*conf.HiddenBacklogs))
			for i, h := range *conf.HiddenBacklogs {
				want[fmt.Sprintf("hidden_backlogs.%d", i)] = h
			}
		}
		if conf.BacklogFields != nil && conf.BacklogFields.TypeFields != nil {
			want["backlog_fields.type_fields.%"] = strconv.Itoa(len(*conf.BacklogFields.TypeFields))
			for k, v := range *conf.BacklogFields.TypeFields {
				want["backlog_fields.type_fields."+k] = v
			}
		}
		if conf.PortfolioBacklogs != nil {
			want["portfolio_backlogs.#"] = strconv.Itoa(len(*conf.PortfolioBacklogs))
			for i := range *conf.PortfolioBacklogs {
				teamBacklogConfigurationWantLevel(want, fmt.Sprintf("portfolio_backlogs.%d", i), &(*conf.PortfolioBacklogs)[i])
			}
		}
		teamBacklogConfigurationWantLevel(want, "requirement_backlog", conf.RequirementBacklog)
		teamBacklogConfigurationWantLevel(want, "task_backlog", conf.TaskBacklog)
		if conf.WorkItemTypeMappedStates != nil {
			want["work_item_type_mapped_states.#"] = strconv.Itoa(len(*conf.WorkItemTypeMappedStates))
			for i, info := range *conf.WorkItemTypeMappedStates {
				prefix := fmt.Sprintf("work_item_type_mapped_states.%d", i)
				if info.WorkItemTypeName != nil {
					want[prefix+".work_item_type_name"] = *info.WorkItemTypeName
				}
				if info.States != nil {
					want[prefix+".states.%"] = strconv.Itoa(len(*info.States))
					for k, v := range *info.States {
						want[prefix+".states."+k] = v
					}
				}
			}
		}

		keys := make([]string, 0, len(want))
		for k := range want {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if attrs[k] != want[k] {
				return fmt.Errorf("%s: %s is %q, the service says %q", tfNode, k, attrs[k], want[k])
			}
		}
		return nil
	}
}

// teamBacklogConfigurationWantLevel adds the expected attributes of one
// backlog level, under prefix, to want.
func teamBacklogConfigurationWantLevel(want map[string]string, prefix string, level *adowork.BacklogLevelConfiguration) {
	if level == nil {
		return
	}
	setString := func(name string, v *string) {
		if v != nil {
			want[prefix+"."+name] = *v
		}
	}
	setInt := func(name string, v *int) {
		if v != nil {
			want[prefix+"."+name] = strconv.Itoa(*v)
		}
	}
	setString("id", level.Id)
	setString("name", level.Name)
	setString("color", level.Color)
	setInt("rank", level.Rank)
	setInt("work_item_count_limit", level.WorkItemCountLimit)
	if level.IsHidden != nil {
		want[prefix+".is_hidden"] = strconv.FormatBool(*level.IsHidden)
	}
	if level.Type != nil {
		want[prefix+".type"] = string(*level.Type)
	}
	if level.DefaultWorkItemType != nil {
		setString("default_work_item_type.name", level.DefaultWorkItemType.Name)
	}
	if level.WorkItemTypes != nil {
		want[prefix+".work_item_types.#"] = strconv.Itoa(len(*level.WorkItemTypes))
		for i, w := range *level.WorkItemTypes {
			setString(fmt.Sprintf("work_item_types.%d.name", i), w.Name)
		}
	}
	if level.AddPanelFields != nil {
		want[prefix+".add_panel_fields.#"] = strconv.Itoa(len(*level.AddPanelFields))
		for i, f := range *level.AddPanelFields {
			setString(fmt.Sprintf("add_panel_fields.%d.reference_name", i), f.ReferenceName)
			setString(fmt.Sprintf("add_panel_fields.%d.name", i), f.Name)
		}
	}
	if level.ColumnFields != nil {
		want[prefix+".column_fields.#"] = strconv.Itoa(len(*level.ColumnFields))
		for i, c := range *level.ColumnFields {
			setInt(fmt.Sprintf("column_fields.%d.width", i), c.Width)
			if c.ColumnFieldReference != nil {
				setString(fmt.Sprintf("column_fields.%d.field_reference_name", i), c.ColumnFieldReference.ReferenceName)
				setString(fmt.Sprintf("column_fields.%d.field_name", i), c.ColumnFieldReference.Name)
			}
		}
	}
}

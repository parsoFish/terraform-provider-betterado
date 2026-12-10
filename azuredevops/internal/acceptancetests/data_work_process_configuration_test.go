//go:build (all || data_work_process_configuration) && !exclude_data_work_process_configuration

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const workProcessConfigurationNode = "data.betterado_work_process_configuration.test"

// TestAccWorkProcessConfigurationDataSource_basic reads the process configuration
// of the fixture project, asserts the values the Agile process fixes and compares
// every attribute with the service's own answer.
func TestAccWorkProcessConfigurationDataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)
	config := hclWorkProcessConfiguration(projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "id", projectID),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "bug_work_items.name", "Bugs"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "bug_work_items.reference_name", "Microsoft.BugCategory"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "bug_work_items.work_item_types.0.name", "Bug"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "requirement_backlog.name", "Stories"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "requirement_backlog.reference_name", "Microsoft.RequirementCategory"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "requirement_backlog.work_item_types.0.name", "User Story"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "task_backlog.name", "Tasks"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "task_backlog.reference_name", "Microsoft.TaskCategory"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "task_backlog.work_item_types.0.name", "Task"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.#", "2"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.0.name", "Epics"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.0.reference_name", "Microsoft.EpicCategory"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.0.work_item_types.0.name", "Epic"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.1.name", "Features"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.1.reference_name", "Microsoft.FeatureCategory"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "portfolio_backlogs.1.work_item_types.0.name", "Feature"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "type_fields.Effort.reference_name", "Microsoft.VSTS.Scheduling.StoryPoints"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "type_fields.Effort.name", "Story Points"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "type_fields.Order.reference_name", "Microsoft.VSTS.Common.StackRank"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "type_fields.RemainingWork.reference_name", "Microsoft.VSTS.Scheduling.RemainingWork"),
					resource.TestCheckResourceAttr(workProcessConfigurationNode, "type_fields.Team.reference_name", "System.AreaPath"),
					resource.TestMatchResourceAttr(workProcessConfigurationNode, "type_fields.Activity.reference_name", regexp.MustCompile(`^[A-Za-z]+\.[A-Za-z.]+$`)),
					checkWorkProcessConfigurationMatchesService(workProcessConfigurationNode),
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

// TestAccWorkProcessConfigurationDataSource_unknownProject asks for the
// configuration of a project that does not exist and expects the service's
// refusal as an error.
func TestAccWorkProcessConfigurationDataSource_unknownProject(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclWorkProcessConfiguration("00000000-0000-0000-0000-000000000001"),
				ExpectError: regexp.MustCompile(`(?s)reading process configuration.*00000000-0000-0000-0000-000000000001`),
			},
		},
	})
}

func hclWorkProcessConfiguration(projectID string) string {
	return fmt.Sprintf(`
data "betterado_work_process_configuration" "test" {
  project_id = %q
}
`, projectID)
}

// checkWorkProcessConfigurationMatchesService compares every attribute of the
// data source with what the service returns for the same project, and captures
// the response as live evidence.
func checkWorkProcessConfigurationMatchesService(tfNode string) resource.TestCheckFunc {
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
		pc, err := clients.WorkClient.GetProcessConfiguration(context.Background(), adowork.GetProcessConfigurationArgs{
			Project: converter.String(attrs["project_id"]),
		})
		if err != nil {
			return fmt.Errorf("reading the process configuration: %w", err)
		}
		if pc == nil {
			return fmt.Errorf("the service returned no process configuration")
		}
		url := fmt.Sprintf("%s/%s/_apis/work/processconfiguration?api-version=7.1-preview.1",
			os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-work-process-configuration", url, pc)

		want := map[string]string{}
		addCategory := func(prefix string, c *adowork.CategoryConfiguration) {
			if c == nil {
				return
			}
			if c.Name != nil {
				want[prefix+".name"] = *c.Name
			}
			if c.ReferenceName != nil {
				want[prefix+".reference_name"] = *c.ReferenceName
			}
			if c.WorkItemTypes != nil {
				want[prefix+".work_item_types.#"] = strconv.Itoa(len(*c.WorkItemTypes))
				for i, w := range *c.WorkItemTypes {
					if w.Name != nil {
						want[fmt.Sprintf("%s.work_item_types.%d.name", prefix, i)] = *w.Name
					}
				}
			}
		}
		addCategory("bug_work_items", pc.BugWorkItems)
		addCategory("requirement_backlog", pc.RequirementBacklog)
		addCategory("task_backlog", pc.TaskBacklog)
		if pc.PortfolioBacklogs != nil {
			want["portfolio_backlogs.#"] = strconv.Itoa(len(*pc.PortfolioBacklogs))
			for i := range *pc.PortfolioBacklogs {
				addCategory(fmt.Sprintf("portfolio_backlogs.%d", i), &(*pc.PortfolioBacklogs)[i])
			}
		}
		if pc.TypeFields != nil {
			want["type_fields.%"] = strconv.Itoa(len(*pc.TypeFields))
			for role, f := range *pc.TypeFields {
				if f.ReferenceName != nil {
					want["type_fields."+role+".reference_name"] = *f.ReferenceName
				}
				if f.Name != nil {
					want["type_fields."+role+".name"] = *f.Name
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

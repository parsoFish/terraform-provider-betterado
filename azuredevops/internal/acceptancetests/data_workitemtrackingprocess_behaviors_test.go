//go:build (all || data_workitemtrackingprocess_behaviors) && !exclude_data_workitemtrackingprocess_behaviors

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocesstemplate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The Agile system process: read-only, so nothing is created or destroyed.
func TestAccWorkitemtrackingprocessBehaviors_DataSource_SystemProcess(t *testing.T) {
	tfNode := "data.betterado_workitemtrackingprocess_behaviors.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceBehaviors(fmt.Sprintf("%q", agileSystemProcessTypeId)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", agileSystemProcessTypeId),
					resource.TestCheckResourceAttr(tfNode, "process_id", agileSystemProcessTypeId),
					checkNestedListHasAtLeast(tfNode, "behaviors", 6),
					// Process shape: customization, inherits, color, rank, name.
					checkNestedListEntry(tfNode, "behaviors", "reference_name", "System.RequirementBacklogBehavior", map[string]string{
						"name":          "Stories",
						"color":         "0098C7",
						"rank":          "20",
						"customization": "inherited",
						"inherits":      "System.OrderedBehavior",
						// Admin shape: an overridden behavior and its mapped fields.
						"abstract":                   "false",
						"overridden":                 "true",
						"custom":                     "false",
						"fields.#":                   "2",
						"fields.0.behavior_field_id": "Order",
						"fields.0.field_id":          "Microsoft.VSTS.Common.StackRank",
						"fields.1.behavior_field_id": "Effort",
						"fields.1.field_id":          "Microsoft.VSTS.Scheduling.StoryPoints",
					}),
					// An abstract system behavior has no color and no parent.
					checkNestedListEntry(tfNode, "behaviors", "reference_name", "System.OrderedBehavior", map[string]string{
						"name":          "Ordered",
						"customization": "system",
						"abstract":      "true",
						"overridden":    "false",
						"custom":        "false",
					}),
					checkNestedListEntry(tfNode, "behaviors", "reference_name", "System.TaskBacklogBehavior", map[string]string{
						"name":                       "Tasks",
						"customization":              "system",
						"fields.#":                   "3",
						"fields.1.behavior_field_id": "RemainingWork",
					}),
					captureBehaviorsDataSourceEvidence(tfNode),
				),
			},
			{
				Config:             hclDataSourceBehaviors(fmt.Sprintf("%q", agileSystemProcessTypeId)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// A process the test creates: the behaviors it inherits, read through the process resource's id.
func TestAccWorkitemtrackingprocessBehaviors_DataSource_CustomProcess(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "data.betterado_workitemtrackingprocess_behaviors.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: process(processName) + hclDataSourceBehaviors("betterado_workitemtrackingprocess_process.test.id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_workitemtrackingprocess_process.test", "id"),
					checkNestedListHasAtLeast(tfNode, "behaviors", 6),
					checkNestedListEntry(tfNode, "behaviors", "reference_name", "Microsoft.VSTS.Agile.EpicBacklogBehavior", map[string]string{
						"name":          "Epics",
						"customization": "system",
						"inherits":      "System.PortfolioBacklogBehavior",
						"overridden":    "false",
						"custom":        "false",
					}),
					checkNestedListEntry(tfNode, "behaviors", "reference_name", "System.PortfolioBacklogBehavior", map[string]string{
						"abstract": "true",
					}),
				),
			},
			{
				Config:             process(processName) + hclDataSourceBehaviors("betterado_workitemtrackingprocess_process.test.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessBehaviors_DataSource_UnknownProcess(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataSourceBehaviors(`"00000000-0000-0000-0000-000000000001"`),
				ExpectError: regexpNotFoundOrReadError,
			},
		},
	})
}

func hclDataSourceBehaviors(processExpr string) string {
	return fmt.Sprintf(`
data "betterado_workitemtrackingprocess_behaviors" "test" {
  process_id = %s
}
`, processExpr)
}

// captureBehaviorsDataSourceEvidence records the processAdmin behaviors the API returns.
func captureBehaviorsDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		processID := res.Primary.Attributes["process_id"]
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WitProcessTemplateClient.GetBehaviors(context.Background(), workitemtrackingprocesstemplate.GetBehaviorsArgs{
			ProcessId: converter.UUID(processID),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processAdmin/%s/behaviors?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"), processID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-behaviors", url, apiResponse)
		return nil
	}
}

//go:build (all || data_workitemtrackingprocess_states) && !exclude_data_workitemtrackingprocess_states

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestAccWorkitemtrackingprocessStates_DataSource_Get(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	stateNode := "betterado_workitemtrackingprocess_state.test"
	tfNode := "data.betterado_workitemtrackingprocess_states.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceStates(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					checkNestedListHasAtLeast(tfNode, "states", 2),
					// The custom state created by the resource, with the values it was configured with.
					checkStatesContainCustom(tfNode, stateNode),
					// A state every inherited work item type brings along.
					checkNestedListEntry(tfNode, "states", "name", "New", map[string]string{"state_category": "Proposed"}),
					captureStatesDataSourceEvidence(tfNode),
				),
			},
			{
				Config:             hclDataSourceStates(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessStates_DataSource_UnknownWorkItemType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_states" "test" {
  process_id        = "%s"
  work_item_type_id = "Custom.DoesNotExist"
}
`, agileSystemProcessTypeId),
				ExpectError: regexpNotFoundOrReadError,
			},
		},
	})
}

func hclDataSourceStates(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

data "betterado_workitemtrackingprocess_states" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  depends_on        = [betterado_workitemtrackingprocess_state.test]
}
`, basicState(workItemTypeName, processName))
}

func checkStatesContainCustom(tfNode, stateNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[stateNode]
		if !ok {
			return fmt.Errorf("%s not found in state", stateNode)
		}
		return checkNestedListEntry(tfNode, "states", "id", res.Primary.ID, map[string]string{
			"name":               "Ready",
			"color":              "#b2b2b2",
			"state_category":     "Proposed",
			"order":              "2",
			"hidden":             "false",
			"customization_type": "custom",
			"url":                res.Primary.Attributes["url"],
		})(s)
	}
}

// captureStatesDataSourceEvidence records the state definitions the API returns.
func captureStatesDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		processID := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetStateDefinitions(context.Background(), workitemtrackingprocess.GetStateDefinitionsArgs{
			ProcessId:  converter.UUID(processID),
			WitRefName: converter.String(witRefName),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/states?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"), processID, witRefName)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-states", url, apiResponse)
		return nil
	}
}

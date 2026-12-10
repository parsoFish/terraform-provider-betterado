//go:build (all || data_workitemtrackingprocess_system_controls) && !exclude_data_workitemtrackingprocess_system_controls

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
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

func TestAccWorkitemtrackingprocessSystemControls_DataSource_Get(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	untouchedTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "data.betterado_workitemtrackingprocess_system_controls.test"
	emptyNode := "data.betterado_workitemtrackingprocess_system_controls.untouched"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceSystemControls(workItemTypeName, untouchedTypeName, processName, "false", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "controls.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "controls.0.id", "System.AreaPath"),
					resource.TestCheckResourceAttr(tfNode, "controls.0.visible", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "controls.0.control_type"),
					resource.TestCheckResourceAttr(tfNode, "controls.0.contribution.#", "0"),
					// A work item type whose system controls were never edited lists none.
					resource.TestCheckResourceAttr(emptyNode, "controls.#", "0"),
					captureSystemControlsDataSourceEvidence(tfNode),
				),
			},
			{
				Config:             hclDataSourceSystemControls(workItemTypeName, untouchedTypeName, processName, "false", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclDataSourceSystemControls(workItemTypeName, untouchedTypeName, processName, "true", `label = "Custom Area"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "controls.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "controls.0.id", "System.AreaPath"),
					resource.TestCheckResourceAttr(tfNode, "controls.0.visible", "true"),
					resource.TestCheckResourceAttr(tfNode, "controls.0.label", "Custom Area"),
				),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessSystemControls_DataSource_UnknownWorkItemType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_system_controls" "test" {
  process_id        = "%s"
  work_item_type_id = "Custom.DoesNotExist"
}
`, agileSystemProcessTypeId),
				ExpectError: regexp.MustCompile(`Not found|Read error`),
			},
		},
	})
}

func hclDataSourceSystemControls(workItemTypeName, untouchedTypeName, processName, visible, extra string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

resource "betterado_workitemtrackingprocess_workitemtype" "untouched" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

resource "betterado_workitemtrackingprocess_system_control" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  control_id        = "System.AreaPath"
  visible           = %s
  %s
}

data "betterado_workitemtrackingprocess_system_controls" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  depends_on        = [betterado_workitemtrackingprocess_system_control.test]
}

data "betterado_workitemtrackingprocess_system_controls" "untouched" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.untouched.reference_name
}
`, processName, agileSystemProcessTypeId, workItemTypeName, untouchedTypeName, visible, extra)
}

// captureSystemControlsDataSourceEvidence records the edited system controls the API returns.
func captureSystemControlsDataSourceEvidence(tfNode string) resource.TestCheckFunc {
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
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetSystemControls(context.Background(), workitemtrackingprocess.GetSystemControlsArgs{
			ProcessId:  converter.UUID(processID),
			WitRefName: converter.String(witRefName),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/layout/systemcontrols?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"), processID, witRefName)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-system-controls", url, apiResponse)
		return nil
	}
}

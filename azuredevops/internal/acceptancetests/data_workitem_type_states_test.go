//go:build (all || data_workitem_type_states) && !exclude_data_workitem_type_states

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

func TestAccWorkitemTypeStatesDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_workitem_type_states.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_type_states" "test" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Bug"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "work_item_type", "Bug"),
					witTypeAccListAtLeast(tfNode, "states", 4),
					witTypeAccEntryEquals(tfNode, "states", "name", "New", map[string]string{"color": "b2b2b2", "category": "Proposed"}),
					witTypeAccEntryEquals(tfNode, "states", "name", "Active", map[string]string{"color": "007acc", "category": "InProgress"}),
					witTypeAccEntryEquals(tfNode, "states", "name", "Closed", map[string]string{"color": "339933", "category": "Completed"}),
					checkWorkitemTypeStatesReadBack(tfNode),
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

func TestAccWorkitemTypeStatesDataSource_UnknownWorkItemType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: witTypeAccProjectHCL() + `
data "betterado_workitem_type_states" "test" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Custom.DoesNotExist"
}
`,
				ExpectError: witTypeAccNotFound,
			},
		},
	})
}

// checkWorkitemTypeStatesReadBack reads the states of the work item type straight from the API and
// fails when the data source is not in the state, the client cannot be built or the read fails.
func checkWorkitemTypeStatesReadBack(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		agg, err := witTypeAccClient()
		if err != nil {
			return err
		}
		project := res.Primary.Attributes["project_id"]
		witName := res.Primary.Attributes["work_item_type"]
		_, err = agg.WorkItemTrackingClient.GetWorkItemTypeStates(context.Background(), workitemtracking.GetWorkItemTypeStatesArgs{Project: &project, Type: &witName})
		if err != nil {
			return err
		}
		return nil
	}
}

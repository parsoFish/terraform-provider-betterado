//go:build (all || data_workitemtrackingprocess_layout) && !exclude_data_workitemtrackingprocess_layout

package acceptancetests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccWorkitemtrackingprocessLayout_DataSource reads the form layout of an inherited system work item
// type of a process created in the test (the service locks the layout of the system processes themselves) (the page, section, group and control ids a configuration looks up)
// and of a custom work item type created in the test, which must agree with the workitemtype
// resource's own view of its pages.
func TestAccWorkitemtrackingprocessLayout_DataSource(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	system := "data.betterado_workitemtrackingprocess_layout.system"
	custom := "data.betterado_workitemtrackingprocess_layout.custom"
	customResource := "betterado_workitemtrackingprocess_workitemtype.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             witp13CheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: witp13HclLayoutDS(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith(system, "id", func(v string) error {
						if !strings.HasSuffix(v, "/Microsoft.VSTS.WorkItemTypes.Epic") {
							return fmt.Errorf("id %q does not end in the work item type", v)
						}
						return nil
					}),
					resource.TestCheckResourceAttrSet(system, "pages.#"),
					resource.TestCheckResourceAttrSet(system, "pages.0.id"),
					resource.TestCheckResourceAttrSet(system, "pages.0.label"),
					resource.TestCheckResourceAttrSet(system, "pages.0.order"),
					resource.TestCheckResourceAttr(system, "pages.0.inherited", "true"),
					resource.TestCheckResourceAttr(system, "pages.0.visible", "true"),
					resource.TestCheckResourceAttrSet(system, "pages.0.sections.0.id"),
					resource.TestCheckResourceAttrSet(system, "pages.0.sections.0.groups.0.id"),
					resource.TestCheckResourceAttrSet(system, "pages.0.sections.0.groups.0.label"),
					resource.TestCheckResourceAttrSet(system, "pages.0.sections.0.groups.0.controls.0.id"),
					resource.TestCheckResourceAttrSet(system, "pages.0.sections.0.groups.0.controls.0.control_type"),
					resource.TestCheckResourceAttr(system, "system_controls.0.id", "System.Title"),
					resource.TestCheckResourceAttrSet(system, "extensions.#"),
					resource.TestCheckResourceAttrPair(custom, "pages.#", customResource, "pages.#"),
					resource.TestCheckResourceAttrPair(custom, "pages.0.id", customResource, "pages.0.id"),
					resource.TestCheckResourceAttrPair(custom, "system_controls.#", customResource, "layout.system_controls.#"),
					resource.TestCheckResourceAttrPair(custom, "extensions.#", customResource, "layout.extensions.#"),
					witp13Evidence("acceptance-data-workitemtrackingprocess-layout",
						func(c *client.AggregatedClient, s *terraform.State) (string, interface{}, error) {
							processID, err := witp13ProcessID(s)
							if err != nil {
								return "", nil, err
							}
							layout, err := c.WorkItemTrackingProcessClient.GetFormLayout(context.Background(), workitemtrackingprocess.GetFormLayoutArgs{
								ProcessId:  converter.UUID(processID),
								WitRefName: converter.String("Microsoft.VSTS.WorkItemTypes.Epic"),
							})
							return fmt.Sprintf("_apis/work/processes/%s/workItemTypes/Microsoft.VSTS.WorkItemTypes.Epic/layout?api-version=7.1", processID), layout, err
						}),
				),
			},
			{
				Config:             witp13HclLayoutDS(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func witp13HclLayoutDS(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

data "betterado_workitemtrackingprocess_layout" "custom" {
  process_id        = betterado_workitemtrackingprocess_workitemtype.test.process_id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
}

data "betterado_workitemtrackingprocess_layout" "system" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Epic"
}
`, process(processName), workItemTypeName)
}

//go:build (all || resource_workitemtrackingprocess_control) && !exclude_resource_workitemtrackingprocess_control

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// These tests put the control in a group of its own and tell Terraform to leave
// the group's computed layout attributes alone: the group resource reports a
// diff once a control resource has added a control to it, which is the group's
// behaviour and not the control's. The group is a fixture here, not the subject.

func TestAccWorkitemtrackingprocessControl_FixtureGroup(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: controlInFixtureGroup(workItemTypeName, processName, `label = "Test Control"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "control_id", "System.Title"),
					resource.TestCheckResourceAttr(tfNode, "label", "Test Control"),
					resource.TestCheckResourceAttr(tfNode, "visible", "true"),
					resource.TestCheckResourceAttr(tfNode, "read_only", "false"),
					resource.TestCheckResourceAttr(tfNode, "control_type", "FieldControl"),
					resource.TestCheckResourceAttr(tfNode, "inherited", "false"),
					resource.TestCheckResourceAttr(tfNode, "overridden", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_contribution", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "order"),
					resource.TestCheckResourceAttr(tfNode, "metadata", ""),
					resource.TestCheckResourceAttr(tfNode, "watermark", ""),
					captureControlEvidence(tfNode),
				),
			},
			{
				Config:             controlInFixtureGroup(workItemTypeName, processName, `label = "Test Control"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: controlInFixtureGroup(workItemTypeName, processName, `
  label     = "Updated Control"
  visible   = false
  read_only = true
  metadata  = "test metadata"
  watermark = "Enter a title"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "label", "Updated Control"),
					resource.TestCheckResourceAttr(tfNode, "visible", "false"),
					resource.TestCheckResourceAttr(tfNode, "read_only", "true"),
					resource.TestCheckResourceAttr(tfNode, "metadata", "test metadata"),
					resource.TestCheckResourceAttr(tfNode, "watermark", "Enter a title"),
				),
			},
			{
				Config: controlInFixtureGroup(workItemTypeName, processName, `
  label     = "Updated Control"
  visible   = false
  read_only = true
  metadata  = "test metadata"
  watermark = "Enter a title"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: controlImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessControl_ContributionFixtureGroup(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_control.test"

	const multivaluePublisher = "ms-devlabs"
	const multivalueExtension = "vsts-extensions-multivalue-control"
	const contributionID = "ms-devlabs.vsts-extensions-multivalue-control.multivalue-form-control"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
			testutils.EnsureExtensionInstalled(t, multivaluePublisher, multivalueExtension)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			testutils.EnsureExtensionUninstalled(t, multivaluePublisher, multivalueExtension)
			return testutils.CheckProcessDestroyed(s)
		},
		Steps: []resource.TestStep{
			{
				Config: controlInFixtureGroup(workItemTypeName, processName, fmt.Sprintf(`
  control_id      = "%[1]s"
  is_contribution = true
  contribution = [{
    contribution_id = "%[1]s"
    height          = 50
    inputs = {
      FieldName = "System.Tags"
      Values    = "Option1;Option2;Option3"
    }
  }]`, contributionID)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_contribution", "true"),
					resource.TestCheckResourceAttr(tfNode, "contribution.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "contribution.0.contribution_id", contributionID),
					resource.TestCheckResourceAttr(tfNode, "contribution.0.height", "50"),
					resource.TestCheckResourceAttr(tfNode, "contribution.0.inputs.FieldName", "System.Tags"),
					resource.TestCheckResourceAttr(tfNode, "contribution.0.inputs.Values", "Option1;Option2;Option3"),
					// Every input the service holds is in state, whatever its JSON type.
					controlContributionInputsMatchAPI(tfNode),
				),
			},
			{
				Config: controlInFixtureGroup(workItemTypeName, processName, fmt.Sprintf(`
  control_id      = "%[1]s"
  is_contribution = true
  contribution = [{
    contribution_id = "%[1]s"
    height          = 50
    inputs = {
      FieldName = "System.Tags"
      Values    = "Option1;Option2;Option3"
    }
  }]`, contributionID)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: controlImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// controlContributionInputsMatchAPI asserts the number of contribution inputs in
// state equals the number the service returns: none is dropped on read.
func controlContributionInputsMatchAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource not found: %s", tfNode)
		}
		clients, err := getControlDirectClient()
		if err != nil {
			return err
		}
		witRefName := rs.Primary.Attributes["work_item_type_reference_name"]
		expand := workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout
		workItemType, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(context.Background(),
			workitemtrackingprocess.GetProcessWorkItemTypeArgs{
				ProcessId:  converter.UUID(rs.Primary.Attributes["process_id"]),
				WitRefName: &witRefName,
				Expand:     &expand,
			})
		if err != nil {
			return err
		}
		if workItemType.Layout == nil || workItemType.Layout.Pages == nil {
			return fmt.Errorf("the work item type has no layout")
		}
		for _, page := range *workItemType.Layout.Pages {
			if page.Sections == nil {
				continue
			}
			for _, section := range *page.Sections {
				if section.Groups == nil {
					continue
				}
				for _, group := range *section.Groups {
					if group.Id == nil || *group.Id != rs.Primary.Attributes["group_id"] || group.Controls == nil {
						continue
					}
					for _, control := range *group.Controls {
						if control.Id == nil || *control.Id != rs.Primary.ID || control.Contribution == nil || control.Contribution.Inputs == nil {
							continue
						}
						want := len(*control.Contribution.Inputs)
						got, err := strconv.Atoi(rs.Primary.Attributes["contribution.0.inputs.%"])
						if err != nil {
							return fmt.Errorf("reading the input count from state: %w", err)
						}
						if got != want {
							return fmt.Errorf("state holds %d contribution inputs, the service returns %d: %v", got, want, *control.Contribution.Inputs)
						}
						return nil
					}
				}
			}
		}
		return fmt.Errorf("control %s with contribution inputs not found in the layout", rs.Primary.ID)
	}
}

// controlInFixtureGroup is a custom work item type with a group and a control in it.
// The body sets the control's arguments; control_id defaults to System.Title.
func controlInFixtureGroup(workItemTypeName string, processName string, body string) string {
	workItemType := basicWorkItemType(workItemTypeName, processName)
	controlID := ""
	if !strings.Contains(body, "control_id") {
		controlID = `control_id = "System.Title"`
	}
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_group" "test" {
  process_id                    = betterado_workitemtrackingprocess_process.test.id
  work_item_type_reference_name = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  page_id                       = betterado_workitemtrackingprocess_workitemtype.test.pages[0].id
  section_id                    = betterado_workitemtrackingprocess_workitemtype.test.pages[0].sections[0].id
  label                         = "Test Group"

  lifecycle {
    ignore_changes = [control]
  }
}

resource "betterado_workitemtrackingprocess_control" "test" {
  process_id                    = betterado_workitemtrackingprocess_process.test.id
  work_item_type_reference_name = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  group_id                      = betterado_workitemtrackingprocess_group.test.id
  %s
  %s
}
`, workItemType, controlID, body)
}

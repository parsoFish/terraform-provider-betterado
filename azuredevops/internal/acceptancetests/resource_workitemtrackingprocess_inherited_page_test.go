//go:build (all || resource_workitemtrackingprocess_inherited_page) && !exclude_resource_workitemtrackingprocess_inherited_page

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessInheritedPage_Basic(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkInheritedPageDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicInheritedPage(workItemTypeName, processName),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("label"), knownvalue.StringExact("Custom label")),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("page_type"), knownvalue.StringExact("custom")),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("inherited"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("overridden"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("locked"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("is_contribution"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("sections"), knownvalue.NotNull()),
				},
				Check: resource.ComposeTestCheckFunc(
					checkInheritedPageLive(tfNode, "Custom label"),
					captureInheritedPageEvidence(tfNode),
				),
			},
			{
				// Idempotency: the same configuration plans no change.
				Config:             basicInheritedPage(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedPageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessInheritedPage_Update(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkInheritedPageDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicInheritedPage(workItemTypeName, processName),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedPageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: updatedInheritedPage(workItemTypeName, processName),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("label"), knownvalue.StringExact("Updated label")),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("overridden"), knownvalue.Bool(true)),
				},
				Check: checkInheritedPageLive(tfNode, "Updated label"),
			},
			{
				Config:             updatedInheritedPage(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedPageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessInheritedPage_Revert(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_page.test"
	var pageId string
	var processId string
	var witRefName string
	var customLabel string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkInheritedPageDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicInheritedPage(workItemTypeName, processName),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"),
						knownvalue.StringFunc(func(value string) error {
							pageId = value
							return nil
						})),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("process_id"),
						knownvalue.StringFunc(func(value string) error {
							processId = value
							return nil
						})),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("work_item_type_id"),
						knownvalue.StringFunc(func(value string) error {
							witRefName = value
							return nil
						})),
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("label"),
						knownvalue.StringFunc(func(value string) error {
							customLabel = value
							return nil
						})),
				},
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedPageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: removedWorkItemType(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					checkPageLabelReverted(&processId, &witRefName, &pageId, customLabel),
				),
			},
		},
	})
}

func basicInheritedPage(workItemTypeName string, processName string) string {
	workItemType := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_inherited_page" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  page_id           = betterado_workitemtrackingprocess_workitemtype.test.pages[0].id
  label             = "Custom label"
}
`, workItemType)
}

func updatedInheritedPage(workItemTypeName string, processName string) string {
	workItemType := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_inherited_page" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  page_id           = betterado_workitemtrackingprocess_workitemtype.test.pages[0].id
  label             = "Updated label"
}
`, workItemType)
}

func removedWorkItemType(workItemTypeName string, processName string) string {
	return basicWorkItemType(workItemTypeName, processName)
}

func checkPageLabelReverted(processIdStr *string, witRefName *string, pageId *string, customLabel string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// Use testutils.GetDirectClient() rather than testutils.GetProvider().Meta()
		// — the mux ProtoV6ProviderFactories path does not configure the SDKv2
		// singleton, so Meta() would be nil.
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}

		processId, err := uuid.Parse(*processIdStr)
		if err != nil {
			return fmt.Errorf("invalid process_id: %w", err)
		}

		workItemType, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(clients.Ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
			ProcessId:  &processId,
			WitRefName: witRefName,
			Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
		})
		if err != nil {
			return fmt.Errorf("getting work item type: %w", err)
		}

		if workItemType == nil {
			return fmt.Errorf("work item type is nil")
		}
		if workItemType.Layout == nil {
			return fmt.Errorf("work item type layout is nil")
		}
		if workItemType.Layout.Pages == nil {
			return fmt.Errorf("work item type layout pages is nil")
		}

		var page *workitemtrackingprocess.Page
		for i := range *workItemType.Layout.Pages {
			p := &(*workItemType.Layout.Pages)[i]
			if p.Id != nil && *p.Id == *pageId {
				page = p
				break
			}
		}

		if page == nil {
			return fmt.Errorf("page %s not found", *pageId)
		}

		if page.Label == nil {
			return fmt.Errorf("page label is nil")
		}

		if *page.Label == customLabel {
			return fmt.Errorf("page label should have reverted but is still %q", customLabel)
		}

		return nil
	}
}

func inheritedPageImportStateIdFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		processId := rs.Primary.Attributes["process_id"]
		witRefName := rs.Primary.Attributes["work_item_type_id"]
		pageId := rs.Primary.ID
		return fmt.Sprintf("%s/%s/%s", processId, witRefName, pageId), nil
	}
}

// checkInheritedPageLive reads the page straight from the API and compares the label and the
// computed flags the resource exports.
func checkInheritedPageLive(tfNode, label string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		processID, err := uuid.Parse(res.Primary.Attributes["process_id"])
		if err != nil {
			return fmt.Errorf("invalid process_id: %w", err)
		}
		witRefName := res.Primary.Attributes["work_item_type_id"]
		wit, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(clients.Ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
			ProcessId:  &processID,
			WitRefName: &witRefName,
			Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
		})
		if err != nil {
			return fmt.Errorf("getting work item type: %w", err)
		}
		if wit == nil || wit.Layout == nil || wit.Layout.Pages == nil {
			return fmt.Errorf("work item type has no layout pages")
		}
		for _, p := range *wit.Layout.Pages {
			if p.Id == nil || *p.Id != res.Primary.ID {
				continue
			}
			if p.Label == nil || *p.Label != label {
				return fmt.Errorf("page label = %v, want %q", p.Label, label)
			}
			if p.PageType == nil || string(*p.PageType) != res.Primary.Attributes["page_type"] {
				return fmt.Errorf("page type = %v, state has %q", p.PageType, res.Primary.Attributes["page_type"])
			}
			if p.Overridden == nil || !*p.Overridden {
				return fmt.Errorf("page overridden = %v, want true after the customisation", p.Overridden)
			}
			return nil
		}
		return fmt.Errorf("page %s not found in the layout", res.Primary.ID)
	}
}

func checkInheritedPageDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
}

func captureInheritedPageEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil
		}
		processID, err := uuid.Parse(res.Primary.Attributes["process_id"])
		if err != nil {
			return nil
		}
		witRefName := res.Primary.Attributes["work_item_type_id"]
		wit, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(clients.Ctx, workitemtrackingprocess.GetProcessWorkItemTypeArgs{
			ProcessId:  &processID,
			WitRefName: &witRefName,
			Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
		})
		if err != nil || wit == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s?$expand=layout&api-version=7.1-preview.2", orgURL, processID, witRefName)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-inherited-page", url, wit)
		return nil
	}
}

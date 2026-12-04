//go:build (all || resource_workitemtrackingprocess_page) && !exclude_resource_workitemtrackingprocess_page

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccWorkitemtrackingprocessPage_Basic(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pageCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: basicPage(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "label", "Test Page"),
					testutils.TestCheckAttrGreaterThan(tfNode, "sections.#", 0),
					resource.TestCheckResourceAttrSet(tfNode, "sections.0.id"),
					resource.TestCheckResourceAttrSet(tfNode, "sections.0.overridden"),
					resource.TestCheckResourceAttrSet(tfNode, "sections.0.groups.#"),
					resource.TestCheckResourceAttr(tfNode, "page_type", "custom"),
					resource.TestCheckResourceAttr(tfNode, "locked", "false"),
					resource.TestCheckResourceAttr(tfNode, "inherited", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "overridden"),
					resource.TestCheckResourceAttr(tfNode, "is_contribution", "false"),
					resource.TestCheckResourceAttr(tfNode, "contribution.#", "0"),
					capturePageEvidence(tfNode),
				),
			},
			{
				Config:             basicPage(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: pageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessPage_Update(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pageCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: basicPage(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					testutils.TestCheckAttrGreaterThan(tfNode, "sections.#", 0),
					resource.TestCheckResourceAttr(tfNode, "page_type", "custom"),
				),
			},
			{
				Config: updatedPage(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "label", "Updated Page"),
					resource.TestCheckResourceAttr(tfNode, "visible", "false"),
					resource.TestCheckResourceAttr(tfNode, "order", "4"),
					testutils.TestCheckAttrGreaterThan(tfNode, "sections.#", 0),
					resource.TestCheckResourceAttr(tfNode, "page_type", "custom"),
					resource.TestCheckResourceAttr(tfNode, "locked", "false"),
					resource.TestCheckResourceAttr(tfNode, "inherited", "false"),
				),
			},
			{
				Config:             updatedPage(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: pageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccWorkitemtrackingprocessPage_SectionGroups checks that the groups a group
// resource adds to the page's section are exported on the page after a refresh.
func TestAccWorkitemtrackingprocessPage_SectionGroups(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pageCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: pageWithGroup(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
				),
			},
			{
				// Same configuration: the apply refreshes the page and reads the new group.
				Config: pageWithGroup(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "sections.0.groups.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "sections.0.groups.0.label", "Page Group"),
					resource.TestCheckResourceAttrSet(tfNode, "sections.0.groups.0.id"),
					resource.TestCheckResourceAttr(tfNode, "sections.0.groups.0.visible", "true"),
					resource.TestCheckResourceAttr(tfNode, "sections.0.groups.0.is_contribution", "false"),
					resource.TestCheckResourceAttrPair(tfNode, "sections.0.groups.0.id", "betterado_workitemtrackingprocess_group.test", "id"),
				),
			},
			{
				Config:             pageWithGroup(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkitemtrackingprocessPage_Contribution needs a marketplace extension
// that contributes a work item form page (ms.vss-work-web.work-item-form-page);
// the free extension the control tests use contributes only a control.
func TestAccWorkitemtrackingprocessPage_Contribution(t *testing.T) {
	contributionID := os.Getenv("AZDO_TEST_WIT_PAGE_CONTRIBUTION_ID")
	if contributionID == "" {
		t.Skip("AZDO_TEST_WIT_PAGE_CONTRIBUTION_ID not set: needs an installed extension contributing a work item form page")
	}
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_page.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             pageCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: contributionPage(workItemTypeName, processName, contributionID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_contribution", "true"),
					resource.TestCheckResourceAttr(tfNode, "contribution.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "contribution.0.contribution_id", contributionID),
					resource.TestCheckResourceAttr(tfNode, "contribution.0.inputs.Mode", "wide"),
				),
			},
			{
				Config:             contributionPage(workItemTypeName, processName, contributionID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: pageImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// pageCheckDestroy checks, against the API, that every page in the state is gone
// (the page, its work item type or its process no longer exists), then that the
// process is gone.
func pageCheckDestroy(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("pageCheckDestroy: building client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_workitemtrackingprocess_page" {
			continue
		}
		pageID := rs.Primary.ID
		processID, err := uuid.Parse(rs.Primary.Attributes["process_id"])
		if err != nil {
			return fmt.Errorf("pageCheckDestroy: process_id: %w", err)
		}
		witRefName := rs.Primary.Attributes["work_item_type_id"]

		err = testutils.EventuallyGone(func() error {
			wit, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(clients.Ctx,
				workitemtrackingprocess.GetProcessWorkItemTypeArgs{
					ProcessId:  &processID,
					WitRefName: &witRefName,
					Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
				})
			if err != nil {
				if utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, "ProcessWorkItemTypeNotFoundException") {
					return nil
				}
				return fmt.Errorf("looking up page %s: %w", pageID, err)
			}
			if wit != nil && wit.Layout != nil && wit.Layout.Pages != nil {
				for _, p := range *wit.Layout.Pages {
					if p.Id != nil && *p.Id == pageID {
						return fmt.Errorf("page %s still exists", pageID)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return testutils.CheckProcessDestroyed(s)
}

func pageWithGroup(workItemTypeName string, processName string) string {
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_group" "test" {
  process_id                    = betterado_workitemtrackingprocess_process.test.id
  work_item_type_reference_name = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  page_id                       = betterado_workitemtrackingprocess_page.test.id
  section_id                    = betterado_workitemtrackingprocess_page.test.sections[0].id
  label                         = "Page Group"
}
`, basicPage(workItemTypeName, processName))
}

func contributionPage(workItemTypeName string, processName string, contributionID string) string {
	workItemType := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_page" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  label             = "Contribution Page"
  is_contribution   = true

  contribution = [{
    contribution_id = "%s"
    inputs = {
      Mode = "wide"
    }
  }]
}
`, workItemType, contributionID)
}

func basicPage(workItemTypeName string, processName string) string {
	workItemType := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_page" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  label             = "Test Page"
}
`, workItemType)
}

func updatedPage(workItemTypeName string, processName string) string {
	workItemType := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_page" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  label             = "Updated Page"
  visible           = false
  order             = 4
}
`, workItemType)
}

func pageImportStateIdFunc(resourceName string) resource.ImportStateIdFunc {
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

// capturePageEvidence performs a real live API GET of the created page and
// persists the response as forge demo live-evidence (before the resource is
// destroyed). Best-effort: a capture failure never fails the test.
func capturePageEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		pageID := res.Primary.ID
		processID := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]

		pageUUID, err := uuid.Parse(pageID)
		if err != nil {
			return nil //nolint:nilerr // best-effort: bad ID does not fail the test
		}
		_ = pageUUID

		// Build client directly from env vars (not GetProvider().Meta() — mux path).
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort: client build failure does not fail the test
		}

		processUUID, err := uuid.Parse(processID)
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}

		workItemType, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(clients.Ctx,
			workitemtrackingprocess.GetProcessWorkItemTypeArgs{
				ProcessId:  &processUUID,
				WitRefName: &witRefName,
				Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
			})
		if err != nil || workItemType == nil || workItemType.Layout == nil || workItemType.Layout.Pages == nil {
			return nil //nolint:nilerr // best-effort
		}

		var apiResponse *workitemtrackingprocess.Page
		for i := range *workItemType.Layout.Pages {
			p := &(*workItemType.Layout.Pages)[i]
			if p.Id != nil && *p.Id == pageID {
				apiResponse = p
				break
			}
		}
		if apiResponse == nil {
			return nil
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/layout/pages/%s?api-version=7.1",
			orgURL, processID, witRefName, pageID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-page", url, apiResponse)
		return nil
	}
}

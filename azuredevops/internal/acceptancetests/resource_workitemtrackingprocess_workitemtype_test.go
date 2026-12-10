package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// getWorkItemTypeDirectClient builds an AggregatedClient directly from env vars.
// Used by CheckDestroy and evidence helpers: the provider the test harness
// starts runs in another process.
func getWorkItemTypeDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// checkWorkItemTypeDestroyed verifies that all processes and work item types
// referenced in the state are destroyed.
func checkWorkItemTypeDestroyed(s *terraform.State) error {
	clients, err := getWorkItemTypeDirectClient()
	if err != nil {
		return fmt.Errorf("checkWorkItemTypeDestroyed: failed to build ADO client: %v", err)
	}

	timeout := 10 * time.Second

	for _, res := range s.RootModule().Resources {
		switch res.Type {
		case "betterado_workitemtrackingprocess_process":
			processID, err2 := uuid.Parse(res.Primary.ID)
			if err2 != nil {
				return err2
			}
			err3 := retry.RetryContext(context.Background(), timeout, func() *retry.RetryError {
				_, err4 := clients.CoreClient.GetProcessById(context.Background(), core.GetProcessByIdArgs{
					ProcessId: &processID,
				})
				if err4 == nil {
					return retry.RetryableError(fmt.Errorf("process %s should not exist", processID))
				}
				if utils.ResponseWasNotFound(err4) {
					return nil
				}
				return retry.NonRetryableError(err4)
			})
			if err3 != nil {
				return err3
			}

		case "betterado_workitemtrackingprocess_workitemtype":
			referenceName := res.Primary.ID
			processID := res.Primary.Attributes["process_id"]

			err2 := testutils.EventuallyGone(func() error {
				_, getErr := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(context.Background(), workitemtrackingprocess.GetProcessWorkItemTypeArgs{
					ProcessId:  converter.UUID(processID),
					WitRefName: &referenceName,
					Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.None,
				})
				switch {
				case getErr == nil:
					return fmt.Errorf("work item type %s still exists after destroy", referenceName)
				case utils.ResponseWasNotFound(getErr), utils.ResponseWasTypeKey(getErr, "ProcessWorkItemTypeNotFoundException"):
					// The service answers HTTP 500 with this type key for a deleted work item type.
					return nil
				default:
					return fmt.Errorf("error reading work item type %s after destroy: %v", referenceName, getErr)
				}
			})
			if err2 != nil {
				return err2
			}
		}
	}

	return nil
}

// captureWorkItemTypeEvidence performs a live API GET of the created work item type
// and persists the response as forge demo live-evidence (before destroy).
// Best-effort: a capture failure never fails the test.
func captureWorkItemTypeEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		referenceName := res.Primary.ID
		processID := res.Primary.Attributes["process_id"]

		clients, err := getWorkItemTypeDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}

		wit, err := clients.WorkItemTrackingProcessClient.GetProcessWorkItemType(context.Background(), workitemtrackingprocess.GetProcessWorkItemTypeArgs{
			ProcessId:  converter.UUID(processID),
			WitRefName: &referenceName,
			Expand:     &workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
		})
		if err != nil || wit == nil {
			return nil //nolint:nilerr // best-effort
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workitemtypes/%s?api-version=7.1", orgURL, processID, referenceName)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-workitemtype", url, wit)
		return nil
	}
}

func TestAccWorkitemtrackingprocessWorkItemType_Basic(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_workitemtype.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicWorkItemType(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", workItemTypeName),
					resource.TestCheckResourceAttrSet(tfNode, "process_id"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					resource.TestCheckResourceAttrSet(tfNode, "color"),
					resource.TestCheckResourceAttrSet(tfNode, "icon"),
					resource.TestCheckResourceAttrSet(tfNode, "reference_name"),
					captureWorkItemTypeEvidence(tfNode),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getWorkItemTypeStateIdFunc(tfNode),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessWorkItemType_CreateAndUpdate(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()

	tfNode := "betterado_workitemtrackingprocess_workitemtype.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicWorkItemType(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", workItemTypeName),
					resource.TestCheckResourceAttrSet(tfNode, "process_id"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					resource.TestCheckResourceAttrSet(tfNode, "color"),
					resource.TestCheckResourceAttrSet(tfNode, "icon"),
					resource.TestCheckResourceAttrSet(tfNode, "reference_name"),
					resource.TestCheckResourceAttrSet(tfNode, "pages.#"),
					captureWorkItemTypeEvidence(tfNode),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getWorkItemTypeStateIdFunc(tfNode),
			},
			{
				Config: disabledWorkItemType(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", workItemTypeName),
					resource.TestCheckResourceAttrSet(tfNode, "process_id"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					resource.TestCheckResourceAttrSet(tfNode, "color"),
					resource.TestCheckResourceAttrSet(tfNode, "icon"),
					resource.TestCheckResourceAttrSet(tfNode, "reference_name"),
					resource.TestCheckResourceAttrSet(tfNode, "pages.#"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getWorkItemTypeStateIdFunc(tfNode),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessWorkItemType_Computed(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_workitemtype.test"

	computedChecks := resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(tfNode, "customization", "custom"),
		// pages: the fields the service returns for a new work item type's Details page, down to
		// the controls. (visible, locked and the overridden flags are omitted by the service when false/unset.)
		resource.TestCheckResourceAttrSet(tfNode, "pages.0.id"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.page_type", "custom"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.label", "Details"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.order", "0"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.inherited", "true"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.is_contribution", "false"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.id", "Section1"),
		resource.TestCheckResourceAttrSet(tfNode, "pages.0.sections.0.groups.0.id"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.label", "Description"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.order", "0"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.visible", "true"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.inherited", "true"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.is_contribution", "false"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.controls.0.id", "System.Description"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.controls.0.control_type", "HtmlFieldControl"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.controls.0.order", "0"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.controls.0.visible", "true"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.controls.0.inherited", "true"),
		resource.TestCheckResourceAttr(tfNode, "pages.0.sections.0.groups.0.controls.0.is_contribution", "false"),
		// layout: the header controls and the extension list.
		resource.TestCheckResourceAttr(tfNode, "layout.system_controls.0.id", "System.Title"),
		resource.TestCheckResourceAttr(tfNode, "layout.system_controls.0.control_type", "FieldControl"),
		resource.TestCheckResourceAttr(tfNode, "layout.system_controls.0.visible", "true"),
		resource.TestCheckResourceAttr(tfNode, "layout.system_controls.0.read_only", "false"),
		resource.TestCheckResourceAttr(tfNode, "layout.system_controls.0.watermark", "Enter title"),
		resource.TestCheckResourceAttrSet(tfNode, "layout.extensions.#"),
		// states and behaviors are lists the service always answers.
		resource.TestCheckResourceAttrSet(tfNode, "states.#"),
		resource.TestCheckResourceAttrSet(tfNode, "states.0.id"),
		resource.TestCheckResourceAttrSet(tfNode, "states.0.name"),
		resource.TestCheckResourceAttrSet(tfNode, "states.0.color"),
		resource.TestCheckResourceAttrSet(tfNode, "states.0.state_category"),
		resource.TestCheckResourceAttrSet(tfNode, "states.0.order"),
		resource.TestCheckResourceAttrSet(tfNode, "states.0.customization_type"),
		resource.TestCheckResourceAttrSet(tfNode, "behaviors.#"),
		captureWorkItemTypeEvidence(tfNode),
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTypeDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicWorkItemType(workItemTypeName, processName),
				Check:  computedChecks,
			},
			{
				Config:             basicWorkItemType(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: disabledWorkItemType(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "false"),
					computedChecks,
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getWorkItemTypeStateIdFunc(tfNode),
			},
		},
	})
}

func basicWorkItemType(name string, processName string) string {
	proc := process(processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}
`, proc, name)
}

func disabledWorkItemType(name string, processName string) string {
	proc := process(processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
  is_enabled = false
}
`, proc, name)
}

func getWorkItemTypeStateIdFunc(tfNode string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		res := state.RootModule().Resources[tfNode]
		id := res.Primary.Attributes["id"]
		processId := res.Primary.Attributes["process_id"]
		return fmt.Sprintf("%s/%s", processId, id), nil
	}
}

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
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

// getSystemControlDirectClient builds an AggregatedClient directly from AZDO env vars.
// Used because ProtoV6ProviderFactories does not configure the SDKv2 provider singleton,
// so testutils.GetProvider().Meta() would be nil when using GetProviderFactories().
func getSystemControlDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// systemControlLookup returns the customised system control the service holds for the
// resource at tfNode, or nil when the control is not in the edited list.
func systemControlLookup(res *terraform.ResourceState) (*workitemtrackingprocess.Control, string, error) {
	clients, err := getSystemControlDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building client: %w", err)
	}
	processId := res.Primary.Attributes["process_id"]
	witRefName := res.Primary.Attributes["work_item_type_id"]
	controlId := res.Primary.Attributes["control_id"]

	controls, err := clients.WorkItemTrackingProcessClient.GetSystemControls(context.Background(),
		workitemtrackingprocess.GetSystemControlsArgs{
			ProcessId:  converter.UUID(processId),
			WitRefName: &witRefName,
		})
	if err != nil {
		return nil, "", fmt.Errorf("getting system controls: %w", err)
	}
	url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/layout/systemcontrols?api-version=7.1-preview.1",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), processId, witRefName)
	if controls != nil {
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-system-control", url, *controls)
		for _, c := range *controls {
			if c.Id != nil && *c.Id == controlId {
				cc := c
				return &cc, url, nil
			}
		}
	}
	return nil, url, nil
}

// testCheckSystemControlReadBack asserts the service holds the control with the
// label, metadata and watermark the test set, and that the computed attributes
// in state equal what the service returns.
func testCheckSystemControlReadBack(tfNode, label, metadata, watermark string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		c, _, err := systemControlLookup(res)
		if err != nil {
			return err
		}
		if c == nil {
			return fmt.Errorf("system control %s is not customised in the service", res.Primary.Attributes["control_id"])
		}
		got := func(v *string) string {
			if v == nil {
				return ""
			}
			return *v
		}
		if got(c.Label) != label {
			return fmt.Errorf("service label = %q, want %q", got(c.Label), label)
		}
		if got(c.Metadata) != metadata {
			return fmt.Errorf("service metadata = %q, want %q", got(c.Metadata), metadata)
		}
		if got(c.Watermark) != watermark {
			return fmt.Errorf("service watermark = %q, want %q", got(c.Watermark), watermark)
		}
		if c.Order == nil || c.Height == nil || c.Inherited == nil || c.Overridden == nil || c.IsContribution == nil {
			return fmt.Errorf("service did not return every computed attribute: %+v", *c)
		}
		attrs := res.Primary.Attributes
		want := map[string]string{
			"order":           strconv.Itoa(*c.Order),
			"height":          strconv.Itoa(*c.Height),
			"inherited":       strconv.FormatBool(*c.Inherited),
			"overridden":      strconv.FormatBool(*c.Overridden),
			"is_contribution": strconv.FormatBool(*c.IsContribution),
		}
		for k, v := range want {
			if attrs[k] != v {
				return fmt.Errorf("state %s = %q, service has %q", k, attrs[k], v)
			}
		}
		return nil
	}
}

// systemControlCheckDestroy waits for the process (and with it the customisation) to be gone.
func systemControlCheckDestroy(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
}

func systemControlComputedAttrsSet(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet(tfNode, "id"),
		resource.TestCheckResourceAttrSet(tfNode, "control_type"),
		resource.TestCheckResourceAttrSet(tfNode, "order"),
		resource.TestCheckResourceAttrSet(tfNode, "height"),
		resource.TestCheckResourceAttrSet(tfNode, "inherited"),
		resource.TestCheckResourceAttrSet(tfNode, "overridden"),
		resource.TestCheckResourceAttrSet(tfNode, "is_contribution"),
		resource.TestCheckResourceAttrSet(tfNode, "contribution.#"),
	)
}

func TestAccWorkitemtrackingprocessSystemControl_Basic(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_system_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             systemControlCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: basicSystemControl(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "visible", "false"),
					systemControlComputedAttrsSet(tfNode),
					testCheckSystemControlReadBack(tfNode, "", "", ""),
				),
			},
			{
				Config:             basicSystemControl(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getSystemControlImportIdFunc(tfNode),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessSystemControl_Update(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_system_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             systemControlCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: basicSystemControl(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "visible", "false"),
					systemControlComputedAttrsSet(tfNode),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getSystemControlImportIdFunc(tfNode),
			},
			{
				Config: updatedSystemControl(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "visible", "true"),
					resource.TestCheckResourceAttr(tfNode, "label", "Custom Area"),
					resource.TestCheckResourceAttr(tfNode, "metadata", "Custom area metadata"),
					resource.TestCheckResourceAttr(tfNode, "watermark", "Custom area watermark"),
					systemControlComputedAttrsSet(tfNode),
					testCheckSystemControlReadBack(tfNode, "Custom Area", "Custom area metadata", "Custom area watermark"),
				),
			},
			{
				Config:             updatedSystemControl(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getSystemControlImportIdFunc(tfNode),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessSystemControl_Revert(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_system_control.test"

	var processId, witRefName, controlId string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             systemControlCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: basicSystemControl(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrWith(tfNode, "process_id", func(value string) error {
						processId = value
						return nil
					}),
					resource.TestCheckResourceAttrWith(tfNode, "work_item_type_id", func(value string) error {
						witRefName = value
						return nil
					}),
					resource.TestCheckResourceAttrWith(tfNode, "id", func(value string) error {
						controlId = value
						return nil
					}),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: getSystemControlImportIdFunc(tfNode),
			},
			{
				Config: removedSystemControl(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					testCheckSystemControlReverted(&processId, &witRefName, &controlId),
				),
			},
		},
	})
}

func testCheckSystemControlReverted(processId, witRefName, controlId *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getSystemControlDirectClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}

		controls, err := clients.WorkItemTrackingProcessClient.GetSystemControls(context.Background(),
			workitemtrackingprocess.GetSystemControlsArgs{
				ProcessId:  converter.UUID(*processId),
				WitRefName: witRefName,
			})
		if err != nil {
			return fmt.Errorf("error getting system controls: %+v", err)
		}

		if controls != nil {
			for _, c := range *controls {
				if c.Id != nil && *c.Id == *controlId {
					return fmt.Errorf("system control %s should have been reverted but is still modified", *controlId)
				}
			}
		}
		return nil
	}
}

func basicSystemControl(workItemTypeName string, processName string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

resource "betterado_workitemtrackingprocess_system_control" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  control_id        = "System.AreaPath"
  visible           = false
}
`, processName, agileSystemProcessTypeId, workItemTypeName)
}

func updatedSystemControl(workItemTypeName string, processName string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

resource "betterado_workitemtrackingprocess_system_control" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  control_id        = "System.AreaPath"
  visible           = true
  label             = "Custom Area"
  metadata          = "Custom area metadata"
  watermark         = "Custom area watermark"
}
`, processName, agileSystemProcessTypeId, workItemTypeName)
}

func removedSystemControl(workItemTypeName string, processName string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}
`, processName, agileSystemProcessTypeId, workItemTypeName)
}

func getSystemControlImportIdFunc(tfNode string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		res := state.RootModule().Resources[tfNode]
		id := res.Primary.Attributes["id"]
		processId := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]
		return fmt.Sprintf("%s/%s/%s", processId, witRefName, id), nil
	}
}

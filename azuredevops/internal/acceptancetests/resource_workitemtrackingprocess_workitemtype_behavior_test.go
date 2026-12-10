//go:build (all || resource_workitemtrackingprocess_workitemtype_behavior) && !exclude_resource_workitemtrackingprocess_workitemtype_behavior

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// witTypeBehaviorAccBehavior is a behavior every inherited process has.
const witTypeBehaviorAccBehavior = "System.RequirementBacklogBehavior"

func witTypeBehaviorAccClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// witTypeBehaviorAccGet reads the association the way the provider does.
func witTypeBehaviorAccGet(agg *client.AggregatedClient, processID, witRefName string) (*workitemtrackingprocess.WorkItemTypeBehavior, error) {
	return agg.WorkItemTrackingProcessClient.GetBehaviorForWorkItemType(context.Background(), workitemtrackingprocess.GetBehaviorForWorkItemTypeArgs{
		ProcessId:              converter.UUID(processID),
		WitRefNameForBehaviors: converter.String(witRefName),
		BehaviorRefName:        converter.String(witTypeBehaviorAccBehavior),
	})
}

// witTypeBehaviorAccCheckAPI reads the association back from the service and
// asserts the default flag, and writes live evidence once.
func witTypeBehaviorAccCheckAPI(tfNode string, wantDefault bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		agg, err := witTypeBehaviorAccClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		processID := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]
		got, err := witTypeBehaviorAccGet(agg, processID, witRefName)
		if err != nil {
			return fmt.Errorf("reading association back: %w", err)
		}
		if got.IsDefault == nil || *got.IsDefault != wantDefault {
			return fmt.Errorf("service reports isDefault=%v, want %v", got.IsDefault, wantDefault)
		}
		if got.Behavior == nil || got.Behavior.Id == nil || *got.Behavior.Id != witTypeBehaviorAccBehavior {
			return fmt.Errorf("service reports behavior %+v, want %s", got.Behavior, witTypeBehaviorAccBehavior)
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypesBehaviors/%s/behaviors/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), processID, witRefName, witTypeBehaviorAccBehavior)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-workitemtype-behavior", url, got)
		return nil
	}
}

// witTypeBehaviorAccCheckAbsent asserts the service no longer associates the
// work item type with the behavior while the work item type itself still exists.
func witTypeBehaviorAccCheckAbsent(witNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[witNode]
		if !ok {
			return fmt.Errorf("%s not found in state", witNode)
		}
		agg, err := witTypeBehaviorAccClient()
		if err != nil {
			return fmt.Errorf("building client: %w", err)
		}
		return testutils.EventuallyGone(func() error {
			_, getErr := witTypeBehaviorAccGet(agg, res.Primary.Attributes["process_id"], res.Primary.Attributes["reference_name"])
			if getErr == nil {
				return fmt.Errorf("behavior %s is still associated with %s", witTypeBehaviorAccBehavior, res.Primary.Attributes["reference_name"])
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return getErr
		})
	}
}

// witTypeBehaviorAccCheckDestroy asserts no association of the state survives.
func witTypeBehaviorAccCheckDestroy(s *terraform.State) error {
	agg, err := witTypeBehaviorAccClient()
	if err != nil {
		return fmt.Errorf("building client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemtrackingprocess_workitemtype_behavior" {
			continue
		}
		processID := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]
		err := testutils.EventuallyGone(func() error {
			_, getErr := witTypeBehaviorAccGet(agg, processID, witRefName)
			if getErr == nil {
				return fmt.Errorf("association %s still exists", res.Primary.ID)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return getErr
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func witTypeBehaviorAccImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("%s not found in state", tfNode)
		}
		return fmt.Sprintf("%s/%s/%s", res.Primary.Attributes["process_id"], res.Primary.Attributes["work_item_type_id"], res.Primary.Attributes["behavior_ref_name"]), nil
	}
}

func witTypeBehaviorAccHCL(processName, witName string, withAssociation bool, isDefault bool) string {
	hcl := fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}
`, processName, agileSystemProcessTypeId, witName)
	if !withAssociation {
		return hcl
	}
	return hcl + fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_workitemtype_behavior" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  behavior_ref_name = "%s"
  is_default        = %t
}
`, witTypeBehaviorAccBehavior, isDefault)
}

// Serial (resource.Test, not ParallelTest): two processes of the organisation
// that mark a work item type default for the same behavior at the same time
// race on the service, and one of them is left with is_default=false. Tests
// that set is_default therefore never run beside each other.
func TestAccWorkitemtrackingprocessWorkItemTypeBehavior_basic(t *testing.T) {
	processName := testutils.GenerateResourceName()
	witName := testutils.GenerateWorkItemTypeName()
	tfNode := "betterado_workitemtrackingprocess_workitemtype_behavior.test"
	witNode := "betterado_workitemtrackingprocess_workitemtype.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			if err := witTypeBehaviorAccCheckDestroy(s); err != nil {
				return err
			}
			return checkWorkItemTypeDestroyed(s)
		},
		Steps: []resource.TestStep{
			{
				Config: witTypeBehaviorAccHCL(processName, witName, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "work_item_type_id", witNode, "reference_name"),
					resource.TestCheckResourceAttr(tfNode, "behavior_ref_name", witTypeBehaviorAccBehavior),
					resource.TestCheckResourceAttr(tfNode, "is_default", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "is_legacy_default"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					witTypeBehaviorAccCheckAPI(tfNode, true),
				),
			},
			// Idempotency.
			{
				Config:             witTypeBehaviorAccHCL(processName, witName, true, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: witTypeBehaviorAccImportID(tfNode),
			},
			// Update: is_default is the one attribute the service lets us change in place.
			{
				Config: witTypeBehaviorAccHCL(processName, witName, true, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_default", "false"),
					witTypeBehaviorAccCheckAPI(tfNode, false),
				),
			},
			{
				Config:             witTypeBehaviorAccHCL(processName, witName, true, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Removing the resource removes the association, and the work item type stays.
			{
				Config: witTypeBehaviorAccHCL(processName, witName, false, false),
				Check:  witTypeBehaviorAccCheckAbsent(witNode),
			},
			// Re-creating it after the delete works and ends the test with an
			// association in state, so CheckDestroy covers it.
			{
				Config: witTypeBehaviorAccHCL(processName, witName, true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_default", "true"),
					witTypeBehaviorAccCheckAPI(tfNode, true),
				),
			},
		},
	})
}

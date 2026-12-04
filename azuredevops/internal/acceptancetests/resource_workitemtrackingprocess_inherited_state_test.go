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
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func TestAccWorkitemtrackingprocessInheritedState_Basic(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_state.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: inheritedStateConfig(processName, false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "name", "New"),
					resource.TestCheckResourceAttr(tfNode, "visible", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "color"),
					resource.TestCheckResourceAttr(tfNode, "state_category", "Proposed"),
					resource.TestCheckResourceAttrSet(tfNode, "order"),
					resource.TestCheckResourceAttrSet(tfNode, "customization_type"),
					inheritedStateMatchesAPI(tfNode),
				),
			},
			{
				Config:             inheritedStateConfig(processName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedStateImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessInheritedState_Update(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_state.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: inheritedStateConfig(processName, false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedStateImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: inheritedStateConfig(processName, true),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "visible", "true"),
					resource.TestCheckResourceAttr(tfNode, "state_category", "Proposed"),
					inheritedStateMatchesAPI(tfNode),
				),
			},
			{
				Config:             inheritedStateConfig(processName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedStateImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessInheritedState_RemoveFromState(t *testing.T) {
	processName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtrackingprocess_inherited_state.test"

	var stateId string
	var processId string
	var witRefName string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: inheritedStateConfig(processName, false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tfNode, tfjsonpath.New("id"),
						knownvalue.StringFunc(func(value string) error {
							stateId = value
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
				},
			},
			{
				ResourceName:      tfNode,
				ImportStateIdFunc: inheritedStateImportStateIdFunc(tfNode),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Remove the inherited_state resource from config - state should still exist in Azure DevOps
				Config: removedInheritedState(processName),
				Check: resource.ComposeTestCheckFunc(
					checkInheritedStateReverted(&processId, &witRefName, &stateId),
				),
			},
		},
	})
}

func inheritedStateConfig(processName string, visible bool) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  process_id                      = betterado_workitemtrackingprocess_process.test.id
  name                            = "Bug"
  parent_work_item_reference_name = "Microsoft.VSTS.WorkItemTypes.Bug"
}

resource "betterado_workitemtrackingprocess_inherited_state" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  name              = "New"
  visible           = %t
}
`, processName, agileSystemProcessTypeId, visible)
}

func removedInheritedState(processName string) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  process_id                      = betterado_workitemtrackingprocess_process.test.id
  name                            = "Bug"
  parent_work_item_reference_name = "Microsoft.VSTS.WorkItemTypes.Bug"
}
`, processName, agileSystemProcessTypeId)
}

func checkInheritedStateReverted(processIdStr *string, witRefName *string, stateId *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// Build the client directly from env vars — GetProvider().Meta() is nil when using
		// ProtoV6ProviderFactories (muxed provider) since the singleton is never configured.
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
		authProvider := azuredevops.NewAuthProviderPAT(pat)
		clients, err := client.GetAzdoClient(authProvider, orgURL)
		if err != nil {
			return fmt.Errorf("checkInheritedStateReverted: building client: %w", err)
		}

		processId, err := uuid.Parse(*processIdStr)
		if err != nil {
			return fmt.Errorf("invalid process_id: %w", err)
		}

		stateUUID, err := uuid.Parse(*stateId)
		if err != nil {
			return fmt.Errorf("invalid state_id: %w", err)
		}

		state, err := clients.WorkItemTrackingProcessClient.GetStateDefinition(clients.Ctx, workitemtrackingprocess.GetStateDefinitionArgs{
			ProcessId:  &processId,
			WitRefName: witRefName,
			StateId:    &stateUUID,
		})
		if err != nil {
			return fmt.Errorf("getting state definition: %w", err)
		}

		if state == nil {
			return fmt.Errorf("inherited state should still exist after removing from Terraform but it was not found")
		}

		if state.Hidden != nil && *state.Hidden == true {
			return fmt.Errorf("inherited state should have reverted to visible")
		}

		return nil
	}
}

func inheritedStateImportStateIdFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		processId := rs.Primary.Attributes["process_id"]
		witRefName := rs.Primary.Attributes["work_item_type_id"]
		stateName := rs.Primary.Attributes["name"]
		return fmt.Sprintf("%s/%s/%s", processId, witRefName, stateName), nil
	}
}

// inheritedStateMatchesAPI reads the state definition from the API and asserts
// the computed attributes in Terraform state equal what the service reports.
func inheritedStateMatchesAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource not found: %s", tfNode)
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return fmt.Errorf("inheritedStateMatchesAPI: building client: %w", err)
		}
		processID, err := uuid.Parse(rs.Primary.Attributes["process_id"])
		if err != nil {
			return err
		}
		stateID, err := uuid.Parse(rs.Primary.ID)
		if err != nil {
			return err
		}
		witRefName := rs.Primary.Attributes["work_item_type_id"]
		api, err := clients.WorkItemTrackingProcessClient.GetStateDefinition(clients.Ctx, workitemtrackingprocess.GetStateDefinitionArgs{
			ProcessId: &processID, WitRefName: &witRefName, StateId: &stateID,
		})
		if err != nil {
			return fmt.Errorf("reading state definition: %w", err)
		}
		if api.Color == nil || api.StateCategory == nil || api.Order == nil || api.CustomizationType == nil {
			return fmt.Errorf("the service returned no color, category, order or customization type: %+v", api)
		}
		want := map[string]string{
			"color":              *api.Color,
			"state_category":     *api.StateCategory,
			"order":              fmt.Sprintf("%d", *api.Order),
			"customization_type": string(*api.CustomizationType),
		}
		for attribute, expected := range want {
			if got := rs.Primary.Attributes[attribute]; got != expected {
				return fmt.Errorf("%s = %q in state, the service reports %q", attribute, got, expected)
			}
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/states/%s?api-version=7.1", strings.TrimRight(orgURL, "/"), processID, witRefName, stateID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-inherited-state", url, api)
		return nil
	}
}

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

func TestAccWorkitemtrackingprocessField_Basic(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	fieldName := generateFieldName()
	tfNode := "betterado_workitemtrackingprocess_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProcessAndFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicField(workItemTypeName, processName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_Identity(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	fieldName := generateFieldName()
	tfNode := "betterado_workitemtrackingprocess_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProcessAndFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: identityField(workItemTypeName, processName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					// allow_groups is write-only: the API never returns it, so state never holds it.
					resource.TestCheckNoResourceAttr(tfNode, "allow_groups"),
				),
			},
			{
				// Idempotency: a write-only value in the configuration is not drift.
				Config:             identityField(workItemTypeName, processName, fieldName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Import has no allow_groups to restore, and needs no ignore for it.
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_Integer(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	fieldName := generateFieldName()
	tfNode := "betterado_workitemtrackingprocess_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProcessAndFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: integerField(workItemTypeName, processName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_Update(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	fieldName := generateFieldName()
	tfNode := "betterado_workitemtrackingprocess_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProcessAndFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: basicField(workItemTypeName, processName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: updatedField(workItemTypeName, processName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_Computed(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	fieldName := generateFieldName()
	tfNode := "betterado_workitemtrackingprocess_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProcessAndFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: describedField(workItemTypeName, processName, fieldName, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "name", fieldName),
					resource.TestCheckResourceAttr(tfNode, "description", "acceptance field description"),
					resource.TestCheckResourceAttr(tfNode, "type", "string"),
					checkProcessFieldRequired(tfNode, false),
				),
			},
			{
				Config:             describedField(workItemTypeName, processName, fieldName, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: describedField(workItemTypeName, processName, fieldName, "  required = true\n  default_value = \"seeded\""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "required", "true"),
					resource.TestCheckResourceAttr(tfNode, "default_value", "seeded"),
					resource.TestCheckResourceAttr(tfNode, "name", fieldName),
					resource.TestCheckResourceAttr(tfNode, "type", "string"),
					checkProcessFieldRequired(tfNode, true),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func basicField(workItemTypeName string, processName string, fieldName string) string {
	testProcessAndWit := basicWorkItemType(workItemTypeName, processName)
	testField := fieldBasic(fieldName)
	return fmt.Sprintf(`
%s

%s

resource "betterado_workitemtrackingprocess_field" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  field_id          = betterado_workitemtracking_field.test.id
}
`, testProcessAndWit, testField)
}

func updatedField(workItemTypeName string, processName string, fieldName string) string {
	testProcessAndWit := basicWorkItemType(workItemTypeName, processName)
	testField := fieldBasic(fieldName)
	return fmt.Sprintf(`
%s

%s

resource "betterado_workitemtrackingprocess_field" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  field_id          = betterado_workitemtracking_field.test.id
  read_only         = true
  required          = true
  default_value     = "default"
}
`, testProcessAndWit, testField)
}

func identityField(workItemTypeName string, processName string, fieldName string) string {
	testProcessAndWit := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtracking_field" "test" {
  name           = "%s"
  reference_name = "Custom.%s"
  type           = "identity"
}

resource "betterado_workitemtrackingprocess_field" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  field_id          = betterado_workitemtracking_field.test.id
  allow_groups      = true
}
`, testProcessAndWit, fieldName, fieldName)
}

func integerField(workItemTypeName string, processName string, fieldName string) string {
	testProcessAndWit := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtracking_field" "test" {
  name           = "%s"
  reference_name = "Custom.%s"
  type           = "integer"
}

resource "betterado_workitemtrackingprocess_field" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  field_id          = betterado_workitemtracking_field.test.id
  default_value     = "42"
  required          = true
}
`, testProcessAndWit, fieldName, fieldName)
}

func describedField(workItemTypeName string, processName string, fieldName string, extra string) string {
	testProcessAndWit := basicWorkItemType(workItemTypeName, processName)
	return fmt.Sprintf(`
%s

resource "betterado_workitemtracking_field" "test" {
  name           = "%s"
  reference_name = "Custom.%s"
  type           = "string"
  description    = "acceptance field description"
}

resource "betterado_workitemtrackingprocess_field" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  field_id          = betterado_workitemtracking_field.test.id
%s
}
`, testProcessAndWit, fieldName, fieldName, extra)
}

// workitemtrackingprocessFieldGet reads the field assignment straight from the API.
func workitemtrackingprocessFieldGet(res *terraform.ResourceState) (*workitemtrackingprocess.ProcessWorkItemTypeField, *client.AggregatedClient, error) {
	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
	if err != nil {
		return nil, nil, err
	}
	processID, err := uuid.Parse(res.Primary.Attributes["process_id"])
	if err != nil {
		return nil, clients, err
	}
	witRefName := res.Primary.Attributes["work_item_type_id"]
	fieldRefName := res.Primary.Attributes["field_id"]
	field, err := clients.WorkItemTrackingProcessClient.GetWorkItemTypeField(context.Background(), workitemtrackingprocess.GetWorkItemTypeFieldArgs{
		ProcessId:    &processID,
		WitRefName:   &witRefName,
		FieldRefName: &fieldRefName,
		Expand:       &workitemtrackingprocess.ProcessWorkItemTypeFieldsExpandLevelValues.All,
	})
	return field, clients, err
}

// checkProcessFieldRequired asserts the API holds the wanted required flag for the
// field assignment, and records the response as live evidence.
func checkProcessFieldRequired(tfNode string, wantRequired bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		field, _, err := workitemtrackingprocessFieldGet(res)
		if err != nil {
			return fmt.Errorf("reading field %s: %w", tfNode, err)
		}
		if got := field.Required != nil && *field.Required; got != wantRequired {
			return fmt.Errorf("API required = %v, want %v", got, wantRequired)
		}
		if field.Name == nil || *field.Name != res.Primary.Attributes["name"] {
			return fmt.Errorf("API name = %v, state name = %q", field.Name, res.Primary.Attributes["name"])
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/fields/%s?$expand=all&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"),
			res.Primary.Attributes["process_id"], res.Primary.Attributes["work_item_type_id"], res.Primary.Attributes["field_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-field", url, field)
		return nil
	}
}

// checkProcessFieldAssignmentDestroyed asserts no field assignment of the state is
// still served: the process, or the work item type, is gone with it.
func checkProcessFieldAssignmentDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemtrackingprocess_field" {
			continue
		}
		res := res
		err := testutils.EventuallyGone(func() error {
			_, _, err := workitemtrackingprocessFieldGet(res)
			if err == nil {
				return fmt.Errorf("field assignment %s still exists", res.Primary.ID)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkProcessAndFieldDestroyed(s *terraform.State) error {
	if err := checkProcessFieldAssignmentDestroyed(s); err != nil {
		return err
	}
	if err := testutils.CheckProcessDestroyed(s); err != nil {
		return err
	}
	return checkFieldDestroyed(s)
}

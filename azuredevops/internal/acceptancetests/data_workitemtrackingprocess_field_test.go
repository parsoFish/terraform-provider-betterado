//go:build (all || data_workitemtrackingprocess_field) && !exclude_data_workitemtrackingprocess_field

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemtrackingprocessField_DataSource_Assigned(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	fieldName := generateFieldName()
	resourceNode := "betterado_workitemtrackingprocess_field.test"
	dataNode := "data.betterado_workitemtrackingprocess_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProcessAndFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceAssignedField(workItemTypeName, processName, fieldName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dataNode, "id", resourceNode, "id"),
					resource.TestCheckResourceAttr(dataNode, "name", fieldName),
					resource.TestCheckResourceAttr(dataNode, "description", "acceptance field description"),
					resource.TestCheckResourceAttr(dataNode, "type", "string"),
					resource.TestCheckResourceAttr(dataNode, "required", "true"),
					resource.TestCheckResourceAttr(dataNode, "read_only", "false"),
					resource.TestCheckResourceAttr(dataNode, "default_value", "seeded"),
					resource.TestCheckResourceAttr(dataNode, "customization", "custom"),
					resource.TestCheckResourceAttr(dataNode, "is_locked", "false"),
					resource.TestCheckResourceAttr(dataNode, "allowed_values.#", "0"),
					resource.TestCheckResourceAttrSet(dataNode, "url"),
					checkProcessFieldRequired(resourceNode, true),
				),
			},
			{
				Config:             hclDataSourceAssignedField(workItemTypeName, processName, fieldName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_DataSource_SystemField(t *testing.T) {
	dataNode := "data.betterado_workitemtrackingprocess_field.title"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceSystemField("System.Title"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "id", agileSystemProcessTypeId+"/Microsoft.VSTS.WorkItemTypes.Bug/System.Title"),
					resource.TestCheckResourceAttr(dataNode, "name", "Title"),
					resource.TestCheckResourceAttr(dataNode, "type", "string"),
					resource.TestCheckResourceAttr(dataNode, "required", "true"),
					resource.TestCheckResourceAttr(dataNode, "customization", "system"),
					resource.TestCheckResourceAttrSet(dataNode, "allowed_values.#"),
					checkDataSourceSystemFieldEvidence(),
				),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_DataSource_UnknownField(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataSourceSystemField("Custom.DoesNotExist"),
				ExpectError: regexp.MustCompile(`(?i)not found|does not exist|VS\d+`),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessField_DataSource_UnknownProcess(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_field" "title" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  field_id          = "System.Title"
}
`, uuid.NewString()),
				ExpectError: regexp.MustCompile(`(?i)not found|does not exist|VS\d+`),
			},
		},
	})
}

func hclDataSourceAssignedField(workItemTypeName, processName, fieldName string) string {
	return fmt.Sprintf(`
%s

data "betterado_workitemtrackingprocess_field" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.id
  field_id          = betterado_workitemtrackingprocess_field.test.field_id
}
`, describedField(workItemTypeName, processName, fieldName, "  required      = true\n  default_value = \"seeded\""))
}

func hclDataSourceSystemField(fieldID string) string {
	return fmt.Sprintf(`
data "betterado_workitemtrackingprocess_field" "title" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  field_id          = "%s"
}
`, agileSystemProcessTypeId, fieldID)
}

// checkDataSourceSystemFieldEvidence records the field the API returns for the system work item type.
func checkDataSourceSystemFieldEvidence() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		res := &terraform.ResourceState{Primary: &terraform.InstanceState{Attributes: map[string]string{
			"process_id":        agileSystemProcessTypeId,
			"work_item_type_id": "Microsoft.VSTS.WorkItemTypes.Bug",
			"field_id":          "System.Title",
		}}}
		field, _, err := workitemtrackingprocessFieldGet(res)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-field",
			"_apis/work/processes/"+agileSystemProcessTypeId+"/workItemTypes/Microsoft.VSTS.WorkItemTypes.Bug/fields/System.Title?$expand=all&api-version=7.1", field)
		return nil
	}
}

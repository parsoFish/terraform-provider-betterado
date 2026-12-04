//go:build (all || resource_workitemtracking_field) && !exclude_resource_workitemtracking_field

package acceptancetests

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const fieldStandingProjectConfig = `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}
`

// fieldSuggestedPicklist configures a picklist and a field whose is_picklist_suggested is
// set explicitly; the service derives the value from the picklist's is_suggested.
func fieldSuggestedPicklist(fieldName, listName string, suggested bool) string {
	return fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_list" "test" {
  name         = "%s"
  items        = ["Option1", "Option2"]
  is_suggested = %t
}

resource "betterado_workitemtracking_field" "test" {
  name                  = "%s"
  reference_name        = "Custom.%s"
  type                  = "string"
  picklist_id           = betterado_workitemtrackingprocess_list.test.id
  is_picklist_suggested = %t
}
`, listName, suggested, fieldName, fieldName, suggested)
}

// TestAccWorkItemTrackingField_PicklistSuggestedUpdate changes is_picklist_suggested, which
// the service cannot update in place: the field is replaced and reads back the new value.
func TestAccWorkItemTrackingField_PicklistSuggestedUpdate(t *testing.T) {
	fieldName := generateFieldName()
	listName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemtracking_field.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return checkFieldAndListDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: fieldSuggestedPicklist(fieldName, listName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_picklist_suggested", "true"),
					resource.TestCheckResourceAttr(tfNode, "is_picklist", "true"),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
				),
			},
			{
				Config:             fieldSuggestedPicklist(fieldName, listName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: fieldSuggestedPicklist(fieldName, listName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_picklist_suggested", "false"),
					resource.TestCheckResourceAttr(tfNode, "is_picklist", "true"),
				),
			},
			{
				Config:             fieldSuggestedPicklist(fieldName, listName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccWorkItemTrackingField_PicklistSuggestedNeedsPicklist rejects a value the service
// would ignore: true without a picklist.
func TestAccWorkItemTrackingField_PicklistSuggestedNeedsPicklist(t *testing.T) {
	fieldName := generateFieldName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_workitemtracking_field" "test" {
  name                  = "%s"
  reference_name        = "Custom.%s"
  type                  = "string"
  is_picklist_suggested = true
}
`, fieldName, fieldName),
				ExpectError: regexp.MustCompile(`is_picklist_suggested\s+requires\s+a\s+picklist`),
			},
		},
	})
}

// TestAccWorkItemTrackingField_ProjectScoped creates a field under a project (the standing
// fixture project; the field itself is organization-wide) and imports it with the project.
func TestAccWorkItemTrackingField_ProjectScoped(t *testing.T) {
	fieldName := generateFieldName()
	tfNode := "betterado_workitemtracking_field.test"
	config := func(description string) string {
		return fieldStandingProjectConfig + fmt.Sprintf(`
resource "betterado_workitemtracking_field" "test" {
  name           = "%s"
  reference_name = "Custom.%s"
  type           = "string"
  project_id     = data.betterado_project.project.id
  description    = "%s"
}
`, fieldName, fieldName, description)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFieldDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config("created under a project"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(tfNode, "id", "Custom."+fieldName),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					resource.TestCheckResourceAttr(tfNode, "description", "created under a project"),
				),
			},
			{
				Config:             config("created under a project"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// description is ForceNew: the field is replaced, still under the project.
				Config: config("replaced under a project"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(tfNode, "description", "replaced under a project"),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res := s.RootModule().Resources[tfNode]
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
				},
			},
		},
	})
}

// TestAccWorkItemTrackingField_InvalidReferenceName covers the reference_name validators.
func TestAccWorkItemTrackingField_InvalidReferenceName(t *testing.T) {
	config := func(referenceName string) string {
		return fmt.Sprintf(`
resource "betterado_workitemtracking_field" "test" {
  name           = "Invalid reference name"
  reference_name = "%s"
  type           = "string"
}
`, referenceName)
	}
	// validators fail at plan time, so nothing is created
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("Custom-Field"), ExpectError: regexp.MustCompile(`Invalid\s+Attribute\s+Value\s+Match`)},
			{Config: config("Custom:Field"), ExpectError: regexp.MustCompile(`Invalid\s+Attribute\s+Value\s+Match`)},
			{Config: config("Custom/Field"), ExpectError: regexp.MustCompile(`Invalid\s+Attribute\s+Value\s+Match`)},
			{Config: config("   "), ExpectError: regexp.MustCompile(`must\s+not\s+be\s+empty\s+or\s+whitespace`)},
			{Config: config("Custom." + strings.Repeat("a", 125)), ExpectError: regexp.MustCompile(`Invalid\s+Attribute\s+Value\s+Length`)},
		},
	})
}

// TestAccWorkItemTrackingField_InvalidType rejects a type outside the API's field type enum.
func TestAccWorkItemTrackingField_InvalidType(t *testing.T) {
	fieldName := generateFieldName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      fieldWithType(fieldName, "notAType"),
				ExpectError: regexp.MustCompile(`value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      fieldWithType(fieldName, "String"),
				ExpectError: regexp.MustCompile(`value\s+must\s+be\s+one\s+of`),
			},
		},
	})
}

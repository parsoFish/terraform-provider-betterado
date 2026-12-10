//go:build (all || data_workitemtracking_field_allowed_values) && !exclude_data_workitemtracking_field_allowed_values

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// witAllowedValuesHCL reads the allowed values of two fields of the Bug work
// item type in the shared fixture project: a restricted one and a free one.
func witAllowedValuesHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_workitemtracking_field_allowed_values" "state" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Bug"
  field_name     = "System.State"
}

data "betterado_workitemtracking_field_allowed_values" "title" {
  project_id     = data.betterado_project.project.id
  work_item_type = "Bug"
  field_name     = "System.Title"
}
`, SharedFixtureProjectName)
}

// witAllowedValuesCaptureEvidence reads the field from the API and keeps the
// response as live evidence. Best-effort: it never fails the test.
func witAllowedValuesCaptureEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		witType := res.Primary.Attributes["work_item_type"]
		field := res.Primary.Attributes["field_name"]
		clients, err := getDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		expand := workitemtracking.WorkItemTypeFieldsExpandLevelValues.AllowedValues
		got, err := clients.WorkItemTrackingClient.GetWorkItemTypeFieldWithReferences(context.Background(), workitemtracking.GetWorkItemTypeFieldWithReferencesArgs{
			Project: &projectID, Type: &witType, Field: &field, Expand: &expand,
		})
		if err != nil || got == nil {
			return nil //nolint:nilerr // best-effort
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/workitemtypes/%s/fields/%s?$expand=allowedValues&api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, witType, field)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtracking-field-allowed-values", url, got)
		return nil
	}
}

// TestAccWorkItemTrackingFieldAllowedValuesDataSource_Read reads the allowed
// values of System.State for Bug (the Agile states) and a field with no
// restriction (System.Title).
func TestAccWorkItemTrackingFieldAllowedValuesDataSource_Read(t *testing.T) {
	stateNode := "data.betterado_workitemtracking_field_allowed_values.state"
	titleNode := "data.betterado_workitemtracking_field_allowed_values.title"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: witAllowedValuesHCL(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(stateNode, "id"),
					resource.TestCheckResourceAttr(stateNode, "name", "State"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.#", "4"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.0", "Active"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.1", "Closed"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.2", "New"),
					resource.TestCheckResourceAttr(stateNode, "allowed_values.3", "Resolved"),
					resource.TestCheckResourceAttr(stateNode, "default_value", "New"),
					resource.TestCheckResourceAttr(stateNode, "always_required", "true"),
					resource.TestCheckResourceAttrSet(stateNode, "help_text"),
					resource.TestCheckResourceAttr(titleNode, "name", "Title"),
					resource.TestCheckResourceAttr(titleNode, "allowed_values.#", "0"),
					resource.TestCheckResourceAttr(titleNode, "default_value", ""),
					witAllowedValuesCaptureEvidence(stateNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             witAllowedValuesHCL(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

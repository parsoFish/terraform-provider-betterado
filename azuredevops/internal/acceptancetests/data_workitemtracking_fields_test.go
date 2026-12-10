//go:build (all || data_workitemtracking_fields) && !exclude_data_workitemtracking_fields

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

// witFieldsDataSourceHCL reads the fields of the shared fixture project and of
// the whole organization.
func witFieldsDataSourceHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

data "betterado_workitemtracking_fields" "project" {
  project_id = data.betterado_project.project.id
}

data "betterado_workitemtracking_fields" "organization" {}
`, SharedFixtureProjectName)
}

// witFieldsCaptureEvidence reads the project's fields from the API and keeps the
// response as live evidence. Best-effort: it never fails the test.
func witFieldsCaptureEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		fields, err := clients.WorkItemTrackingClient.GetWorkItemFields(context.Background(), workitemtracking.GetWorkItemFieldsArgs{Project: &projectID})
		if err != nil || fields == nil {
			return nil //nolint:nilerr // best-effort
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/fields?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtracking-fields", url, fields)
		return nil
	}
}

// TestAccWorkItemTrackingFieldsDataSource_Read lists the fields of a project and
// of the organization and checks the built-in System.Title field in both.
func TestAccWorkItemTrackingFieldsDataSource_Read(t *testing.T) {
	projectNode := "data.betterado_workitemtracking_fields.project"
	orgNode := "data.betterado_workitemtracking_fields.organization"

	title := map[string]string{
		"reference_name": "System.Title",
		"name":           "Title",
		"type":           "string",
		"usage":          "workItem",
		"read_only":      "false",
		"can_sort_by":    "true",
		"is_queryable":   "true",
		"is_identity":    "false",
		"is_picklist":    "false",
		"is_deleted":     "false",
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: witFieldsDataSourceHCL(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(projectNode, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(orgNode, "id", "organization"),
					resource.TestCheckResourceAttrSet(projectNode, "fields.#"),
					resource.TestCheckTypeSetElemNestedAttrs(projectNode, "fields.*", title),
					resource.TestCheckTypeSetElemNestedAttrs(orgNode, "fields.*", title),
					resource.TestCheckTypeSetElemNestedAttrs(orgNode, "fields.*", map[string]string{
						"reference_name":         "System.State",
						"supported_operations.0": "SupportedOperations.Equals",
						"picklist_id":            "",
						"is_picklist_suggested":  "false",
					}),
					witFieldsCaptureEvidence(projectNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             witFieldsDataSourceHCL(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

//go:build (all || data_workitem_types) && !exclude_data_workitem_types

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccWorkitemTypesDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_workitem_types.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_types" "test" {
  project_id = data.betterado_project.project.id
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_project.project", "id"),
					witTypeAccListAtLeast(tfNode, "work_item_types", 5),
					// Bug is a system type of the Agile process every fixture project uses.
					witTypeAccEntryEquals(tfNode, "work_item_types", "name", "Bug", map[string]string{
						"reference_name": "Microsoft.VSTS.WorkItemTypes.Bug",
						"color":          "CC293D",
						"icon_id":        "icon_insect",
						"is_disabled":    "false",
					}),
					witTypeAccEntryAttrMatches(tfNode, "work_item_types", "name", "Bug", "description", regexp.MustCompile(`\S`)),
					witTypeAccEntryAttrMatches(tfNode, "work_item_types", "name", "Bug", "icon_url", regexp.MustCompile(`icon_insect`)),
					witTypeAccEntryAttrMatches(tfNode, "work_item_types", "name", "Bug", "xml_form", regexp.MustCompile(`^<FORM>`)),
					captureWorkitemTypesEvidence(tfNode),
				),
			},
			// Idempotency, no perpetual diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemTypesDataSource_UnknownProject(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitem_types" "test" {
  project_id = %q
}
`, testutils.GenerateResourceName()),
				ExpectError: witTypeAccNotFound,
			},
		},
	})
}

// captureWorkitemTypesEvidence records what the service returns for the
// project's work item types.
func captureWorkitemTypesEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		agg, err := witTypeAccClient()
		if err != nil {
			return err
		}
		project := res.Primary.Attributes["project_id"]
		apiResponse, err := agg.WorkItemTrackingClient.GetWorkItemTypes(context.Background(), workitemtracking.GetWorkItemTypesArgs{Project: &project})
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-types", witTypeAccAPIURL("wit/workitemtypes?api-version=7.1-preview.2"), apiResponse)
		return nil
	}
}

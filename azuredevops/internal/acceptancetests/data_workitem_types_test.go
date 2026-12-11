//go:build (all || data_workitem_types) && !exclude_data_workitem_types

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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

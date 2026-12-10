//go:build (all || data_workitem_type_colors_icons) && !exclude_data_workitem_type_colors_icons

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witcoloricon"
)

func TestAccWorkitemTypeColorsIconsDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_workitem_type_colors_icons.test"
	config := witTypeAccProjectHCL() + `
data "betterado_workitem_type_colors_icons" "test" {
  project_name = data.betterado_project.project.name
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", SharedFixtureProjectName),
					witTypeAccListAtLeast(tfNode, "colors_and_icons", 5),
					witTypeAccEntryEquals(tfNode, "colors_and_icons", "work_item_type_name", "Bug", map[string]string{
						"color": "CC293D",
						"icon":  "icon_insect",
					}),
					witTypeAccListAtLeast(tfNode, "type_colors", 5),
					witTypeAccEntryEquals(tfNode, "type_colors", "work_item_type_name", "Bug", map[string]string{
						"primary_color": "CC293D",
					}),
					witTypeAccEntryAttrMatches(tfNode, "type_colors", "work_item_type_name", "Bug", "secondary_color", witTypeAccNonBlank),
					witTypeAccListAtLeast(tfNode, "state_colors", 5),
					witTypeAccEntry(tfNode, "state_colors", "work_item_type_name", "Bug", func(attrs map[string]string, prefix string) error {
						// The Bug states are New, Active, Resolved and Closed.
						if got := attrs[prefix+"states.#"]; got != "4" {
							return fmt.Errorf("Bug has %s state colours, want 4", got)
						}
						if got := attrs[prefix+"states.0.name"]; got != "New" {
							return fmt.Errorf("first Bug state = %q, want New", got)
						}
						if got := attrs[prefix+"states.0.color"]; got != "b2b2b2" {
							return fmt.Errorf("New colour = %q, want b2b2b2", got)
						}
						if got := attrs[prefix+"states.0.category"]; got != "Proposed" {
							return fmt.Errorf("New category = %q, want Proposed", got)
						}
						return nil
					}),
					captureWorkitemTypeColorsIconsEvidence(tfNode),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemTypeColorsIconsDataSource_UnknownProject(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitem_type_colors_icons" "test" {
  project_name = %q
}
`, testutils.GenerateResourceName()),
				ExpectError: witTypeAccNotFound,
			},
		},
	})
}

// captureWorkitemTypeColorsIconsEvidence records what the lookup returns. The
// lookup is a POST of the project name list (a read; GET answers 405).
func captureWorkitemTypeColorsIconsEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		agg, err := witTypeAccClient()
		if err != nil {
			return err
		}
		project := res.Primary.Attributes["project_name"]
		apiResponse, err := agg.WitColorIconClient.GetWorkItemTypeColorAndIcons(context.Background(), &witcoloricon.ProjectArgs{ProjectName: &project})
		if err != nil {
			return err
		}
		url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/wit/workItemTypeColorAndIcon?api-version=7.1-preview.1"
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-type-colors-icons", url, apiResponse)
		return nil
	}
}

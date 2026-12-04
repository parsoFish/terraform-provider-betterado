//go:build (all || data_project_properties) && !exclude_data_project_properties

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjectPropertiesDataSource_basic only reads: it never writes to the
// betterado-standing-demo fixture project.
func TestAccProjectPropertiesDataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	dataNode := "data.betterado_project_properties.test"
	filteredNode := "data.betterado_project_properties.filtered"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclProjectPropertiesDataSource(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "id", projectID),
					resource.TestCheckResourceAttr(dataNode, "project_id", projectID),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.ProcessTemplateType"),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.SourceControlGitEnabled"),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.Microsoft.TeamFoundation.Team.Count"),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.Microsoft.TeamFoundation.Team.Default"),
					// The filter narrows the request to the matching names.
					resource.TestCheckResourceAttr(filteredNode, "properties.%", "1"),
					resource.TestCheckResourceAttrPair(filteredNode, "properties.System.ProcessTemplateType", dataNode, "properties.System.ProcessTemplateType"),
				),
			},
		},
	})
}

func hclProjectPropertiesDataSource(projectID string) string {
	return fmt.Sprintf(`
data "betterado_project_properties" "test" {
  project_id = %[1]q
}

data "betterado_project_properties" "filtered" {
  project_id = %[1]q
  keys       = ["System.ProcessTemplateT*"]
}
`, projectID)
}

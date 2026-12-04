//go:build (all || data_tag_definitions) && !exclude_data_tag_definitions

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclTagDefinitionsDataSource(projectID, name string) string {
	return fmt.Sprintf(`
resource "betterado_tag_definition" "listed" {
  project_id = %[1]q
  name       = %[2]q
}

resource "betterado_tag_definition" "retired" {
  project_id = %[1]q
  name       = "%[2]s-retired"
  active     = false
}

data "betterado_tag_definitions" "active_only" {
  project_id = %[1]q
  depends_on = [betterado_tag_definition.listed, betterado_tag_definition.retired]
}

data "betterado_tag_definitions" "all" {
  project_id       = %[1]q
  include_inactive = true
  depends_on       = [betterado_tag_definition.listed, betterado_tag_definition.retired]
}
`, projectID, name)
}

// tagDefinitionsListed returns the "<name>=<active>" pairs of a data source node.
func tagDefinitionsListed(s *terraform.State, tfNode string) (map[string]string, error) {
	rs, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("data source %s not found in state", tfNode)
	}
	listed := map[string]string{}
	for key, value := range rs.Primary.Attributes {
		if strings.HasPrefix(key, "tags.") && strings.HasSuffix(key, ".name") {
			prefix := strings.TrimSuffix(key, ".name")
			listed[value] = rs.Primary.Attributes[prefix+".active"]
		}
	}
	return listed, nil
}

// TestAccTagDefinitions_DataSource_basic lists the tag definitions of the
// shared fixture project with and without the inactive ones.
func TestAccTagDefinitions_DataSource_basic(t *testing.T) {
	projectID := ResolveFixtureProjectID(t)
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkTagDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTagDefinitionsDataSource(projectID, name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_tag_definitions.all", "id", projectID),
					func(s *terraform.State) error {
						activeOnly, err := tagDefinitionsListed(s, "data.betterado_tag_definitions.active_only")
						if err != nil {
							return err
						}
						if activeOnly[name] != "true" {
							return fmt.Errorf("active listing = %v, want %q active", activeOnly, name)
						}
						if _, found := activeOnly[name+"-retired"]; found {
							return fmt.Errorf("the inactive tag definition is listed without include_inactive")
						}
						all, err := tagDefinitionsListed(s, "data.betterado_tag_definitions.all")
						if err != nil {
							return err
						}
						if all[name] != "true" || all[name+"-retired"] != "false" {
							return fmt.Errorf("full listing = %v, want %q active and %q inactive", all, name, name+"-retired")
						}
						rs := s.RootModule().Resources["data.betterado_tag_definitions.all"]
						url := fmt.Sprintf("%s/_apis/Tagging/scopes/%s/tags?includeInactive=true", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID)
						_ = testutils.CaptureLiveEvidence("acceptance-data-tag-definitions", url, rs.Primary.Attributes)
						return nil
					},
				),
			},
		},
	})
}

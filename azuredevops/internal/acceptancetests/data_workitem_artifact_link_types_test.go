//go:build (all || data_workitem_artifact_link_types) && !exclude_data_workitem_artifact_link_types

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

// TestAccWorkItemArtifactLinkTypesDataSource_basic reads the artifact link types of the organisation.
func TestAccWorkItemArtifactLinkTypesDataSource_basic(t *testing.T) {
	tf := "data.betterado_workitem_artifact_link_types.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_workitem_artifact_link_types" "test" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "artifact-link-types"),
					resource.TestCheckResourceAttrSet(tf, "link_types.#"),
					resource.TestCheckResourceAttrSet(tf, "link_types.0.link_type"),
					resource.TestCheckResourceAttrSet(tf, "link_types.0.artifact_type"),
					resource.TestCheckResourceAttrSet(tf, "link_types.0.tool_type"),
					// "Fixed in Commit" is a built-in artifact link type of every organisation.
					func(s *terraform.State) error {
						res, ok := s.RootModule().Resources[tf]
						if !ok {
							return fmt.Errorf("data source %s not found in state", tf)
						}
						for k, v := range res.Primary.Attributes {
							if strings.HasSuffix(k, ".link_type") && v == "Fixed in Commit" {
								prefix := strings.TrimSuffix(k, ".link_type")
								if res.Primary.Attributes[prefix+".artifact_type"] != "Commit" || res.Primary.Attributes[prefix+".tool_type"] != "Git" {
									return fmt.Errorf("Fixed in Commit has artifact_type %q and tool_type %q, want Commit and Git",
										res.Primary.Attributes[prefix+".artifact_type"], res.Primary.Attributes[prefix+".tool_type"])
								}
								url := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") + "/_apis/wit/artifactlinktypes?api-version=7.1-preview.1"
								_ = testutils.CaptureLiveEvidence("acceptance-data-workitem_artifact_link_types", url, res.Primary.Attributes)
								return nil
							}
						}
						return fmt.Errorf("the link type %q is missing from %s", "Fixed in Commit", tf)
					},
				),
			},
		},
	})
}

//go:build (all || data_project_collection) && !exclude_data_project_collection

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

// TestAccProjectCollection_dataSources reads the organization's collection by
// id and by name, and lists it.
func TestAccProjectCollection_dataSources(t *testing.T) {
	list := "data.betterado_project_collections.test"
	byID := "data.betterado_project_collection.by_id"
	byName := "data.betterado_project_collection.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_project_collections" "test" {}

data "betterado_project_collection" "by_id" {
  collection_id = data.betterado_project_collections.test.collections[0].collection_id
}

data "betterado_project_collection" "by_name" {
  name = data.betterado_project_collections.test.collections[0].name
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(list, "collections.#", "1"),
					resource.TestCheckResourceAttrSet(list, "collections.0.collection_id"),
					resource.TestCheckResourceAttrSet(list, "collections.0.name"),
					resource.TestCheckResourceAttrPair(byID, "id", list, "collections.0.collection_id"),
					resource.TestCheckResourceAttrPair(byID, "name", list, "collections.0.name"),
					resource.TestCheckResourceAttrPair(byName, "id", list, "collections.0.collection_id"),
					resource.TestCheckResourceAttrPair(byName, "collection_id", byID, "collection_id"),
					resource.TestCheckResourceAttrSet(byID, "state"),
					captureProjectCollectionEvidence(byID),
				),
			},
		},
	})
}

func captureProjectCollectionEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-project-collection",
			fmt.Sprintf("%s/_apis/projectCollections/%s?api-version=7.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), rs.Primary.ID),
			rs.Primary.Attributes)
		return nil
	}
}

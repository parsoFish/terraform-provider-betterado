//go:build (all || data_extension_data_collection) && !exclude_data_extension_data_collection

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclExtensionDataCollection(host extensionMgmtHost, collection, firstID, secondID string) string {
	return fmt.Sprintf(`
resource "betterado_extension_data_document" "first" {
  publisher_name  = %[1]q
  extension_name  = %[2]q
  collection_name = %[3]q
  document_id     = %[4]q
  content         = jsonencode({ order = 1 })
}

resource "betterado_extension_data_document" "second" {
  publisher_name  = %[1]q
  extension_name  = %[2]q
  collection_name = %[3]q
  document_id     = %[5]q
  content         = jsonencode({ order = 2 })
}

data "betterado_extension_data_collection" "test" {
  publisher_name  = %[1]q
  extension_name  = %[2]q
  collection_name = %[3]q
  depends_on = [
    betterado_extension_data_document.first,
    betterado_extension_data_document.second,
  ]
}
`, host.Publisher, host.Extension, collection, firstID, secondID)
}

// TestAccExtensionDataCollectionDataSource_basic lists a collection holding two
// documents written by the resource; they come back ordered by document id.
func TestAccExtensionDataCollectionDataSource_basic(t *testing.T) {
	host := extensionMgmtFindHost(t, false)
	collection := testutils.GenerateResourceName()
	// Ids that sort as first < second.
	firstID, secondID := collection+"-a", collection+"-b"
	ds := "data.betterado_extension_data_collection.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             extensionDataDocumentCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclExtensionDataCollection(host, collection, firstID, secondID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", fmt.Sprintf("%s/%s/Default/Current/%s", host.Publisher, host.Extension, collection)),
					resource.TestCheckResourceAttr(ds, "scope_type", "Default"),
					resource.TestCheckResourceAttr(ds, "scope_value", "Current"),
					resource.TestCheckResourceAttr(ds, "documents.#", "2"),
					resource.TestCheckResourceAttr(ds, "documents.0.document_id", firstID),
					resource.TestCheckResourceAttr(ds, "documents.0.content", `{"order":1}`),
					resource.TestCheckResourceAttrSet(ds, "documents.0.etag"),
					resource.TestCheckResourceAttr(ds, "documents.1.document_id", secondID),
					resource.TestCheckResourceAttr(ds, "documents.1.content", `{"order":2}`),
				),
			},
		},
	})
}

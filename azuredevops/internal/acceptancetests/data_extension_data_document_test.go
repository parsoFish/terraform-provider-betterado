//go:build (all || data_extension_data_document) && !exclude_data_extension_data_document

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclExtensionDataDocumentDataSource(host extensionMgmtHost, collection, documentID string) string {
	return fmt.Sprintf(`
resource "betterado_extension_data_document" "test" {
  publisher_name  = %[1]q
  extension_name  = %[2]q
  collection_name = %[3]q
  document_id     = %[4]q
  content = jsonencode({
    note  = "read me"
    count = 3
  })
}

data "betterado_extension_data_document" "test" {
  publisher_name  = betterado_extension_data_document.test.publisher_name
  extension_name  = betterado_extension_data_document.test.extension_name
  collection_name = betterado_extension_data_document.test.collection_name
  document_id     = betterado_extension_data_document.test.document_id
}
`, host.Publisher, host.Extension, collection, documentID)
}

// TestAccExtensionDataDocumentDataSource_basic reads back, through the data
// source, a document the resource wrote.
func TestAccExtensionDataDocumentDataSource_basic(t *testing.T) {
	host := extensionMgmtFindHost(t, false)
	collection := testutils.GenerateResourceName()
	documentID := testutils.GenerateResourceName()
	ds := "data.betterado_extension_data_document.test"
	res := "betterado_extension_data_document.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             extensionDataDocumentCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclExtensionDataDocumentDataSource(host, collection, documentID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "scope_type", "Default"),
					resource.TestCheckResourceAttr(ds, "scope_value", "Current"),
					resource.TestCheckResourceAttrPair(ds, "id", res, "id"),
					resource.TestCheckResourceAttrPair(ds, "content", res, "content"),
					resource.TestCheckResourceAttrPair(ds, "etag", res, "etag"),
					resource.TestCheckResourceAttr(ds, "content", `{"count":3,"note":"read me"}`),
				),
			},
		},
	})
}

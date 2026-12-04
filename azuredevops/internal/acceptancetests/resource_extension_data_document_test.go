//go:build (all || resource_extension_data_document) && !exclude_resource_extension_data_document

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// extensionDataDocumentStored reads the document behind the resource at address
// from the API and decodes it.
func extensionDataDocumentStored(address string, host extensionMgmtHost) func(*terraform.State) (map[string]any, error) {
	return func(s *terraform.State) (map[string]any, error) {
		attrs, err := extensionMgmtResourceAttrs(s, address)
		if err != nil {
			return nil, err
		}
		doc, err := extensionMgmtGetDocument(host, attrs["scope_type"], attrs["scope_value"], attrs["collection_name"], attrs["document_id"])
		if err != nil {
			return nil, err
		}
		var stored map[string]any
		if err := json.Unmarshal(doc, &stored); err != nil {
			return nil, fmt.Errorf("decoding the stored document: %w", err)
		}
		return stored, nil
	}
}

// extensionDataDocumentCheckStored asserts the stored document carries the
// expected note and count and returns its etag through etag.
func extensionDataDocumentCheckStored(address string, host extensionMgmtHost, note string, count int, etag *int64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		stored, err := extensionDataDocumentStored(address, host)(s)
		if err != nil {
			return err
		}
		if stored["note"] != note {
			return fmt.Errorf("stored note is %v, want %q", stored["note"], note)
		}
		if got, ok := stored["count"].(float64); !ok || int(got) != count {
			return fmt.Errorf("stored count is %v, want %d", stored["count"], count)
		}
		storedEtag, ok := stored["__etag"].(float64)
		if !ok {
			return fmt.Errorf("stored document has no __etag: %v", stored)
		}
		if etag != nil {
			*etag = int64(storedEtag)
		}
		attrs, err := extensionMgmtResourceAttrs(s, address)
		if err != nil {
			return err
		}
		if attrs["etag"] != strconv.FormatInt(int64(storedEtag), 10) {
			return fmt.Errorf("state etag %s differs from the stored __etag %v", attrs["etag"], storedEtag)
		}
		return nil
	}
}

func extensionDataDocumentCaptureEvidence(address string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := extensionMgmtResourceAttrs(s, address)
		if err != nil {
			return err
		}
		host := extensionMgmtHost{Publisher: attrs["publisher_name"], Extension: attrs["extension_name"]}
		doc, err := extensionMgmtGetDocument(host, attrs["scope_type"], attrs["scope_value"], attrs["collection_name"], attrs["document_id"])
		if err != nil {
			return err
		}
		route := fmt.Sprintf("InstalledExtensions/%s/%s/Data/Scopes/%s/%s/Collections/%s/Documents/%s",
			host.Publisher, host.Extension, attrs["scope_type"], attrs["scope_value"], attrs["collection_name"], attrs["document_id"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-extension-data-document", extensionMgmtURL(route), string(doc))
		return nil
	}
}

func extensionDataDocumentCheckDestroy(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_extension_data_document" {
			continue
		}
		attrs := res.Primary.Attributes
		if err := testutils.EventuallyGone(func() error { return extensionMgmtDocumentGone(attrs) }); err != nil {
			return err
		}
	}
	return nil
}

func hclExtensionDataDocument(host extensionMgmtHost, collection, documentID, note string, count int) string {
	id := ""
	if documentID != "" {
		id = fmt.Sprintf("document_id    = %q", documentID)
	}
	return fmt.Sprintf(`
resource "betterado_extension_data_document" "test" {
  publisher_name  = %[1]q
  extension_name  = %[2]q
  collection_name = %[3]q
  %[4]s
  content = jsonencode({
    note   = %[5]q
    count  = %[6]d
    nested = { enabled = true }
  })
}
`, host.Publisher, host.Extension, collection, id, note, count)
}

// TestAccExtensionDataDocumentResource_basic creates a document in a fresh
// collection of an installed extension, updates its content in place, imports
// it and checks every step against the API.
func TestAccExtensionDataDocumentResource_basic(t *testing.T) {
	host := extensionMgmtFindHost(t, false)
	collection := testutils.GenerateResourceName()
	documentID := testutils.GenerateResourceName()
	tf := "betterado_extension_data_document.test"
	var etagCreated, etagUpdated int64

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             extensionDataDocumentCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclExtensionDataDocument(host, collection, documentID, "alpha", 7),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "publisher_name", host.Publisher),
					resource.TestCheckResourceAttr(tf, "extension_name", host.Extension),
					resource.TestCheckResourceAttr(tf, "scope_type", "Default"),
					resource.TestCheckResourceAttr(tf, "scope_value", "Current"),
					resource.TestCheckResourceAttr(tf, "collection_name", collection),
					resource.TestCheckResourceAttr(tf, "document_id", documentID),
					resource.TestCheckResourceAttr(tf, "id", fmt.Sprintf("%s/%s/Default/Current/%s/%s", host.Publisher, host.Extension, collection, documentID)),
					resource.TestCheckResourceAttrSet(tf, "etag"),
					extensionDataDocumentCheckStored(tf, host, "alpha", 7, &etagCreated),
					extensionDataDocumentCaptureEvidence(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclExtensionDataDocument(host, collection, documentID, "alpha", 7),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update the content in place; the etag rises.
			{
				Config: hclExtensionDataDocument(host, collection, documentID, "beta", 8),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "document_id", documentID),
					extensionDataDocumentCheckStored(tf, host, "beta", 8, &etagUpdated),
					func(*terraform.State) error {
						if etagUpdated <= etagCreated {
							return fmt.Errorf("etag did not rise on update: created %d, updated %d", etagCreated, etagUpdated)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccExtensionDataDocumentResource_generatedID leaves the document id to
// the service and still manages, re-plans and imports the document.
func TestAccExtensionDataDocumentResource_generatedID(t *testing.T) {
	host := extensionMgmtFindHost(t, false)
	collection := testutils.GenerateResourceName()
	tf := "betterado_extension_data_document.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             extensionDataDocumentCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: hclExtensionDataDocument(host, collection, "", "gamma", 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "document_id"),
					resource.TestCheckResourceAttrSet(tf, "id"),
					extensionDataDocumentCheckStored(tf, host, "gamma", 1, nil),
				),
			},
			{
				Config:             hclExtensionDataDocument(host, collection, "", "gamma", 1),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

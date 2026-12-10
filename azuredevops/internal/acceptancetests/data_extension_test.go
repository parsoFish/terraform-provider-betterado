//go:build (all || data_extension) && !exclude_data_extension

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	// extensionDataBuiltInPublisher and extensionDataBuiltInName are a built-in extension, which every
	// organization has: reading it installs nothing.
	extensionDataBuiltInPublisher = "ms"
	extensionDataBuiltInName      = "feed"
	extensionDataNode             = "data.betterado_extension.test"
)

// extensionDataAttributes are the attributes the data source reads from the service that every
// installed extension, built-in or not, has a value for (a built-in extension has no registration id).
var extensionDataAttributes = []string{
	"base_uri", "fallback_base_uri", "marketplace_base_uri", "last_published",
	"manifest_version", "install_state_flags", "install_state_last_updated", "version", "extension_name",
	"publisher_name", "files.#", "demands.#", "restricted_to.#", "scope.#", "install_state_installation_issues.#",
}

func checkExtensionDataAttributesSet(node string) resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, len(extensionDataAttributes))
	for _, attribute := range extensionDataAttributes {
		checks = append(checks, resource.TestCheckResourceAttrSet(node, attribute))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// TestAccExtensionDataSource_builtIn reads a built-in extension and compares it with the service.
func TestAccExtensionDataSource_builtIn(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclExtensionDataSource(extensionDataBuiltInPublisher, extensionDataBuiltInName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(extensionDataNode, "id", extensionDataBuiltInPublisher+"/"+extensionDataBuiltInName),
					resource.TestCheckResourceAttr(extensionDataNode, "publisher_id", extensionDataBuiltInPublisher),
					resource.TestCheckResourceAttr(extensionDataNode, "extension_id", extensionDataBuiltInName),
					resource.TestCheckResourceAttr(extensionDataNode, "disabled", "false"),
					resource.TestCheckResourceAttr(extensionDataNode, "publisher_name", "Microsoft"),
					resource.TestCheckResourceAttrWith(extensionDataNode, "flags", func(value string) error {
						if !strings.Contains(value, "builtIn") {
							return fmt.Errorf("flags is %q, a built-in extension carries the builtIn flag", value)
						}
						return nil
					}),
					resource.TestCheckResourceAttrSet(extensionDataNode, "last_version_check"),
					resource.TestCheckResourceAttrSet(extensionDataNode, "service_instance_type"),
					checkExtensionDataAttributesSet(extensionDataNode),
					checkExtensionMatchesService(extensionDataNode),
					captureExtensionDataEvidence(extensionDataNode),
				),
			},
			{
				Config:             hclExtensionDataSource(extensionDataBuiltInPublisher, extensionDataBuiltInName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccExtensionDataSource_installed reads an extension this configuration installs, and the
// data source holds the same values as the resource.
func TestAccExtensionDataSource_installed(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExtensionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclExtensionDataSourceOfInstalled(extensionTestPublisher, extensionTestName),
				Check: resource.ComposeTestCheckFunc(
					checkExtensionExist(extensionTestName),
					resource.TestCheckResourceAttrPair(extensionDataNode, "id", extensionTestNode, "id"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "version", extensionTestNode, "version"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "disabled", extensionTestNode, "disabled"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "extension_name", extensionTestNode, "extension_name"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "publisher_name", extensionTestNode, "publisher_name"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "base_uri", extensionTestNode, "base_uri"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "marketplace_base_uri", extensionTestNode, "marketplace_base_uri"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "registration_id", extensionTestNode, "registration_id"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "files.#", extensionTestNode, "files.#"),
					resource.TestCheckResourceAttrPair(extensionDataNode, "scope.#", extensionTestNode, "scope.#"),
					checkExtensionDataAttributesSet(extensionDataNode),
					checkExtensionMatchesService(extensionDataNode),
				),
			},
		},
	})
}

// TestAccExtensionDataSource_notInstalled asserts an extension that is not installed is an error.
func TestAccExtensionDataSource_notInstalled(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclExtensionDataSource("betterado-no-such-publisher", "betterado-no-such-extension"),
				ExpectError: regexp.MustCompile(`Azure\s+DevOps\s+Extension\s+not\s+found`),
			},
		},
	})
}

// captureExtensionDataEvidence writes the live GET of the extension the data source read.
func captureExtensionDataEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("data source %s not found in state", node)
		}
		publisherID, extensionID := res.Primary.Attributes["publisher_id"], res.Primary.Attributes["extension_id"]
		clients, err := getDirectExtensionClient()
		if err != nil {
			return nil
		}
		ext, err := clients.ExtensionManagementClient.GetInstalledExtensionByName(context.Background(), extensionmanagement.GetInstalledExtensionByNameArgs{
			PublisherName: &publisherID, ExtensionName: &extensionID,
		})
		if err != nil {
			return nil
		}
		url := fmt.Sprintf("https://extmgmt.dev.azure.com/%s/_apis/extensionmanagement/installedextensionsbyname/%s/%s?api-version=7.1-preview.1",
			extractExtensionOrgName(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")), publisherID, extensionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-extension", url, ext)
		return nil
	}
}

func hclExtensionDataSource(publisherID, extensionID string) string {
	return fmt.Sprintf(`
data "betterado_extension" "test" {
  publisher_id = "%s"
  extension_id = "%s"
}`, publisherID, extensionID)
}

func hclExtensionDataSourceOfInstalled(publisherID, extensionID string) string {
	return fmt.Sprintf(`
resource "betterado_extension" "test" {
  publisher_id = "%s"
  extension_id = "%s"
}

data "betterado_extension" "test" {
  publisher_id = betterado_extension.test.publisher_id
  extension_id = betterado_extension.test.extension_id
}`, publisherID, extensionID)
}

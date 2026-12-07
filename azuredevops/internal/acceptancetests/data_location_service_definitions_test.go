//go:build (all || data_location_service_definitions) && !exclude_data_location_service_definitions

package acceptancetests

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The registry always holds the platform's own definitions; reading one type
// proves the list route and the nested attributes.
func TestAccLocationServiceDefinitionsDataSource_platformType(t *testing.T) {
	tf := "data.betterado_location_service_definitions.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_location_service_definitions" "test" {
  service_type = "LocationService2"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "LocationService2"),
					checkLocationServiceDefinitionsNotEmpty(tf),
					resource.TestCheckResourceAttrSet(tf, "definitions.0.identifier"),
					resource.TestCheckResourceAttr(tf, "definitions.0.service_type", "LocationService2"),
					resource.TestCheckResourceAttrSet(tf, "definitions.0.display_name"),
				),
			},
		},
	})
}

// A definition written by the resource is read back through both lookups.
func TestAccLocationServiceDefinitionsDataSource_ownDefinition(t *testing.T) {
	locationServiceDefinitionRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	identifier := uuid.NewString()
	byType := "data.betterado_location_service_definitions.by_type"
	byID := "data.betterado_location_service_definitions.by_id"
	config := hclLocationServiceDefinition(serviceType, identifier, "Contoso widgets", "widget service", locationServiceDefinitionMappingsOne) + `
data "betterado_location_service_definitions" "by_type" {
  service_type = betterado_location_service_definition.test.service_type
}

data "betterado_location_service_definitions" "by_id" {
  service_type = betterado_location_service_definition.test.service_type
  identifier   = betterado_location_service_definition.test.identifier
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLocationServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byType, "definitions.#", "1"),
					resource.TestCheckResourceAttr(byType, "definitions.0.identifier", identifier),
					resource.TestCheckResourceAttr(byType, "definitions.0.display_name", "Contoso widgets"),
					resource.TestCheckResourceAttr(byType, "definitions.0.location_mappings.#", "1"),
					resource.TestCheckResourceAttr(byType, "definitions.0.properties.owner", "contoso"),
					resource.TestCheckResourceAttr(byID, "id", serviceType+"/"+identifier),
					resource.TestCheckResourceAttr(byID, "definitions.#", "1"),
					resource.TestCheckResourceAttr(byID, "definitions.0.description", "widget service"),
					resource.TestCheckResourceAttr(byID, "definitions.0.relative_to_setting", "fullyQualified"),
					captureLocationServiceDefinitionsEvidence(byID, serviceType, identifier),
				),
			},
		},
	})
}

func checkLocationServiceDefinitionsNotEmpty(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("data source %s not found in state", node)
		}
		n, err := strconv.Atoi(rs.Primary.Attributes["definitions.#"])
		if err != nil || n == 0 {
			return fmt.Errorf("data source %s lists no definitions (definitions.# = %q)", node, rs.Primary.Attributes["definitions.#"])
		}
		return nil
	}
}

func captureLocationServiceDefinitionsEvidence(node, serviceType, identifier string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		url := fmt.Sprintf("%s/_apis/ServiceDefinitions/%s/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), serviceType, identifier)
		_ = testutils.CaptureLiveEvidence("acceptance-data-location-service-definitions", url, rs.Primary.Attributes)
		return nil
	}
}

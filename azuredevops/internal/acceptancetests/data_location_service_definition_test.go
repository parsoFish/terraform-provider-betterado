//go:build (all || data_location_service_definition) && !exclude_data_location_service_definition

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccLocationServiceDefinitionDataSource_platformDefinition reads a
// definition the platform owns and compares every attribute with what the API
// returns.
func TestAccLocationServiceDefinitionDataSource_platformDefinition(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC")
	}
	want := locationServiceDefinitionPlatformDefinition(t)
	tf := "data.betterado_location_service_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_location_service_definition" "test" {
  service_type     = "%s"
  identifier       = "%s"
  preview_fault_in = true
}
`, *want.ServiceType, want.Identifier.String()),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", *want.ServiceType+"/"+want.Identifier.String()),
					resource.TestCheckResourceAttr(tf, "service_type", *want.ServiceType),
					resource.TestCheckResourceAttr(tf, "identifier", want.Identifier.String()),
					resource.TestCheckResourceAttr(tf, "preview_fault_in", "true"),
					resource.TestCheckResourceAttr(tf, "display_name", locationServiceDefinitionString(want.DisplayName)),
					resource.TestCheckResourceAttr(tf, "relative_path", locationServiceDefinitionString(want.RelativePath)),
					resource.TestCheckResourceAttr(tf, "tool_id", locationServiceDefinitionString(want.ToolId)),
					resource.TestCheckResourceAttrSet(tf, "service_owner"),
					resource.TestCheckResourceAttr(tf, "min_version", *want.MinVersion),
					resource.TestCheckResourceAttr(tf, "max_version", *want.MaxVersion),
					resource.TestCheckResourceAttr(tf, "released_version", *want.ReleasedVersion),
					resource.TestCheckResourceAttr(tf, "resource_version", strconv.Itoa(*want.ResourceVersion)),
					resource.TestCheckResourceAttrSet(tf, "location_mappings.#"),
					captureLocationServiceDefinitionDataEvidence(want),
				),
			},
		},
	})
}

func captureLocationServiceDefinitionDataEvidence(def location.ServiceDefinition) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		url := fmt.Sprintf("%s/_apis/ServiceDefinitions/%s/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), *def.ServiceType, def.Identifier.String())
		_ = testutils.CaptureLiveEvidence("acceptance-data-location-service-definition", url, def)
		return nil
	}
}

// TestAccLocationServiceDefinitionDataSource_notFound reads a definition that
// does not exist: the service answers 200 with a null body and the data source
// says so.
func TestAccLocationServiceDefinitionDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_location_service_definition" "test" {
  service_type = "test-acc-missing"
  identifier   = "00000000-0000-4000-8000-000000000001"
}
`,
				ExpectError: regexp.MustCompile(`not found`),
			},
		},
	})
}

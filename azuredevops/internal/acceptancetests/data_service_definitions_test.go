//go:build (all || data_service_definitions) && !exclude_data_service_definitions

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// dataServiceDefinitionsListCheck asserts the data source lists exactly the
// definitions the service lists (for the service type, when given), sorted by
// service type and identifier, with the first and last entry compared field by
// field.
func dataServiceDefinitionsListCheck(dsNode, serviceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := client.GetAzdoClient(azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		args := location.GetServiceDefinitionsArgs{}
		url := os.Getenv("AZDO_ORG_SERVICE_URL") + "/_apis/serviceDefinitions?api-version=7.1-preview.1"
		if serviceType != "" {
			args.ServiceType = &serviceType
			url = os.Getenv("AZDO_ORG_SERVICE_URL") + "/_apis/serviceDefinitions/" + serviceType + "?api-version=7.1-preview.1"
		}
		defs, err := clients.LocationClient.GetServiceDefinitions(clients.Ctx, args)
		if err != nil {
			return fmt.Errorf("listing service definitions: %w", err)
		}
		if defs == nil || len(*defs) == 0 {
			return fmt.Errorf("the service lists no service definitions to compare with")
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-service-definitions", url, defs)

		want := append([]location.ServiceDefinition(nil), (*defs)...)
		sort.SliceStable(want, func(i, j int) bool {
			if *want[i].ServiceType != *want[j].ServiceType {
				return *want[i].ServiceType < *want[j].ServiceType
			}
			return want[i].Identifier.String() < want[j].Identifier.String()
		})

		got, err := strconv.Atoi(res.Primary.Attributes["definitions.#"])
		if err != nil {
			return fmt.Errorf("reading definitions.#: %w", err)
		}
		if got != len(want) {
			return fmt.Errorf("definitions.# = %d, the service lists %d", got, len(want))
		}
		for _, idx := range []int{0, len(want) - 1} {
			def := want[idx]
			expected := map[string]string{
				fmt.Sprintf("definitions.%d.id", idx):           *def.ServiceType + "/" + def.Identifier.String(),
				fmt.Sprintf("definitions.%d.service_type", idx): *def.ServiceType,
				fmt.Sprintf("definitions.%d.identifier", idx):   def.Identifier.String(),
			}
			if def.DisplayName != nil {
				expected[fmt.Sprintf("definitions.%d.display_name", idx)] = *def.DisplayName
			}
			if def.RelativePath != nil {
				expected[fmt.Sprintf("definitions.%d.relative_path", idx)] = *def.RelativePath
			}
			if def.RelativeToSetting != nil {
				expected[fmt.Sprintf("definitions.%d.relative_to_setting", idx)] = string(*def.RelativeToSetting)
			}
			if def.ToolId != nil {
				expected[fmt.Sprintf("definitions.%d.tool_id", idx)] = *def.ToolId
			}
			if def.LocationMappings != nil {
				expected[fmt.Sprintf("definitions.%d.location_mappings.#", idx)] = strconv.Itoa(len(*def.LocationMappings))
			}
			for attribute, value := range expected {
				if res.Primary.Attributes[attribute] != value {
					return fmt.Errorf("%s = %q, the service returns %q", attribute, res.Primary.Attributes[attribute], value)
				}
			}
		}
		return nil
	}
}

func TestAccDataServiceDefinitionsList_all(t *testing.T) {
	ds := "data.betterado_service_definitions.test"
	config := `data "betterado_service_definitions" "test" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "service-definitions"),
					resource.TestCheckResourceAttrSet(ds, "definitions.0.id"),
					resource.TestCheckResourceAttrSet(ds, "definitions.0.service_type"),
					resource.TestCheckResourceAttrSet(ds, "definitions.0.identifier"),
					testutils.TestCheckAttrGreaterThan(ds, "definitions.#", 1),
					dataServiceDefinitionsListCheck(ds, ""),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccDataServiceDefinitionsList_serviceType(t *testing.T) {
	ds := "data.betterado_service_definitions.test"
	config := `
data "betterado_service_definitions" "test" {
  service_type = "git"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "git"),
					resource.TestCheckResourceAttr(ds, "service_type", "git"),
					resource.TestCheckResourceAttr(ds, "definitions.0.service_type", "git"),
					testutils.TestCheckAttrGreaterThan(ds, "definitions.#", 0),
					dataServiceDefinitionsListCheck(ds, "git"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataServiceDefinitionsList_unknownServiceType: a service type the
// service does not know lists nothing.
func TestAccDataServiceDefinitionsList_unknownServiceType(t *testing.T) {
	ds := "data.betterado_service_definitions.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_service_definitions" "test" {
  service_type = "test-acc-no-such-service-type"
}
`,
				Check: resource.TestCheckResourceAttr(ds, "definitions.#", "0"),
			},
		},
	})
}

// TestAccDataServiceDefinitionsList_emptyServiceType: an empty service type is refused at plan time.
func TestAccDataServiceDefinitionsList_emptyServiceType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_service_definitions" "test" { service_type = "" }`,
				ExpectError: regexp.MustCompile(`(?s)at least 1`),
			},
		},
	})
}

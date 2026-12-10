//go:build (all || resource_location_service_definition) && !exclude_resource_location_service_definition

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// locationServiceDefinitionWriteEnv names the opt-in variable of the tests that
// write to the registry. Writing needs the "Write service definitions and/or
// access mappings" permission (ModifyLocationDataInHosted), which a personal
// access token of an ordinary organisation owner does not hold: the service
// answers "Access Denied".
const locationServiceDefinitionWriteEnv = "AZDO_TEST_LOCATION_SERVICE_DEFINITION_WRITE"

func locationServiceDefinitionRequireWrite(t *testing.T) {
	t.Helper()
	if os.Getenv(locationServiceDefinitionWriteEnv) == "" {
		t.Skipf("the token needs the ModifyLocationDataInHosted permission to write service definitions; %s not set", locationServiceDefinitionWriteEnv)
	}
}

func locationServiceDefinitionClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// locationServiceDefinitionLive reads the definition behind a resource node
// straight from the API; nil when the service does not know it.
func locationServiceDefinitionLive(s *terraform.State, node string) (*location.ServiceDefinition, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", node)
	}
	clients, err := locationServiceDefinitionClient()
	if err != nil {
		return nil, err
	}
	serviceType := rs.Primary.Attributes["service_type"]
	identifier, err := uuid.Parse(rs.Primary.Attributes["identifier"])
	if err != nil {
		return nil, err
	}
	def, err := clients.LocationClient.GetServiceDefinition(context.Background(), location.GetServiceDefinitionArgs{ServiceType: &serviceType, Identifier: &identifier})
	if err != nil {
		return nil, err
	}
	if def == nil || def.Identifier == nil {
		return nil, nil
	}
	return def, nil
}

func checkLocationServiceDefinitionLive(node, displayName, description string, mappings map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := locationServiceDefinitionLive(s, node)
		if err != nil {
			return err
		}
		if def == nil {
			return fmt.Errorf("service definition of %s is not served", node)
		}
		if def.DisplayName == nil || *def.DisplayName != displayName {
			return fmt.Errorf("live display name is %v, want %q", def.DisplayName, displayName)
		}
		if def.Description == nil || *def.Description != description {
			return fmt.Errorf("live description is %v, want %q", def.Description, description)
		}
		live := map[string]string{}
		if def.LocationMappings != nil {
			for _, m := range *def.LocationMappings {
				live[*m.AccessMappingMoniker] = *m.Location
			}
		}
		if len(live) != len(mappings) {
			return fmt.Errorf("live location mappings are %v, want %v", live, mappings)
		}
		for moniker, loc := range mappings {
			if live[moniker] != loc {
				return fmt.Errorf("live location of %s is %q, want %q", moniker, live[moniker], loc)
			}
		}
		rs := s.RootModule().Resources[node]
		url := fmt.Sprintf("%s/_apis/ServiceDefinitions/%s/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), rs.Primary.Attributes["service_type"], rs.Primary.Attributes["identifier"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-location-service-definition", url, def)
		return nil
	}
}

func checkLocationServiceDefinitionDestroyed(s *terraform.State) error {
	for name, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_location_service_definition" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			def, err := locationServiceDefinitionLive(s, name)
			if err != nil {
				return err
			}
			if def != nil {
				return fmt.Errorf("service definition %s still served after destroy", rs.Primary.ID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclLocationServiceDefinition(serviceType, identifier, displayName, description, extra string) string {
	return fmt.Sprintf(`
resource "betterado_location_service_definition" "test" {
  service_type        = %[1]q
  identifier          = %[2]q
  display_name        = %[3]q
  description         = %[4]q
  relative_to_setting = "fullyQualified"
  tool_id             = "ContosoWidgets"
  status              = "active"
  inherit_level       = "none"
  preview_fault_in    = true
%[5]s
}
`, serviceType, identifier, displayName, description, extra)
}

const (
	locationServiceDefinitionMappingsOne = `
  location_mappings = [
    {
      access_mapping_moniker = "PublicAccessMapping"
      location               = "https://widgets.contoso.example/"
    },
  ]
  properties = {
    owner = "contoso"
  }
`
	locationServiceDefinitionMappingsTwo = `
  location_mappings = [
    {
      access_mapping_moniker = "PublicAccessMapping"
      location               = "https://widgets2.contoso.example/"
    },
    {
      access_mapping_moniker = "HostGuidAccessMapping"
      location               = "https://host.contoso.example/"
    },
  ]
  properties = {
    owner = "fabrikam"
    tier  = "gold"
  }
`
)

func TestAccLocationServiceDefinition_basic(t *testing.T) {
	locationServiceDefinitionRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	identifier := uuid.NewString()
	tf := "betterado_location_service_definition.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLocationServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclLocationServiceDefinition(serviceType, identifier, "Contoso widgets", "widget service", locationServiceDefinitionMappingsOne),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", serviceType+"/"+identifier),
					resource.TestCheckResourceAttr(tf, "service_type", serviceType),
					resource.TestCheckResourceAttr(tf, "identifier", identifier),
					resource.TestCheckResourceAttr(tf, "display_name", "Contoso widgets"),
					resource.TestCheckResourceAttr(tf, "description", "widget service"),
					resource.TestCheckResourceAttr(tf, "relative_to_setting", "fullyQualified"),
					resource.TestCheckResourceAttr(tf, "tool_id", "ContosoWidgets"),
					// The service accepts these on write and never serves them: they are held from the configuration.
					resource.TestCheckResourceAttr(tf, "status", "active"),
					resource.TestCheckResourceAttr(tf, "inherit_level", "none"),
					resource.TestCheckResourceAttr(tf, "preview_fault_in", "true"),
					resource.TestCheckResourceAttr(tf, "location_mappings.#", "1"),
					resource.TestCheckResourceAttr(tf, "properties.owner", "contoso"),
					checkLocationServiceDefinitionLive(tf, "Contoso widgets", "widget service", map[string]string{"PublicAccessMapping": "https://widgets.contoso.example/"}),
				),
			},
			{
				Config:             hclLocationServiceDefinition(serviceType, identifier, "Contoso widgets", "widget service", locationServiceDefinitionMappingsOne),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclLocationServiceDefinition(serviceType, identifier, "Fabrikam widgets", "updated widget service", locationServiceDefinitionMappingsTwo),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "display_name", "Fabrikam widgets"),
					resource.TestCheckResourceAttr(tf, "description", "updated widget service"),
					resource.TestCheckResourceAttr(tf, "location_mappings.#", "2"),
					resource.TestCheckResourceAttr(tf, "properties.tier", "gold"),
					checkLocationServiceDefinitionLive(tf, "Fabrikam widgets", "updated widget service", map[string]string{
						"PublicAccessMapping":   "https://widgets2.contoso.example/",
						"HostGuidAccessMapping": "https://host.contoso.example/",
					}),
				),
			},
			{
				Config:             hclLocationServiceDefinition(serviceType, identifier, "Fabrikam widgets", "updated widget service", locationServiceDefinitionMappingsTwo),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// A mapping dropped from the configuration is removed from the registry.
			{
				Config: hclLocationServiceDefinition(serviceType, identifier, "Fabrikam widgets", "updated widget service", locationServiceDefinitionMappingsOne),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "location_mappings.#", "1"),
					checkLocationServiceDefinitionLive(tf, "Fabrikam widgets", "updated widget service", map[string]string{"PublicAccessMapping": "https://widgets.contoso.example/"}),
				),
			},
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"status", "inherit_level", "preview_fault_in"},
			},
		},
	})
}

// The identifier is generated when it is not configured.
func TestAccLocationServiceDefinition_generatedIdentifier(t *testing.T) {
	locationServiceDefinitionRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	tf := "betterado_location_service_definition.test"
	config := fmt.Sprintf(`
resource "betterado_location_service_definition" "test" {
  service_type     = %q
  display_name     = "Contoso generated"
  preview_fault_in = true

  location_mappings = [
    {
      access_mapping_moniker = "PublicAccessMapping"
      location               = "https://generated.contoso.example/"
    },
  ]
}
`, serviceType)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLocationServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(tf, "identifier", regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)),
					resource.TestCheckResourceAttr(tf, "display_name", "Contoso generated"),
					resource.TestCheckResourceAttr(tf, "preview_fault_in", "true"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tf, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"preview_fault_in"}},
		},
	})
}

// A create does not overwrite a definition the service already holds: a second
// resource with the key of the first must fail, and the first must keep what it
// wrote.
func TestAccLocationServiceDefinition_refusesAnExistingDefinition(t *testing.T) {
	locationServiceDefinitionRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	identifier := uuid.NewString()
	tf := "betterado_location_service_definition.test"
	first := hclLocationServiceDefinition(serviceType, identifier, "kept", "kept", locationServiceDefinitionMappingsOne)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLocationServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{Config: first},
			{
				Config: first + fmt.Sprintf(`
resource "betterado_location_service_definition" "second" {
  service_type = %q
  identifier   = %q
  display_name = "must not be written"
  depends_on   = [betterado_location_service_definition.test]
}
`, serviceType, identifier),
				ExpectError: regexp.MustCompile(`already exists`),
			},
			{
				Config: first,
				Check:  checkLocationServiceDefinitionLive(tf, "kept", "kept", map[string]string{"PublicAccessMapping": "https://widgets.contoso.example/"}),
			},
		},
	})
}

// Importing a definition the platform owns reads it, writes nothing (an import
// step reads, and the state is neither kept nor applied) and compares every
// attribute with the API. It runs against any organisation.
func TestAccLocationServiceDefinition_importPlatformDefinition(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC")
	}
	want := locationServiceDefinitionPlatformDefinition(t)
	id := *want.ServiceType + "/" + want.Identifier.String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_location_service_definition" "test" {
  service_type = %q
  identifier   = %q
}
`, *want.ServiceType, want.Identifier.String()),
				ResourceName:  "betterado_location_service_definition.test",
				ImportState:   true,
				ImportStateId: id,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("imported %d resources, want 1", len(states))
					}
					a := states[0].Attributes
					checks := map[string]string{
						"id":               id,
						"service_type":     *want.ServiceType,
						"identifier":       want.Identifier.String(),
						"display_name":     locationServiceDefinitionString(want.DisplayName),
						"relative_path":    locationServiceDefinitionString(want.RelativePath),
						"tool_id":          locationServiceDefinitionString(want.ToolId),
						"min_version":      *want.MinVersion,
						"max_version":      *want.MaxVersion,
						"released_version": *want.ReleasedVersion,
						"resource_version": strconv.Itoa(*want.ResourceVersion),
					}
					for k, v := range checks {
						if v != "" && a[k] != v {
							return fmt.Errorf("imported %s = %q, want %q", k, a[k], v)
						}
					}
					if a["service_owner"] == "" {
						return fmt.Errorf("imported service_owner is not set")
					}
					return nil
				},
			},
		},
	})
}

func TestAccLocationServiceDefinition_validation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclLocationServiceDefinition("ContosoWidgets", "not-a-uuid", "x", "x", ""),
				ExpectError: regexp.MustCompile(`not a UUID`),
				PlanOnly:    true,
			},
			{
				Config: `
resource "betterado_location_service_definition" "test" {
  service_type        = "ContosoWidgets"
  relative_to_setting = "elsewhere"
}
`,
				ExpectError: regexp.MustCompile(`relative_to_setting`),
				PlanOnly:    true,
			},
			{
				Config: `
resource "betterado_location_service_definition" "test" {
  service_type = "Contoso/Widgets"
}
`,
				ExpectError: regexp.MustCompile(`must not be empty, contain`),
				PlanOnly:    true,
			},
		},
	})
}

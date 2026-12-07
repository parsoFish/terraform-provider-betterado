//go:build (all || resource_service_definition) && !exclude_resource_service_definition

package acceptancetests

import (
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

const (
	serviceDefinitionAccTF = "betterado_service_definition.test"

	// serviceDefinitionAccWriteEnv opts a test that writes a service definition in.
	// Writing needs the ModifyLocationDataInHosted permission ("Write service
	// definitions and/or access mappings"), which an ordinary personal access
	// token does not hold: the service answers Access Denied. The variable names
	// an identity the operator knows has it.
	serviceDefinitionAccWriteEnv = "AZDO_TEST_ORG_WRITE_SERVICE_DEFINITION"
)

func serviceDefinitionAccRequireWrite(t *testing.T) {
	t.Helper()
	if os.Getenv(serviceDefinitionAccWriteEnv) == "" {
		t.Skipf("writing a service definition needs the ModifyLocationDataInHosted permission; %s not set", serviceDefinitionAccWriteEnv)
	}
}

// serviceDefinitionAccClient builds an AggregatedClient from the AZDO env vars
// for the checks (the provider factories do not expose the provider's own).
func serviceDefinitionAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// serviceDefinitionAccLive reads the definition behind a resource node straight
// from the API; nil means the service holds none (it answers a missing
// definition with a null body).
func serviceDefinitionAccLive(serviceType, identifier string) (*location.ServiceDefinition, error) {
	c, err := serviceDefinitionAccClient()
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(identifier)
	if err != nil {
		return nil, err
	}
	def, err := c.LocationClient.GetServiceDefinition(c.Ctx, location.GetServiceDefinitionArgs{ServiceType: &serviceType, Identifier: &id})
	if err != nil {
		return nil, err
	}
	if def == nil || def.Identifier == nil {
		return nil, nil
	}
	return def, nil
}

func checkServiceDefinitionLive(tfNode string, check func(*location.ServiceDefinition) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		def, err := serviceDefinitionAccLive(rs.Primary.Attributes["service_type"], rs.Primary.Attributes["identifier"])
		if err != nil {
			return err
		}
		if def == nil {
			return fmt.Errorf("the service holds no definition %s", rs.Primary.ID)
		}
		return check(def)
	}
}

func serviceDefinitionAccString(got *string) string {
	if got == nil {
		return ""
	}
	return *got
}

func checkServiceDefinitionDestroyed(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_service_definition" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			def, err := serviceDefinitionAccLive(rs.Primary.Attributes["service_type"], rs.Primary.Attributes["identifier"])
			if err != nil {
				return err
			}
			if def != nil {
				return fmt.Errorf("service definition %s still exists", rs.Primary.ID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func captureServiceDefinitionEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		def, err := serviceDefinitionAccLive(rs.Primary.Attributes["service_type"], rs.Primary.Attributes["identifier"])
		if err != nil || def == nil {
			return nil
		}
		url := fmt.Sprintf("%s/_apis/ServiceDefinitions/%s/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), rs.Primary.Attributes["service_type"], rs.Primary.Attributes["identifier"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-service-definition", url, def)
		return nil
	}
}

// TestAccServiceDefinition_basic (skipped unless the opt-in variable is set)
// creates a service definition of its own under
// a service type no client resolves, reads it back, updates it, imports it and
// deletes it. It touches nothing else of the location service.
func TestAccServiceDefinition_basic(t *testing.T) {
	serviceDefinitionAccRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	identifier := uuid.NewString()
	parent := uuid.NewString()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServiceDefinitionFull(serviceType, identifier, parent, "Test definition", "https://test-acc.example.com/one/", "alpha", "tool-one"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "id", serviceType+"/"+identifier),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "service_type", serviceType),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "identifier", identifier),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "display_name", "Test definition"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "description", "Created by an acceptance test"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "relative_path", "/_apis/test-acc"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "relative_to_setting", "fullyQualified"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "tool_id", "tool-one"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "parent_service_type", serviceType),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "parent_identifier", parent),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "status", "active"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "inherit_level", "none"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "location_mappings.#", "2"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "location_mappings.0.access_mapping_moniker", "PublicAccessMapping"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "location_mappings.0.location", "https://test-acc.example.com/one/"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "location_mappings.1.access_mapping_moniker", "HostGuidAccessMapping"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "properties.%", "2"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "properties.flavour", "alpha"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "properties.kind", "acceptance"),
					resource.TestCheckResourceAttrSet(serviceDefinitionAccTF, "service_owner"),
					// The service reports no API version for a definition that is not a route of its own.
					resource.TestCheckNoResourceAttr(serviceDefinitionAccTF, "max_version"),
					checkServiceDefinitionLive(serviceDefinitionAccTF, func(d *location.ServiceDefinition) error {
						if got := serviceDefinitionAccString(d.DisplayName); got != "Test definition" {
							return fmt.Errorf("live display name = %q", got)
						}
						if d.LocationMappings == nil || len(*d.LocationMappings) != 2 {
							return fmt.Errorf("live location mappings = %v", d.LocationMappings)
						}
						return nil
					}),
					captureServiceDefinitionEvidence(serviceDefinitionAccTF),
					// The data source reads the same definition.
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "id", serviceDefinitionAccTF, "id"),
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "display_name", serviceDefinitionAccTF, "display_name"),
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "service_owner", serviceDefinitionAccTF, "service_owner"),
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "tool_id", serviceDefinitionAccTF, "tool_id"),
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "parent_identifier", serviceDefinitionAccTF, "parent_identifier"),
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "location_mappings.#", serviceDefinitionAccTF, "location_mappings.#"),
					resource.TestCheckResourceAttrPair("data.betterado_service_definition.test", "properties.flavour", serviceDefinitionAccTF, "properties.flavour"),
				),
			},
			{
				Config:             hclServiceDefinitionFull(serviceType, identifier, parent, "Test definition", "https://test-acc.example.com/one/", "alpha", "tool-one"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            serviceDefinitionAccTF,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"status", "inherit_level", "preview_fault_in"},
			},
			// Update in place: new name, a replaced location, a changed property, a cleared tool id.
			{
				Config: hclServiceDefinitionFull(serviceType, identifier, parent, "Renamed definition", "https://test-acc.example.com/two/", "beta", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "display_name", "Renamed definition"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "location_mappings.0.location", "https://test-acc.example.com/two/"),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "properties.flavour", "beta"),
					resource.TestCheckNoResourceAttr(serviceDefinitionAccTF, "tool_id"),
					checkServiceDefinitionLive(serviceDefinitionAccTF, func(d *location.ServiceDefinition) error {
						if got := serviceDefinitionAccString(d.DisplayName); got != "Renamed definition" {
							return fmt.Errorf("live display name = %q", got)
						}
						if got := serviceDefinitionAccString(d.ToolId); got != "" {
							return fmt.Errorf("live tool id = %q, want it cleared", got)
						}
						return nil
					}),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceDefinitionAccTF, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config:             hclServiceDefinitionFull(serviceType, identifier, parent, "Renamed definition", "https://test-acc.example.com/two/", "beta", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccServiceDefinition_generatedIdentifier leaves the identifier to the
// provider and reads the definition with preview_fault_in set.
func TestAccServiceDefinition_generatedIdentifier(t *testing.T) {
	serviceDefinitionAccRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	identifierPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclServiceDefinitionMinimal(serviceType),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith(serviceDefinitionAccTF, "identifier", func(v string) error {
						if !identifierPattern.MatchString(v) {
							return fmt.Errorf("identifier %q is not a UUID", v)
						}
						return nil
					}),
					resource.TestCheckResourceAttr(serviceDefinitionAccTF, "preview_fault_in", "true"),
					resource.TestCheckNoResourceAttr(serviceDefinitionAccTF, "description"),
					resource.TestCheckNoResourceAttr(serviceDefinitionAccTF, "location_mappings.#"),
				),
			},
			{
				Config:             hclServiceDefinitionMinimal(serviceType),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccServiceDefinition_refusesAnExistingDefinition proves a create does not
// overwrite a definition the service already holds: a second resource with the
// key of the first must fail, and the first must keep what it wrote.
func TestAccServiceDefinition_refusesAnExistingDefinition(t *testing.T) {
	serviceDefinitionAccRequireWrite(t)
	serviceType := testutils.GenerateResourceName()
	identifier := uuid.NewString()
	first := hclServiceDefinitionMinimalKeyed(serviceType, identifier, "kept")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceDefinitionDestroyed,
		Steps: []resource.TestStep{
			{Config: first},
			{
				Config: first + fmt.Sprintf(`
resource "betterado_service_definition" "second" {
  service_type = "%s"
  identifier   = "%s"
  display_name = "must not be written"
  depends_on   = [betterado_service_definition.test]
}
`, serviceType, identifier),
				ExpectError: regexp.MustCompile(`already exists`),
			},
			{
				Config: first,
				Check: checkServiceDefinitionLive(serviceDefinitionAccTF, func(d *location.ServiceDefinition) error {
					if got := serviceDefinitionAccString(d.DisplayName); got != "kept" {
						return fmt.Errorf("live display name = %q, want it untouched", got)
					}
					return nil
				}),
			},
		},
	})
}

// TestAccServiceDefinition_importPlatformDefinition imports a definition the
// platform owns and checks the resource's read of it against the API. It writes
// nothing: an import step reads, and the state is not kept or applied.
func TestAccServiceDefinition_importPlatformDefinition(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests need TF_ACC")
	}
	want := serviceDefinitionAccPlatformDefinition(t)
	id := *want.ServiceType + "/" + want.Identifier.String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_service_definition" "test" {
  service_type = "%s"
  identifier   = "%s"
}
`, *want.ServiceType, want.Identifier.String()),
				ResourceName:  serviceDefinitionAccTF,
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
						"display_name":     serviceDefinitionAccString(want.DisplayName),
						"relative_path":    serviceDefinitionAccString(want.RelativePath),
						"tool_id":          serviceDefinitionAccString(want.ToolId),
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

func hclServiceDefinitionMinimalKeyed(serviceType, identifier, displayName string) string {
	return fmt.Sprintf(`
resource "betterado_service_definition" "test" {
  service_type = "%s"
  identifier   = "%s"
  display_name = "%s"
}
`, serviceType, identifier, displayName)
}

func hclServiceDefinitionFull(serviceType, identifier, parent, displayName, mapping, flavour, toolID string) string {
	tool := "null"
	if toolID != "" {
		tool = fmt.Sprintf("%q", toolID)
	}
	return fmt.Sprintf(`
resource "betterado_service_definition" "test" {
  service_type        = "%[1]s"
  identifier          = "%[2]s"
  display_name        = "%[4]s"
  description         = "Created by an acceptance test"
  relative_path       = "/_apis/test-acc"
  relative_to_setting = "fullyQualified"
  tool_id             = %[7]s
  parent_service_type = "%[1]s"
  parent_identifier   = "%[3]s"
  status              = "active"
  inherit_level       = "none"
  location_mappings = [
    {
      access_mapping_moniker = "PublicAccessMapping"
      location               = "%[5]s"
    },
    {
      access_mapping_moniker = "HostGuidAccessMapping"
      location               = "https://test-acc.example.com/host/"
    },
  ]
  properties = {
    flavour = "%[6]s"
    kind    = "acceptance"
  }
}

data "betterado_service_definition" "test" {
  service_type = betterado_service_definition.test.service_type
  identifier   = betterado_service_definition.test.identifier
}
`, serviceType, identifier, parent, displayName, mapping, flavour, tool)
}

func hclServiceDefinitionMinimal(serviceType string) string {
	return fmt.Sprintf(`
resource "betterado_service_definition" "test" {
  service_type     = "%s"
  preview_fault_in = true
}
`, serviceType)
}

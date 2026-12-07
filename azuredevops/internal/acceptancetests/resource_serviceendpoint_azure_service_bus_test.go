//go:build (all || resource_serviceendpoint_azure_service_bus) && !exclude_resource_serviceendpoint_azure_service_bus

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpAzureServiceBusType          = "betterado_serviceendpoint_azure_service_bus"
	svcEpAzureServiceBusEvidenceLabel = "acceptance-resource-azure_service_bus"
)

// All tests use the shared fixture project (betterado-standing-demo): the
// organisation sits at its project cap, so a test that creates a project fails.

// TestAccServiceEndpointAzureServiceBus_basic applies a minimal endpoint,
// asserts the read-back values and the server defaults, re-plans, and imports
// it by project ID and by project name (the connection string is write-only).
func TestAccServiceEndpointAzureServiceBus_basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpAzureServiceBusType + ".test"
	config := hclSvcEndpointAzureServiceBusResourceBasic(serviceEndpointName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpAzureServiceBusType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "connection_string", "connectionstring"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "queue_name", "testqueue"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization.scheme", "None"),
					captureSvcEpEvidence(svcEpAzureServiceBusEvidenceLabel, tfSvcEpNode),
				),
			},
			{
				// idempotency: re-plan must produce no diff
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(tfSvcEpNode),
				ImportStateVerifyIgnore: []string{"connection_string"},
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(tfSvcEpNode),
				ImportStateVerifyIgnore: []string{"connection_string"},
			},
		},
	})
}

// TestAccServiceEndpointAzureServiceBus_complete sets a non-default description.
func TestAccServiceEndpointAzureServiceBus_complete(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpAzureServiceBusType + ".test"
	config := hclSvcEndpointAzureServiceBusResourceComplete(serviceEndpointName, description)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpAzureServiceBusType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "connection_string", "connectionstring"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "queue_name", "testqueue"),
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

// TestAccServiceEndpointAzureServiceBus_update changes every updatable
// attribute, re-plans, and imports the updated endpoint.
func TestAccServiceEndpointAzureServiceBus_update(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpAzureServiceBusType + ".test"
	updated := hclSvcEndpointAzureServiceBusResourceUpdate(serviceEndpointNameSecond, description)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpAzureServiceBusType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAzureServiceBusResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "connection_string", "connectionstring"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "queue_name", "testqueue"),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "connection_string", "connectionstringupdate"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "queue_name", "testqueueupdate"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(tfSvcEpNode),
				ImportStateVerifyIgnore: []string{"connection_string"},
			},
		},
	})
}

func TestAccServiceEndpointAzureServiceBus_requiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpAzureServiceBusType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpAzureServiceBusType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAzureServiceBusResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointAzureServiceBusResourceRequiresImport(serviceEndpointName),
				ExpectError: regexp.MustCompile(fmt.Sprintf("Service connection with name %s already exists", regexp.QuoteMeta(serviceEndpointName))),
			},
		},
	})
}

const hclSvcEndpointAzureServiceBusProject = `
data "betterado_project" "test" {
  name = %q
}
`

func hclSvcEndpointAzureServiceBusResourceBasic(serviceEndpointName string) string {
	return fmt.Sprintf(hclSvcEndpointAzureServiceBusProject, SharedFixtureProjectName) + fmt.Sprintf(`
resource "betterado_serviceendpoint_azure_service_bus" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  connection_string     = "connectionstring"
  queue_name            = "testqueue"
}
`, serviceEndpointName)
}

func hclSvcEndpointAzureServiceBusResourceComplete(serviceEndpointName, description string) string {
	return fmt.Sprintf(hclSvcEndpointAzureServiceBusProject, SharedFixtureProjectName) + fmt.Sprintf(`
resource "betterado_serviceendpoint_azure_service_bus" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  description           = %q
  connection_string     = "connectionstring"
  queue_name            = "testqueue"
}
`, serviceEndpointName, description)
}

func hclSvcEndpointAzureServiceBusResourceUpdate(serviceEndpointName, description string) string {
	return fmt.Sprintf(hclSvcEndpointAzureServiceBusProject, SharedFixtureProjectName) + fmt.Sprintf(`
resource "betterado_serviceendpoint_azure_service_bus" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %q
  description           = %q
  connection_string     = "connectionstringupdate"
  queue_name            = "testqueueupdate"
}
`, serviceEndpointName, description)
}

func hclSvcEndpointAzureServiceBusResourceRequiresImport(serviceEndpointName string) string {
	return hclSvcEndpointAzureServiceBusResourceBasic(serviceEndpointName) + `
resource "betterado_serviceendpoint_azure_service_bus" "import" {
  project_id            = betterado_serviceendpoint_azure_service_bus.test.project_id
  service_endpoint_name = betterado_serviceendpoint_azure_service_bus.test.service_endpoint_name
  description           = betterado_serviceendpoint_azure_service_bus.test.description
  connection_string     = betterado_serviceendpoint_azure_service_bus.test.connection_string
  queue_name            = betterado_serviceendpoint_azure_service_bus.test.queue_name
}
`
}

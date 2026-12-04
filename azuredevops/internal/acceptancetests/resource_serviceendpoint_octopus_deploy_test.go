package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointOctopusDeploy_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOctopusExtensionEnv, "OctopusEndpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_octopusdeploy"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointOctopusDeployResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointOctopusDeploy_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOctopusExtensionEnv, "OctopusEndpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_octopusdeploy"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointOctopusDeployResourceComplete(projectName, serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "url"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "api_key"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointOctopusDeploy_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOctopusExtensionEnv, "OctopusEndpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_octopusdeploy"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointOctopusDeployResourceBasic(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointOctopusDeployResourceUpdate(projectName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "url"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "api_key"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointOctopusDeploy_RequiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOctopusExtensionEnv, "OctopusEndpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_octopusdeploy"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointOctopusDeployResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointOctopusDeployResourceRequiresImport(projectName, serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointOctopusDeployResourceBasic(projectName string, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  description        = "Managed by Terraform"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_serviceendpoint_octopusdeploy" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%[2]s"
  url                   = "https://dev.azure.com"
  api_key               = "000000000000000000000000000000000000"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointOctopusDeployResourceComplete(projectName string, serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  description        = "Managed by Terraform"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_serviceendpoint_octopusdeploy" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%[2]s"
  url                   = "https://dev.azure.com"
  api_key               = "000000000000000000000000000000000000"
  ignore_ssl_error      = true
  description           = "%[3]s"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointOctopusDeployResourceUpdate(projectName string, serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  description        = "Managed by Terraform"
  visibility         = "private"
  version_control    = "Git"
  work_item_template = "Agile"
}

resource "betterado_serviceendpoint_octopusdeploy" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%[2]s"
  url                   = "https://dev.azure.com"
  api_key               = "000000000000000000000000000000000000"
  ignore_ssl_error      = true
  description           = "%[3]s"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointOctopusDeployResourceRequiresImport(projectName string, serviceEndpointName string) string {
	template := hclSvcEndpointOctopusDeployResourceBasic(projectName, serviceEndpointName)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_octopusdeploy" "import" {
  project_id            = betterado_serviceendpoint_octopusdeploy.test.project_id
  service_endpoint_name = betterado_serviceendpoint_octopusdeploy.test.service_endpoint_name
  description           = betterado_serviceendpoint_octopusdeploy.test.description
  url                   = betterado_serviceendpoint_octopusdeploy.test.url
  api_key               = "000000000000000000000000000000000000"
  ignore_ssl_error      = betterado_serviceendpoint_octopusdeploy.test.ignore_ssl_error
}
`, template)
}

// svcEpOctopusExtensionEnv names the variable an operator sets when the Octopus
// Deploy marketplace extension (endpoint type OctopusEndpoint) is installed in
// the organisation under test.
const svcEpOctopusExtensionEnv = "AZDO_TEST_OCTOPUS_EXTENSION"

// TestAccServiceEndpointOctopusDeploy_importAndDataSource covers import and the
// betterado_serviceendpoint_octopusdeploy data source in the shared fixture
// project: apply with a non-default ignore_ssl_error, idempotency, update, the
// data source by ID and by name, then import by project ID and by project name
// (the API key is write-only).
func TestAccServiceEndpointOctopusDeploy_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpOctopusExtensionEnv, "OctopusEndpoint")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_octopusdeploy"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointOctopusDeployShared(name, "first", true)
	updated := hclSvcEndpointOctopusDeployShared(updatedName, "second", false) + hclSvcEndpointOctopusDeployDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.octopus.example.com"),
					resource.TestCheckResourceAttr(node, "ignore_ssl_error", "true"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					captureSvcEpEvidence("acceptance-resource-octopusdeploy", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.octopus.example.com"),
					resource.TestCheckResourceAttr(node, "ignore_ssl_error", "false"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.octopus.example.com"),
					resource.TestCheckResourceAttr(dsByID, "ignore_ssl_error", "false"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://second.octopus.example.com"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"api_key"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"api_key"},
			},
		},
	})
}

// hclSvcEndpointOctopusDeployShared returns HCL for an Octopus Deploy endpoint
// in the shared fixture project; prefix varies every value that can be updated.
func hclSvcEndpointOctopusDeployShared(serviceEndpointName, prefix string, ignoreSSLError bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_octopusdeploy" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.octopus.example.com"
  api_key               = "API-0000000000000000000000000000"
  ignore_ssl_error      = %[4]t
}
`, serviceEndpointName, prefix, SharedFixtureProjectName, ignoreSSLError)
}

func hclSvcEndpointOctopusDeployDataSources() string {
	return `
data "betterado_serviceendpoint_octopusdeploy" "by_id" {
  project_id          = betterado_serviceendpoint_octopusdeploy.test.project_id
  service_endpoint_id = betterado_serviceendpoint_octopusdeploy.test.id
}

data "betterado_serviceendpoint_octopusdeploy" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_octopusdeploy.test.service_endpoint_name
}
`
}

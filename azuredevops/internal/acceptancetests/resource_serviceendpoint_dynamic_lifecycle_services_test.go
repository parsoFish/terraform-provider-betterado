package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointDynamicLifecycleServices_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpDynamicsLCSExtensionEnv, "lcsserviceendpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_dynamics_lifecycle_services"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointDynamicLifecycleServicesResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization_endpoint", "https://login.microsoftonline.com/organization"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "lifecycle_services_api_endpoint", "https://lcsapi.lcs.dynamics.com"),
				),
			},
		},
	})
}

func TestAccServiceEndpointDynamicLifecycleServices_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpDynamicsLCSExtensionEnv, "lcsserviceendpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_dynamics_lifecycle_services"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointDynamicLifecycleServicesResourceComplete(projectName, serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization_endpoint", "https://login.microsoftonline.com/organization"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "lifecycle_services_api_endpoint", "https://lcsapi.lcs.dynamics.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointDynamicLifecycleServices_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpDynamicsLCSExtensionEnv, "lcsserviceendpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_dynamics_lifecycle_services"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointDynamicLifecycleServicesResourceBasic(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointDynamicLifecycleServicesResourceUpdate(projectName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization_endpoint", "https://login.microsoftonline.com/organization/update/"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "lifecycle_services_api_endpoint", "https://lcsapi.lcs.dynamics.com/update/"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "client_id", "00000000-0000-0000-0000-000000000002"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "usernameupdate"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointDynamicLifecycleServices_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpDynamicsLCSExtensionEnv, "lcsserviceendpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_dynamics_lifecycle_services"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointDynamicLifecycleServicesResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointDynamicLifecycleServicesResourceRequiresImport(projectName, serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointDynamicLifecycleServicesResourceBasic(projectName string, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_dynamics_lifecycle_services" "test" {
  project_id                      = betterado_project.test.id
  service_endpoint_name           = "%s"
  authorization_endpoint          = "https://login.microsoftonline.com/organization"
  lifecycle_services_api_endpoint = "https://lcsapi.lcs.dynamics.com"
  client_id                       = "00000000-0000-0000-0000-000000000000"
  username                        = "username"
  password                        = "password"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointDynamicLifecycleServicesResourceComplete(projectName string, serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_dynamics_lifecycle_services" "test" {
  project_id                      = betterado_project.test.id
  service_endpoint_name           = "%s"
  description                     = "%s"
  authorization_endpoint          = "https://login.microsoftonline.com/organization"
  lifecycle_services_api_endpoint = "https://lcsapi.lcs.dynamics.com"
  client_id                       = "00000000-0000-0000-0000-000000000000"
  username                        = "username"
  password                        = "password"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointDynamicLifecycleServicesResourceUpdate(projectName string, serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_dynamics_lifecycle_services" "test" {
  project_id                      = betterado_project.test.id
  service_endpoint_name           = "%s"
  description                     = "%s"
  authorization_endpoint          = "https://login.microsoftonline.com/organization/update/"
  lifecycle_services_api_endpoint = "https://lcsapi.lcs.dynamics.com/update/"
  client_id                       = "00000000-0000-0000-0000-000000000002"
  username                        = "usernameupdate"
  password                        = "passwordupdate"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointDynamicLifecycleServicesResourceRequiresImport(projectName string, serviceEndpointName string) string {
	template := hclSvcEndpointDynamicLifecycleServicesResourceBasic(projectName, serviceEndpointName)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_dynamics_lifecycle_services" "import" {
  project_id                      = betterado_serviceendpoint_dynamics_lifecycle_services.test.project_id
  service_endpoint_name           = betterado_serviceendpoint_dynamics_lifecycle_services.test.service_endpoint_name
  authorization_endpoint          = betterado_serviceendpoint_dynamics_lifecycle_services.test.authorization_endpoint
  lifecycle_services_api_endpoint = betterado_serviceendpoint_dynamics_lifecycle_services.test.lifecycle_services_api_endpoint
  client_id                       = betterado_serviceendpoint_dynamics_lifecycle_services.test.client_id
  username                        = betterado_serviceendpoint_dynamics_lifecycle_services.test.username
  password                        = betterado_serviceendpoint_dynamics_lifecycle_services.test.password
}
`, template)
}

// svcEpDynamicsLCSExtensionEnv names the variable an operator sets when the
// Dynamics Lifecycle Services marketplace extension (endpoint type
// lcsserviceendpoint) is installed in the organisation under test.
const svcEpDynamicsLCSExtensionEnv = "AZDO_TEST_DYNAMICS_LCS_EXTENSION"

// TestAccServiceEndpointDynamicLifecycleServices_importAndDataSource covers
// import and the betterado_serviceendpoint_dynamics_lifecycle_services data
// source in the shared fixture project: apply, idempotency, update, the data
// source by ID and by name, then import by project ID and by project name (the
// password is write-only).
func TestAccServiceEndpointDynamicLifecycleServices_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpDynamicsLCSExtensionEnv, "lcsserviceendpoint")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_dynamics_lifecycle_services"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointDynamicLifecycleServicesShared(name, "first", "00000000-0000-0000-0000-000000000001")
	updated := hclSvcEndpointDynamicLifecycleServicesShared(updatedName, "second", "00000000-0000-0000-0000-000000000002") +
		hclSvcEndpointDynamicLifecycleServicesDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "authorization_endpoint", "https://login.example.com/first"),
					resource.TestCheckResourceAttr(node, "lifecycle_services_api_endpoint", "https://first.lcsapi.example.com"),
					resource.TestCheckResourceAttr(node, "client_id", "00000000-0000-0000-0000-000000000001"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					captureSvcEpEvidence("acceptance-resource-dynamics-lifecycle-services", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "client_id", "00000000-0000-0000-0000-000000000002"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "authorization_endpoint", "https://login.example.com/second"),
					resource.TestCheckResourceAttr(dsByID, "lifecycle_services_api_endpoint", "https://second.lcsapi.example.com"),
					resource.TestCheckResourceAttr(dsByID, "client_id", "00000000-0000-0000-0000-000000000002"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "client_id", "00000000-0000-0000-0000-000000000002"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}

// hclSvcEndpointDynamicLifecycleServicesShared returns HCL for a Dynamics
// Lifecycle Services endpoint in the shared fixture project; prefix varies
// every value that can be updated.
func hclSvcEndpointDynamicLifecycleServicesShared(serviceEndpointName, prefix, clientID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_serviceendpoint_dynamics_lifecycle_services" "test" {
  project_id                      = data.betterado_project.test.id
  service_endpoint_name           = %[1]q
  description                     = "%[2]s description"
  authorization_endpoint          = "https://login.example.com/%[2]s"
  lifecycle_services_api_endpoint = "https://%[2]s.lcsapi.example.com"
  client_id                       = %[3]q
  username                        = "%[2]s-user"
  password                        = "not-a-real-password"
}
`, serviceEndpointName, prefix, clientID, SharedFixtureProjectName)
}

func hclSvcEndpointDynamicLifecycleServicesDataSources() string {
	return `
data "betterado_serviceendpoint_dynamics_lifecycle_services" "by_id" {
  project_id          = betterado_serviceendpoint_dynamics_lifecycle_services.test.project_id
  service_endpoint_id = betterado_serviceendpoint_dynamics_lifecycle_services.test.id
}

data "betterado_serviceendpoint_dynamics_lifecycle_services" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_dynamics_lifecycle_services.test.service_endpoint_name
}
`
}

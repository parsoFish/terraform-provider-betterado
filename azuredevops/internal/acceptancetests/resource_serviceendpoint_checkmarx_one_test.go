package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointCheckMarxOne_apiKey(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_one.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_one"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxOneServiceResourceApiKey(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxOne_apiKeyUpdate(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_one.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_one"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxOneServiceResourceApiKeyUpdate(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "api_key"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com/update"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxOne_clientIdSecret(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_one.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_one"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxOneServiceResourceClientIdSecret(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxOne_clientIdSecretUpdate(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_one.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_one"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxOneServiceResourceClientIdSecret(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
				),
			},
			{
				Config: hclSvcEndpointCheckMarxOneServiceResourceClientIdSecretUpdate(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "client_id", "clientidupdate"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization_url", "https://authurl.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "descriptionupdate"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxOne_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_one.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_one"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxOneServiceResourceApiKey(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointCheckMarxOneServiceResourceRequiresImport(projectName, serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointCheckMarxOneServiceResourceApiKey(projectName, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_one" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com"
  api_key               = "apikey"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointCheckMarxOneServiceResourceApiKeyUpdate(projectName, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_one" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com/update"
  api_key               = "apikeyupdate"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointCheckMarxOneServiceResourceClientIdSecret(projectName, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_one" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com"
  client_id             = "clientid"
  client_secret         = "secret"
  authorization_url     = "https://authurl.com"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointCheckMarxOneServiceResourceClientIdSecretUpdate(projectName, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_one" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com/update"
  client_id             = "clientidupdate"
  client_secret         = "secretupdate"
  authorization_url     = "https://authurl.com/update"
  description           = "descriptionupdate"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointCheckMarxOneServiceResourceRequiresImport(projectName, serviceEndpointName string) string {
	template := hclSvcEndpointCheckMarxOneServiceResourceApiKey(projectName, serviceEndpointName)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_checkmarx_one" "import" {
  project_id            = betterado_serviceendpoint_checkmarx_one.test.project_id
  service_endpoint_name = betterado_serviceendpoint_checkmarx_one.test.service_endpoint_name
  description           = betterado_serviceendpoint_checkmarx_one.test.description
  server_url            = betterado_serviceendpoint_checkmarx_one.test.server_url
  api_key               = betterado_serviceendpoint_checkmarx_one.test.api_key
}
`, template)
}

// svcEpCheckMarxOneExtensionEnv names the variable an operator sets when the Checkmarx One
// marketplace extension (endpoint type CheckmarxASTService) is installed in the
// organisation under test.
const svcEpCheckMarxOneExtensionEnv = "AZDO_TEST_CHECKMARX_ONE_EXTENSION"

// TestAccServiceEndpointCheckMarxOne_importAndDataSource covers import and the
// betterado_serviceendpoint_checkmarx_one data source in the shared fixture
// project, for a connection that authenticates with OAuth client credentials:
// apply, idempotency, update, the data source by ID and by name, then import
// by project ID and by project name (the client secret is write-only).
func TestAccServiceEndpointCheckMarxOne_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_checkmarx_one"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointCheckMarxOneShared(name, "first")
	updated := hclSvcEndpointCheckMarxOneShared(updatedName, "second") + hclSvcEndpointCheckMarxOneDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "server_url", "https://first.server.example.com"),
					resource.TestCheckResourceAttr(node, "client_id", "first-client"),
					resource.TestCheckResourceAttr(node, "authorization_url", "https://first.auth.example.com"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence("acceptance-resource-checkmarx-one", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "server_url", "https://second.server.example.com"),
					resource.TestCheckResourceAttr(node, "client_id", "second-client"),
					resource.TestCheckResourceAttr(node, "authorization_url", "https://second.auth.example.com"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://second.server.example.com"),
					resource.TestCheckResourceAttr(dsByID, "client_id", "second-client"),
					resource.TestCheckResourceAttr(dsByID, "authorization_url", "https://second.auth.example.com"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "client_id", "second-client"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"client_secret"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"client_secret"},
			},
		},
	})
}

// TestAccServiceEndpointCheckMarxOne_importApiKey imports a connection that
// authenticates with an API key (the key is write-only).
func TestAccServiceEndpointCheckMarxOne_importApiKey(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxOneExtensionEnv, "CheckmarxASTService")

	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_checkmarx_one"
	node := resourceType + ".test"
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_checkmarx_one" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  server_url            = "https://apikey.server.example.com"
  api_key               = "not-a-real-key"
}
`, name, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"api_key"},
			},
		},
	})
}

// hclSvcEndpointCheckMarxOneShared returns HCL for a Checkmarx One endpoint
// (OAuth client credentials) in the shared fixture project; prefix varies every
// value that can be updated.
func hclSvcEndpointCheckMarxOneShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_checkmarx_one" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  server_url            = "https://%[2]s.server.example.com"
  client_id             = "%[2]s-client"
  client_secret         = "not-a-real-secret"
  authorization_url     = "https://%[2]s.auth.example.com"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointCheckMarxOneDataSources() string {
	return `
data "betterado_serviceendpoint_checkmarx_one" "by_id" {
  project_id          = betterado_serviceendpoint_checkmarx_one.test.project_id
  service_endpoint_id = betterado_serviceendpoint_checkmarx_one.test.id
}

data "betterado_serviceendpoint_checkmarx_one" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_checkmarx_one.test.service_endpoint_name
}
`
}

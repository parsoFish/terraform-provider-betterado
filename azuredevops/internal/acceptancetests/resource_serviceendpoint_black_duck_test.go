package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointBlackDuck(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpBlackDuckExtensionEnv, "blackducksca")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_black_duck"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionBlackDuck(projectName, serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "api_token", "dummytoken"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"api_token"},
			},
		},
	})
}

func TestAccServiceEndpointBlackDuck_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpBlackDuckExtensionEnv, "blackducksca")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_black_duck"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionBlackDuck(projectName, serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "api_token", "dummytoken"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"api_token"},
			},
			{
				Config: hclServiceConnectionBlackDuckUpdate(projectName, serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "api_token", "dummytoken2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://ado.test"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfSvcEpNode),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"api_token"},
			},
		},
	})
}

func TestAccServiceEndpointBlackDuck_requireImportError(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpBlackDuckExtensionEnv, "blackducksca")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_black_duck"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclServiceConnectionBlackDuck(projectName, serviceEndpointName, "https://ado.test"),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclServiceConnectionBlackDuckRequireImport(projectName, serviceEndpointName, "https://ado.test"),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclServiceConnectionBlackDuck(projectName, seName, url string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_black_duck" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "%s"
  api_token             = "dummytoken"
}`, projectName, seName, url)
}

func hclServiceConnectionBlackDuckUpdate(projectName, seName, url string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_black_duck" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "%s"
  api_token             = "dummytoken2"
}`, projectName, seName, url)
}

func hclServiceConnectionBlackDuckRequireImport(projectName, seName, url string) string {
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_black_duck" "import" {
  project_id            = betterado_serviceendpoint_black_duck.test.project_id
  service_endpoint_name = betterado_serviceendpoint_black_duck.test.service_endpoint_name
  server_url            = betterado_serviceendpoint_black_duck.test.server_url
  api_token             = betterado_serviceendpoint_black_duck.test.api_token
}`, hclServiceConnectionBlackDuck(projectName, seName, url))
}

// svcEpBlackDuckExtensionEnv names the variable an operator sets when the Black Duck
// marketplace extension (endpoint type blackducksca) is installed in the
// organisation under test.
const svcEpBlackDuckExtensionEnv = "AZDO_TEST_BLACK_DUCK_EXTENSION"

// TestAccServiceEndpointBlackDuck_importAndDataSource covers import and the
// betterado_serviceendpoint_black_duck data source in the shared fixture
// project: apply, idempotency, update, the data source by ID and by name, then
// import by project ID and by project name (the API token is write-only).
func TestAccServiceEndpointBlackDuck_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpBlackDuckExtensionEnv, "blackducksca")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_black_duck"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointBlackDuckShared(name, "first")
	updated := hclSvcEndpointBlackDuckShared(updatedName, "second") + hclSvcEndpointBlackDuckDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "server_url", "https://first.blackduck.example.com"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					captureSvcEpEvidence("acceptance-resource-black-duck", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "server_url", "https://second.blackduck.example.com"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://second.blackduck.example.com"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "server_url", "https://second.blackduck.example.com"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"api_token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"api_token"},
			},
		},
	})
}

// hclSvcEndpointBlackDuckShared returns HCL for a Black Duck endpoint in the
// shared fixture project; prefix varies every value that can be updated.
func hclSvcEndpointBlackDuckShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_black_duck" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  server_url            = "https://%[2]s.blackduck.example.com"
  api_token             = "not-a-real-token"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointBlackDuckDataSources() string {
	return `
data "betterado_serviceendpoint_black_duck" "by_id" {
  project_id          = betterado_serviceendpoint_black_duck.test.project_id
  service_endpoint_id = betterado_serviceendpoint_black_duck.test.id
}

data "betterado_serviceendpoint_black_duck" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_black_duck.test.service_endpoint_name
}
`
}

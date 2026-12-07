package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointCheckMarxSAST_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSASTExtensionEnv, "Checkmarx-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sast.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sast"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSASTResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxSAST_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSASTExtensionEnv, "Checkmarx-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	description := "Managed by Terraform"

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sast.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sast"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSASTResourceComplete(projectName, serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "team"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "team", "team"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxSAST_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSASTExtensionEnv, "Checkmarx-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName() + "update"

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sast.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sast"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSASTResourceBasic(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointCheckMarxSASTResourceUpdate(projectName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "team", "teamupdate"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "preset", "presetupdate"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxSAST_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSASTExtensionEnv, "Checkmarx-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sast.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sast"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSASTResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointCheckMarxSASTResourceRequiresImport(projectName, serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointCheckMarxSASTResourceBasic(projectName, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_sast" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com"
  username              = "username"
  password              = "password"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointCheckMarxSASTResourceComplete(projectName, serviceEndpointName, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_sast" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com"
  username              = "username"
  password              = "password"
  preset                = "preset"
  team                  = "team"
  description           = "%s"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointCheckMarxSASTResourceUpdate(projectName, serviceEndpointName, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_sast" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  server_url            = "https://server.com/update"
  username              = "usernameupdate"
  password              = "passwordupdate"
  team                  = "teamupdate"
  preset                = "presetupdate"
  description           = "%s"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointCheckMarxSASTResourceRequiresImport(projectName, serviceEndpointName string) string {
	template := hclSvcEndpointCheckMarxSASTResourceBasic(projectName, serviceEndpointName)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_checkmarx_sast" "import" {
  project_id            = betterado_serviceendpoint_checkmarx_sast.test.project_id
  service_endpoint_name = betterado_serviceendpoint_checkmarx_sast.test.service_endpoint_name
  description           = betterado_serviceendpoint_checkmarx_sast.test.description
  server_url            = betterado_serviceendpoint_checkmarx_sast.test.server_url
  username              = betterado_serviceendpoint_checkmarx_sast.test.username
  password              = betterado_serviceendpoint_checkmarx_sast.test.password
}
`, template)
}

// svcEpCheckMarxSASTExtensionEnv names the variable an operator sets when the Checkmarx SAST
// marketplace extension (endpoint type Checkmarx-Endpoint) is installed in the
// organisation under test.
const svcEpCheckMarxSASTExtensionEnv = "AZDO_TEST_CHECKMARX_SAST_EXTENSION"

// TestAccServiceEndpointCheckMarxSAST_importAndDataSource covers import and the
// betterado_serviceendpoint_checkmarx_sast data source in the shared fixture
// project: apply, idempotency, update, the data source by ID and by name, then
// import by project ID and by project name (the password is write-only).
func TestAccServiceEndpointCheckMarxSAST_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSASTExtensionEnv, "Checkmarx-Endpoint")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_checkmarx_sast"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointCheckMarxSASTShared(name, "first")
	updated := hclSvcEndpointCheckMarxSASTShared(updatedName, "second") + hclSvcEndpointCheckMarxSASTDataSources()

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
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "team", "first-team"),
					resource.TestCheckResourceAttr(node, "preset", "first-preset"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					captureSvcEpEvidence("acceptance-resource-checkmarx-sast", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "server_url", "https://second.server.example.com"),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "team", "second-team"),
					resource.TestCheckResourceAttr(node, "preset", "second-preset"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://second.server.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "team", "second-team"),
					resource.TestCheckResourceAttr(dsByID, "preset", "second-preset"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "team", "second-team"),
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

// hclSvcEndpointCheckMarxSASTShared returns HCL for a Checkmarx SAST endpoint
// in the shared fixture project; prefix varies every value that can be updated.
func hclSvcEndpointCheckMarxSASTShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_checkmarx_sast" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  server_url            = "https://%[2]s.server.example.com"
  username              = "%[2]s-user"
  password              = "not-a-real-password"
  team                  = "%[2]s-team"
  preset                = "%[2]s-preset"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointCheckMarxSASTDataSources() string {
	return `
data "betterado_serviceendpoint_checkmarx_sast" "by_id" {
  project_id          = betterado_serviceendpoint_checkmarx_sast.test.project_id
  service_endpoint_id = betterado_serviceendpoint_checkmarx_sast.test.id
}

data "betterado_serviceendpoint_checkmarx_sast" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_checkmarx_sast.test.service_endpoint_name
}
`
}

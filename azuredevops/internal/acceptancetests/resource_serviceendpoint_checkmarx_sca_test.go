package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointCheckMarxSCA_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSCAExtensionEnv, "SCA-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sca.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sca"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSCAResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "access_control_url", "https://accesscontrol.com"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxSCA_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSCAExtensionEnv, "SCA-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	description := "Managed by Terraform"

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sca.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sca"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSCAResourceComplete(projectName, serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "team"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "team", "team"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "access_control_url", "https://accesscontrol.com"),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxSCA_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSCAExtensionEnv, "SCA-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName() + "update"

	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sca.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sca"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSCAResourceBasic(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointCheckMarxSCAResourceUpdate(projectName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://server.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "access_control_url", "https://accesscontrol.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "web_app_url", "https://webapp.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "team", "teamupdate"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointCheckMarxSCA_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSCAExtensionEnv, "SCA-Endpoint")
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := "betterado_serviceendpoint_checkmarx_sca.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed("betterado_serviceendpoint_checkmarx_sca"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointCheckMarxSCAResourceBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointCheckMarxSCAResourceRequiresImport(projectName, serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointCheckMarxSCAResourceBasic(projectName, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_sca" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  access_control_url    = "https://accesscontrol.com"
  server_url            = "https://server.com"
  web_app_url           = "https://webapp.com"
  account               = "account"
  username              = "username"
  password              = "password"
}`, projectName, serviceEndpointName)
}

func hclSvcEndpointCheckMarxSCAResourceComplete(projectName, serviceEndpointName, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_sca" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  access_control_url    = "https://accesscontrol.com"
  server_url            = "https://server.com"
  web_app_url           = "https://webapp.com"
  account               = "account"
  username              = "username"
  password              = "password"
  team                  = "team"
  description           = "%s"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointCheckMarxSCAResourceUpdate(projectName, serviceEndpointName, description string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_serviceendpoint_checkmarx_sca" "test" {
  project_id            = betterado_project.test.id
  service_endpoint_name = "%s"
  access_control_url    = "https://accesscontrol.com/update"
  server_url            = "https://server.com/update"
  web_app_url           = "https://webapp.com/update"
  account               = "accountupdate"
  username              = "usernameupdate"
  password              = "passwordupdate"
  team                  = "teamupdate"
  description           = "%s"
}`, projectName, serviceEndpointName, description)
}

func hclSvcEndpointCheckMarxSCAResourceRequiresImport(projectName, serviceEndpointName string) string {
	template := hclSvcEndpointCheckMarxSCAResourceBasic(projectName, serviceEndpointName)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_checkmarx_sca" "import" {
  project_id            = betterado_serviceendpoint_checkmarx_sca.test.project_id
  service_endpoint_name = betterado_serviceendpoint_checkmarx_sca.test.service_endpoint_name
  description           = betterado_serviceendpoint_checkmarx_sca.test.description
  access_control_url    = betterado_serviceendpoint_checkmarx_sca.test.access_control_url
  server_url            = betterado_serviceendpoint_checkmarx_sca.test.server_url
  web_app_url           = betterado_serviceendpoint_checkmarx_sca.test.web_app_url
  account               = betterado_serviceendpoint_checkmarx_sca.test.account
  username              = betterado_serviceendpoint_checkmarx_sca.test.username
  password              = betterado_serviceendpoint_checkmarx_sca.test.password
}
`, template)
}

// svcEpCheckMarxSCAExtensionEnv names the variable an operator sets when the
// Checkmarx SCA marketplace extension (endpoint type SCA-Endpoint) is
// installed in the organisation under test.
const svcEpCheckMarxSCAExtensionEnv = "AZDO_TEST_CHECKMARX_SCA_EXTENSION"

// TestAccServiceEndpointCheckMarxSCA_importAndDataSource covers import and the
// betterado_serviceendpoint_checkmarx_sca data source in the shared fixture
// project: apply, idempotency, update, the data source by ID and by name, then
// import by project ID and by project name (the password is write-only).
func TestAccServiceEndpointCheckMarxSCA_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpCheckMarxSCAExtensionEnv, "SCA-Endpoint")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_checkmarx_sca"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointCheckMarxSCAShared(name, "first")
	updated := hclSvcEndpointCheckMarxSCAShared(updatedName, "second") + hclSvcEndpointCheckMarxSCADataSources()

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
					resource.TestCheckResourceAttr(node, "access_control_url", "https://first.accesscontrol.example.com"),
					resource.TestCheckResourceAttr(node, "web_app_url", "https://first.webapp.example.com"),
					resource.TestCheckResourceAttr(node, "account", "first-account"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "team", "first-team"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					captureSvcEpEvidence("acceptance-resource-checkmarx-sca", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "server_url", "https://second.server.example.com"),
					resource.TestCheckResourceAttr(node, "team", "second-team"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://second.server.example.com"),
					resource.TestCheckResourceAttr(dsByID, "access_control_url", "https://second.accesscontrol.example.com"),
					resource.TestCheckResourceAttr(dsByID, "web_app_url", "https://second.webapp.example.com"),
					resource.TestCheckResourceAttr(dsByID, "account", "second-account"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "team", "second-team"),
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

// hclSvcEndpointCheckMarxSCAShared returns HCL for a Checkmarx SCA endpoint in
// the shared fixture project; prefix varies every value that can be updated.
func hclSvcEndpointCheckMarxSCAShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_checkmarx_sca" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  server_url            = "https://%[2]s.server.example.com"
  access_control_url    = "https://%[2]s.accesscontrol.example.com"
  web_app_url           = "https://%[2]s.webapp.example.com"
  account               = "%[2]s-account"
  username              = "%[2]s-user"
  password              = "not-a-real-password"
  team                  = "%[2]s-team"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointCheckMarxSCADataSources() string {
	return `
data "betterado_serviceendpoint_checkmarx_sca" "by_id" {
  project_id          = betterado_serviceendpoint_checkmarx_sca.test.project_id
  service_endpoint_id = betterado_serviceendpoint_checkmarx_sca.test.id
}

data "betterado_serviceendpoint_checkmarx_sca" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_checkmarx_sca.test.service_endpoint_name
}
`
}

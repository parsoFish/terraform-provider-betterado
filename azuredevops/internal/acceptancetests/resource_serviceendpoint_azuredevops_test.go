//go:build (all || resource_serviceendpoint_azuredevops) && !exclude_resource_serviceendpoint_azuredevops

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointAzureDevOps_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpAzureDevOpsExtensionEnv, "AZDOAPI")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_azuredevops"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAzureDevOpsResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointAzureDevOps_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpAzureDevOpsExtensionEnv, "AZDOAPI")
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_azuredevops"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAzureDevOpsResourceComplete(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "org_url", "https://dev.azure.com/myorganization"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "release_api_url", "https://vsrm.dev.azure.com/myorganization"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointAzureDevOps_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpAzureDevOpsExtensionEnv, "AZDOAPI")
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	orgUrl := "https://dev.azure.com/testorganization"
	releaseApiUrl := "https://vsrm.dev.azure.com/testorganization"

	resourceType := "betterado_serviceendpoint_azuredevops"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAzureDevOpsResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointAzureDevOpsResourceUpdate(serviceEndpointNameSecond, orgUrl, releaseApiUrl, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "org_url", orgUrl),
					resource.TestCheckResourceAttr(tfSvcEpNode, "release_api_url", releaseApiUrl),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointAzureDevOps_RequiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpAzureDevOpsExtensionEnv, "AZDOAPI")
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_azuredevops"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointAzureDevOpsResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointAzureDevOpsResourceRequiresImport(serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointAzureDevOpsResourceBasic(serviceEndpointName string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_azuredevops" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  org_url               = "https://dev.azure.com/myorganization"
  release_api_url       = "https://vsrm.dev.azure.com/myorganization"
  personal_access_token = "0000000000000000000000000000000000000000000000000000"
}`, serviceEndpointName)

	projectResource := hclSvcEndpoint23SharedProject()
	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclSvcEndpointAzureDevOpsResourceComplete(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_azuredevops" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  description           = "%s"
  org_url               = "https://dev.azure.com/myorganization"
  release_api_url       = "https://vsrm.dev.azure.com/myorganization"
  personal_access_token = "0000000000000000000000000000000000000000000000000000"
}`, serviceEndpointName, description)

	projectResource := hclSvcEndpoint23SharedProject()
	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclSvcEndpointAzureDevOpsResourceUpdate(serviceEndpointName string, orgUrl string, releaseApiUrl string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_azuredevops" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = "%s"
  description           = "%s"
  org_url               = "%s"
  release_api_url       = "%s"
  personal_access_token = "0000000000000000000000000000000000000000000000000000"
}`, serviceEndpointName, description, orgUrl, releaseApiUrl)

	projectResource := hclSvcEndpoint23SharedProject()
	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclSvcEndpointAzureDevOpsResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointAzureDevOpsResourceBasic(serviceEndpointName)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_azuredevops" "import" {
  project_id            = betterado_serviceendpoint_azuredevops.test.project_id
  service_endpoint_name = betterado_serviceendpoint_azuredevops.test.service_endpoint_name
  description           = betterado_serviceendpoint_azuredevops.test.description
  org_url               = betterado_serviceendpoint_azuredevops.test.org_url
  release_api_url       = betterado_serviceendpoint_azuredevops.test.release_api_url
  personal_access_token = betterado_serviceendpoint_azuredevops.test.personal_access_token
}
`, template)
}

// svcEpAzureDevOpsExtensionEnv names the variable an operator sets when the
// organisation under test serves the AZDOAPI endpoint type.
const svcEpAzureDevOpsExtensionEnv = "AZDO_TEST_AZDOAPI_ENDPOINT_TYPE"

// TestAccServiceEndpointAzureDevOps_importAndDataSource covers import and the
// betterado_serviceendpoint_azuredevops data source in the shared fixture
// project: apply, idempotency, update, the data source by ID and by name, then
// import by project ID and by project name (the token is write-only).
func TestAccServiceEndpointAzureDevOps_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpAzureDevOpsExtensionEnv, "AZDOAPI")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_azuredevops"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointAzureDevOpsShared(name, "first")
	updated := hclSvcEndpointAzureDevOpsShared(updatedName, "second") + hclSvcEndpointAzureDevOpsDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "org_url", "https://dev.azure.com/first"),
					resource.TestCheckResourceAttr(node, "release_api_url", "https://vsrm.dev.azure.com/first"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					captureSvcEpEvidence("acceptance-resource-azuredevops", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "org_url", "https://dev.azure.com/second"),
					resource.TestCheckResourceAttr(node, "release_api_url", "https://vsrm.dev.azure.com/second"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "org_url", "https://dev.azure.com/second"),
					resource.TestCheckResourceAttr(dsByID, "release_api_url", "https://vsrm.dev.azure.com/second"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "org_url", "https://dev.azure.com/second"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"personal_access_token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"personal_access_token"},
			},
		},
	})
}

// hclSvcEndpointAzureDevOpsShared returns HCL for an Azure DevOps endpoint in the
// shared fixture project; prefix varies every value that can be updated.
func hclSvcEndpointAzureDevOpsShared(serviceEndpointName, prefix string) string {
	return hclSvcEndpoint23SharedProject() + fmt.Sprintf(`

resource "betterado_serviceendpoint_azuredevops" "test" {
  project_id            = data.betterado_project.project.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  org_url               = "https://dev.azure.com/%[2]s"
  release_api_url       = "https://vsrm.dev.azure.com/%[2]s"
  personal_access_token = "not-a-real-token-%[2]s"
}
`, serviceEndpointName, prefix)
}

func hclSvcEndpointAzureDevOpsDataSources() string {
	return `
data "betterado_serviceendpoint_azuredevops" "by_id" {
  project_id          = betterado_serviceendpoint_azuredevops.test.project_id
  service_endpoint_id = betterado_serviceendpoint_azuredevops.test.id
}

data "betterado_serviceendpoint_azuredevops" "by_name" {
  project_id            = data.betterado_project.project.name
  service_endpoint_name = betterado_serviceendpoint_azuredevops.test.service_endpoint_name
}
`
}

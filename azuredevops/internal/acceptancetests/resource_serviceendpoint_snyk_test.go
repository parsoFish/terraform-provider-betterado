//go:build (all || resource_serviceendpoint_snyk) && !exclude_resource_serviceendpoint_snyk

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The Snyk connection type (SnykAuth) is contributed by a marketplace extension
// that the live organisation does not have; installing one is an
// organisation-level change the tests never make. The tests run only where the
// operator confirms the extension is installed.
const (
	svcEpSnykExtensionEnv        = "AZDO_TEST_SNYK_EXTENSION"
	svcEpSnykEvidenceLabel       = "acceptance-resource-serviceendpoint-snyk"
	svcEpSnykEndpointType        = "SnykAuth"
	svcEpSnykDefaultDescription  = "Managed by Terraform"
	svcEpSnykFirstServerURL      = "https://snyk.io/"
	svcEpSnykSecondServerURL     = "https://snyk.io/update/"
	svcEpSnykFirstToken          = "00000000-0000-0000-0000-000000000001"
	svcEpSnykSecondToken         = "00000000-0000-0000-0000-000000000002"
	svcEpSnykResourceTypeName    = "betterado_serviceendpoint_snyk"
	svcEpSnykResourceNodeAddress = svcEpSnykResourceTypeName + ".test"
)

// svcEpSnykTokenIgnore lists what the service never returns: the API token is write-only.
var svcEpSnykTokenIgnore = []string{"api_token"}

func TestAccServiceEndpointSnyk_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSnykExtensionEnv, svcEpSnykEndpointType)
	serviceEndpointName := testutils.GenerateResourceName()

	tfSvcEpNode := svcEpSnykResourceNodeAddress
	config := hclSvcEndpointSnykResourceBasic(serviceEndpointName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSnykResourceTypeName),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", svcEpSnykFirstServerURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", svcEpSnykDefaultDescription),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization.scheme", "Token"),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSnykEndpointType, svcEpSnykFirstServerURL, serviceEndpointName, svcEpSnykDefaultDescription),
					captureSvcEpEvidence(svcEpSnykEvidenceLabel, tfSvcEpNode),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportID(tfSvcEpNode),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: svcEpSnykTokenIgnore,
			},
		},
	})
}

func TestAccServiceEndpointSnyk_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSnykExtensionEnv, svcEpSnykEndpointType)
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	tfSvcEpNode := svcEpSnykResourceNodeAddress
	config := hclSvcEndpointSnykResourceComplete(serviceEndpointName, description)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSnykResourceTypeName),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", svcEpSnykFirstServerURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSnykEndpointType, svcEpSnykFirstServerURL, serviceEndpointName, description),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Import by project name instead of project ID: state keeps the ID.
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(tfSvcEpNode),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: svcEpSnykTokenIgnore,
			},
		},
	})
}

func TestAccServiceEndpointSnyk_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSnykExtensionEnv, svcEpSnykEndpointType)
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	tfSvcEpNode := svcEpSnykResourceNodeAddress
	updated := hclSvcEndpointSnykResourceUpdate(serviceEndpointNameSecond, description)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSnykResourceTypeName),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSnykResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSnykEndpointType, svcEpSnykFirstServerURL, serviceEndpointNameFirst, svcEpSnykDefaultDescription),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", svcEpSnykSecondServerURL),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "api_token", svcEpSnykSecondToken),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSnykEndpointType, svcEpSnykSecondServerURL, serviceEndpointNameSecond, description),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceEndpointSnyk_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSnykExtensionEnv, svcEpSnykEndpointType)
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSnykResourceNodeAddress

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSnykResourceTypeName),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSnykResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSnykEndpointType, svcEpSnykFirstServerURL, serviceEndpointName, svcEpSnykDefaultDescription),
				),
			},
			{
				Config:      hclSvcEndpointSnykResourceRequiresImport(serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

// hclSvcEndpointSnykResource builds a Snyk connection in the shared fixture
// project. An empty description is omitted so the default applies.
func hclSvcEndpointSnykResource(serviceEndpointName, description, serverURL, apiToken string) string {
	if description == "" {
		return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_snyk" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  server_url            = %[3]q
  api_token             = %[4]q
}
`, SharedFixtureProjectName, serviceEndpointName, serverURL, apiToken)
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_snyk" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  description           = %[5]q
  server_url            = %[3]q
  api_token             = %[4]q
}
`, SharedFixtureProjectName, serviceEndpointName, serverURL, apiToken, description)
}

func hclSvcEndpointSnykResourceBasic(serviceEndpointName string) string {
	return hclSvcEndpointSnykResource(serviceEndpointName, "", svcEpSnykFirstServerURL, svcEpSnykFirstToken)
}

func hclSvcEndpointSnykResourceComplete(serviceEndpointName, description string) string {
	return hclSvcEndpointSnykResource(serviceEndpointName, description, svcEpSnykFirstServerURL, svcEpSnykFirstToken)
}

func hclSvcEndpointSnykResourceUpdate(serviceEndpointName, description string) string {
	return hclSvcEndpointSnykResource(serviceEndpointName, description, svcEpSnykSecondServerURL, svcEpSnykSecondToken)
}

func hclSvcEndpointSnykResourceRequiresImport(serviceEndpointName string) string {
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_snyk" "import" {
  project_id            = betterado_serviceendpoint_snyk.test.project_id
  service_endpoint_name = betterado_serviceendpoint_snyk.test.service_endpoint_name
  description           = betterado_serviceendpoint_snyk.test.description
  server_url            = betterado_serviceendpoint_snyk.test.server_url
  api_token             = %q
}
`, hclSvcEndpointSnykResourceBasic(serviceEndpointName), svcEpSnykSecondToken)
}

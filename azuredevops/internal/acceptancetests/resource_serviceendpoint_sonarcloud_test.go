//go:build (all || resource_serviceendpoint_sonarcloud) && !exclude_resource_serviceendpoint_sonarcloud

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The SonarCloud connection type is contributed by a marketplace extension that
// the live organisation does not have; installing one is an organisation-level
// change the tests never make. The tests run only where the operator confirms
// the extension is installed.
const (
	svcEpSonarCloudExtensionEnv       = "AZDO_TEST_SONARCLOUD_EXTENSION"
	svcEpSonarCloudEvidenceLabel      = "acceptance-resource-serviceendpoint-sonarcloud"
	svcEpSonarCloudEndpointType       = "sonarcloud"
	svcEpSonarCloudURL                = "https://sonarcloud.io"
	svcEpSonarCloudDefaultDescription = "Managed by Terraform"
)

// svcEpSonarCloudTokenIgnore lists what the service never returns: the token is write-only.
var svcEpSonarCloudTokenIgnore = []string{"token"}

func TestAccServiceEndpointSonarCloud_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarCloudExtensionEnv, svcEpSonarCloudEndpointType)
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_sonarcloud"
	tfSvcEpNode := resourceType + ".test"
	config := hclSvcEndpointSonarCloudResourceBasic(serviceEndpointName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", svcEpSonarCloudDefaultDescription),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token", "redacted"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization.scheme", "Token"),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSonarCloudEndpointType, svcEpSonarCloudURL, serviceEndpointName, svcEpSonarCloudDefaultDescription),
					captureSvcEpEvidence(svcEpSonarCloudEvidenceLabel, tfSvcEpNode),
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
				ImportStateVerifyIgnore: svcEpSonarCloudTokenIgnore,
			},
		},
	})
}

func TestAccServiceEndpointSonarCloud_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarCloudExtensionEnv, svcEpSonarCloudEndpointType)
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_sonarcloud"
	tfSvcEpNode := resourceType + ".test"
	config := hclSvcEndpointSonarCloudResourceComplete(serviceEndpointName, description)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token", "redacted"),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSonarCloudEndpointType, svcEpSonarCloudURL, serviceEndpointName, description),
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
				ImportStateVerifyIgnore: svcEpSonarCloudTokenIgnore,
			},
		},
	})
}

func TestAccServiceEndpointSonarCloud_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarCloudExtensionEnv, svcEpSonarCloudEndpointType)
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_sonarcloud"
	tfSvcEpNode := resourceType + ".test"
	updated := hclSvcEndpointSonarCloudResourceUpdate(serviceEndpointNameSecond, description)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSonarCloudResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSonarCloudEndpointType, svcEpSonarCloudURL, serviceEndpointNameFirst, svcEpSonarCloudDefaultDescription),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token", "redacted2"),
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSonarCloudEndpointType, svcEpSonarCloudURL, serviceEndpointNameSecond, description),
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

func TestAccServiceEndpointSonarCloud_RequiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarCloudExtensionEnv, svcEpSonarCloudEndpointType)
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_sonarcloud"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSonarCloudResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					checkSvcEpSnykSonarCloudReadBack(tfSvcEpNode, svcEpSonarCloudEndpointType, svcEpSonarCloudURL, serviceEndpointName, svcEpSonarCloudDefaultDescription),
				),
			},
			{
				Config:      hclSvcEndpointSonarCloudResourceRequiresImport(serviceEndpointName),
				ExpectError: testutils.RequiresImportError(serviceEndpointName),
			},
		},
	})
}

// hclSvcEndpointSonarCloudResource builds a SonarCloud connection in the shared
// fixture project. An empty description is omitted so the default applies.
func hclSvcEndpointSonarCloudResource(serviceEndpointName, description, token string) string {
	if description == "" {
		return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_sonarcloud" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  token                 = %[3]q
}
`, SharedFixtureProjectName, serviceEndpointName, token)
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_sonarcloud" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  description           = %[4]q
  token                 = %[3]q
}
`, SharedFixtureProjectName, serviceEndpointName, token, description)
}

func hclSvcEndpointSonarCloudResourceBasic(serviceEndpointName string) string {
	return hclSvcEndpointSonarCloudResource(serviceEndpointName, "", "redacted")
}

func hclSvcEndpointSonarCloudResourceComplete(serviceEndpointName, description string) string {
	return hclSvcEndpointSonarCloudResource(serviceEndpointName, description, "redacted")
}

func hclSvcEndpointSonarCloudResourceUpdate(serviceEndpointName, description string) string {
	return hclSvcEndpointSonarCloudResource(serviceEndpointName, description, "redacted2")
}

func hclSvcEndpointSonarCloudResourceRequiresImport(serviceEndpointName string) string {
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_sonarcloud" "import" {
  project_id            = betterado_serviceendpoint_sonarcloud.test.project_id
  service_endpoint_name = betterado_serviceendpoint_sonarcloud.test.service_endpoint_name
  description           = betterado_serviceendpoint_sonarcloud.test.description
  token                 = "redacted"
}
`, hclSvcEndpointSonarCloudResourceBasic(serviceEndpointName))
}

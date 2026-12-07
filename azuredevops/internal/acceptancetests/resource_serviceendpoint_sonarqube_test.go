//go:build (all || resource_serviceendpoint_sonarqube) && !exclude_resource_serviceendpoint_sonarqube

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpSonarQubeResourceType  = "betterado_serviceendpoint_sonarqube"
	svcEpSonarQubeEvidenceLabel = "acceptance-resource-serviceendpoint-sonarqube"
	// The sonarqube endpoint type is contributed by a marketplace extension
	// that is absent from the live organisation; installing one is an
	// organisation-level change the tests never make.
	svcEpSonarQubeExtensionEnv = "AZDO_TEST_SONARQUBE_EXTENSION"
)

// svcEpSonarQubeAlreadyExists matches the service's refusal of a second
// endpoint with an existing name in the project.
var svcEpSonarQubeAlreadyExists = regexp.MustCompile(`already exists`)

// The tests below use the shared fixture project (SharedFixtureProjectName):
// the organisation is at its project cap, so a test that creates a project
// fails before it reaches the endpoint.

func TestAccServiceEndpointSonarQube_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarQubeExtensionEnv, "sonarqube")
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSonarQubeResourceType + ".test"
	config := hclSvcEndpointSonarQubeResourceBasic(serviceEndpointName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSonarQubeResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence(svcEpSonarQubeEvidenceLabel, tfSvcEpNode),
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

func TestAccServiceEndpointSonarQube_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarQubeExtensionEnv, "sonarqube")
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSonarQubeResourceType + ".test"
	config := hclSvcEndpointSonarQubeResourceComplete(serviceEndpointName, description)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSonarQubeResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token", "redacted"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					captureSvcEpEvidence(svcEpSonarQubeEvidenceLabel, tfSvcEpNode),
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

func TestAccServiceEndpointSonarQube_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarQubeExtensionEnv, "sonarqube")
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSonarQubeResourceType + ".test"
	updated := hclSvcEndpointSonarQubeResourceUpdate(serviceEndpointNameSecond, description)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSonarQubeResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSonarQubeResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token", "redacted2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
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

// TestAccServiceEndpointSonarQube_importAndDataSource covers import and the
// betterado_serviceendpoint_sonarqube data source: apply with non-default
// values, idempotency, the data source by ID and by name, then import by
// project ID and by project name (the token is write-only, so it is ignored
// when comparing the imported state).
func TestAccServiceEndpointSonarQube_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarQubeExtensionEnv, "sonarqube")
	name := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	node := svcEpSonarQubeResourceType + ".test"
	dsByID := "data." + svcEpSonarQubeResourceType + ".by_id"
	dsByName := "data." + svcEpSonarQubeResourceType + ".by_name"

	config := hclSvcEndpointSonarQubeResourceComplete(name, description) + hclSvcEndpointSonarQubeDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSonarQubeResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "url", "https://url.com/"),
					resource.TestCheckResourceAttr(dsByID, "description", description),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://url.com/"),
					resource.TestCheckResourceAttr(dsByName, "description", description),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"token"},
			},
		},
	})
}

func TestAccServiceEndpointSonarQube_RequiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpSonarQubeExtensionEnv, "sonarqube")
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSonarQubeResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSonarQubeResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSonarQubeResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointSonarQubeResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEpSonarQubeAlreadyExists,
			},
		},
	})
}

func hclSvcEndpointSonarQubeResourceBasic(serviceEndpointName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_sonarqube" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  token                 = "redacted"
  url                   = "http://url.com/"
}
`, serviceEndpointName, SharedFixtureProjectName)
}

func hclSvcEndpointSonarQubeResourceComplete(serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_sonarqube" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  token                 = "redacted"
  url                   = "https://url.com/"
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}

func hclSvcEndpointSonarQubeResourceUpdate(serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_sonarqube" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  token                 = "redacted2"
  url                   = "https://url.com/2"
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}

func hclSvcEndpointSonarQubeResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointSonarQubeResourceBasic(serviceEndpointName)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_sonarqube" "import" {
  project_id            = betterado_serviceendpoint_sonarqube.test.project_id
  service_endpoint_name = betterado_serviceendpoint_sonarqube.test.service_endpoint_name
  description           = betterado_serviceendpoint_sonarqube.test.description
  url                   = betterado_serviceendpoint_sonarqube.test.url
  token                 = "redacted"
}
`, template)
}

// hclSvcEndpointSonarQubeDataSources returns data sources reading the "test"
// endpoint by ID and by name.
func hclSvcEndpointSonarQubeDataSources() string {
	return `
data "betterado_serviceendpoint_sonarqube" "by_id" {
  project_id          = betterado_serviceendpoint_sonarqube.test.project_id
  service_endpoint_id = betterado_serviceendpoint_sonarqube.test.id
}

data "betterado_serviceendpoint_sonarqube" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_sonarqube.test.service_endpoint_name
}
`
}

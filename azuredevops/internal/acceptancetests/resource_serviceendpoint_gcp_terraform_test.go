//go:build (all || resource_serviceendpoint_gcp_terraform) && !exclude_resource_serviceendpoint_gcp_terraform

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpGcpTerraformType          = "betterado_serviceendpoint_gcp_terraform"
	svcEpGcpTerraformEvidenceLabel = "acceptance-resource-gcp-terraform"
)

// svcEpGcpTerraformRequiresImportError matches the service's duplicate-name
// rejection as the framework resource reports it.
func svcEpGcpTerraformRequiresImportError(name string) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf("Service connection with name %s already exists", regexp.QuoteMeta(name)))
}

// TestAccServiceEndpointGcpTerraform_Basic applies a minimal endpoint in the
// shared fixture project, reads it back, and re-plans for idempotency.
func TestAccServiceEndpointGcpTerraform_Basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGcpTerraformType + ".test"
	config := hclSvcEndpointGcpTerraformResource(serviceEndpointName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGcpTerraformType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "private_key"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token_uri", "tokenUri"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "gcp_project_id", "project_id"),
					captureSvcEpEvidence(svcEpGcpTerraformEvidenceLabel, tfSvcEpNode),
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

func TestAccServiceEndpointGcpTerraform_Complete(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGcpTerraformType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGcpTerraformType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGcpTerraformResourceComplete(serviceEndpointName, description, "client_email", "scope", "tokenUri", "projectId"),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "private_key"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token_uri", "tokenUri"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "gcp_project_id", "projectId"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "scope", "scope"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "client_email", "client_email"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func TestAccServiceEndpointGcpTerraform_update(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGcpTerraformType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGcpTerraformType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGcpTerraformResource(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointGcpTerraformResourceUpdate(serviceEndpointNameSecond, description, "tokenUriUpdated"),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "token_uri", "tokenUriUpdated"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGcpTerraform_requiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpGcpTerraformType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGcpTerraformType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGcpTerraformResource(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointGcpTerraformResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEpGcpTerraformRequiresImportError(serviceEndpointName),
			},
		},
	})
}

// TestAccServiceEndpointGcpTerraform_importAndDataSource covers import and the
// betterado_serviceendpoint_gcp_terraform data source: apply with non-default
// values, idempotency, an update, the data source by ID and by name, then
// import by project ID and by project name (the private key is write-only, so
// it is ignored when comparing the imported state).
func TestAccServiceEndpointGcpTerraform_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	node := svcEpGcpTerraformType + ".test"
	dsByID := "data." + svcEpGcpTerraformType + ".by_id"
	dsByName := "data." + svcEpGcpTerraformType + ".by_name"

	first := hclSvcEndpointGcpTerraformResourceComplete(name, "first description", "first@example.com", "first-scope", "https://first.example.com/token", "first-gcp")
	updated := hclSvcEndpointGcpTerraformResourceComplete(updatedName, "second description", "second@example.com", "second-scope", "https://second.example.com/token", "second-gcp") +
		hclSvcEndpointGcpTerraformDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpGcpTerraformType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "client_email", "first@example.com"),
					resource.TestCheckResourceAttr(node, "scope", "first-scope"),
					resource.TestCheckResourceAttr(node, "token_uri", "https://first.example.com/token"),
					resource.TestCheckResourceAttr(node, "gcp_project_id", "first-gcp"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "JWT"),
					captureSvcEpEvidence(svcEpGcpTerraformEvidenceLabel, node),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "client_email", "second@example.com"),
					resource.TestCheckResourceAttr(node, "scope", "second-scope"),
					resource.TestCheckResourceAttr(node, "token_uri", "https://second.example.com/token"),
					resource.TestCheckResourceAttr(node, "gcp_project_id", "second-gcp"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "client_email", "second@example.com"),
					resource.TestCheckResourceAttr(dsByID, "scope", "second-scope"),
					resource.TestCheckResourceAttr(dsByID, "token_uri", "https://second.example.com/token"),
					resource.TestCheckResourceAttr(dsByID, "gcp_project_id", "second-gcp"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "JWT"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "gcp_project_id", "second-gcp"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"private_key"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"private_key"},
			},
		},
	})
}

// hclSvcEndpointGcpTerraformProject looks the shared fixture project up by name.
func hclSvcEndpointGcpTerraformProject() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

func hclSvcEndpointGcpTerraformResource(serviceEndpointName string) string {
	return hclSvcEndpointGcpTerraformResourceUpdate(serviceEndpointName, "description", "tokenUri")
}

func hclSvcEndpointGcpTerraformResourceUpdate(serviceEndpointName, description, tokenURI string) string {
	return hclSvcEndpointGcpTerraformProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_gcp_terraform" "test" {
  project_id            = data.betterado_project.test.id
  private_key           = "secretkey"
  token_uri             = %q
  service_endpoint_name = %q
  description           = %q
  gcp_project_id        = "project_id"
}
`, tokenURI, serviceEndpointName, description)
}

func hclSvcEndpointGcpTerraformResourceComplete(serviceEndpointName, description, clientEmail, scope, tokenURI, gcpProjectID string) string {
	return hclSvcEndpointGcpTerraformProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_gcp_terraform" "test" {
  project_id            = data.betterado_project.test.id
  private_key           = "secretkey"
  token_uri             = %q
  service_endpoint_name = %q
  description           = %q
  client_email          = %q
  scope                 = %q
  gcp_project_id        = %q
}
`, tokenURI, serviceEndpointName, description, clientEmail, scope, gcpProjectID)
}

func hclSvcEndpointGcpTerraformResourceRequiresImport(serviceEndpointName string) string {
	return hclSvcEndpointGcpTerraformResource(serviceEndpointName) + `
resource "betterado_serviceendpoint_gcp_terraform" "import" {
  project_id            = betterado_serviceendpoint_gcp_terraform.test.project_id
  private_key           = "secretkey"
  service_endpoint_name = betterado_serviceendpoint_gcp_terraform.test.service_endpoint_name
  description           = betterado_serviceendpoint_gcp_terraform.test.description
  gcp_project_id        = betterado_serviceendpoint_gcp_terraform.test.gcp_project_id
  token_uri             = betterado_serviceendpoint_gcp_terraform.test.token_uri
}
`
}

// hclSvcEndpointGcpTerraformDataSources returns data sources reading the "test"
// endpoint by ID and by name.
func hclSvcEndpointGcpTerraformDataSources() string {
	return `
data "betterado_serviceendpoint_gcp_terraform" "by_id" {
  project_id          = betterado_serviceendpoint_gcp_terraform.test.project_id
  service_endpoint_id = betterado_serviceendpoint_gcp_terraform.test.id
}

data "betterado_serviceendpoint_gcp_terraform" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_gcp_terraform.test.service_endpoint_name
}
`
}

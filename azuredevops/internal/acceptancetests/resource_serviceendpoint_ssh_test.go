//go:build (all || resource_serviceendpoint_ssh) && !exclude_resource_serviceendpoint_ssh

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	svcEpSSHResourceType  = "betterado_serviceendpoint_ssh"
	svcEpSSHEvidenceLabel = "acceptance-resource-serviceendpoint-ssh"
)

// svcEpSSHAlreadyExists matches the service's refusal of a second endpoint
// with an existing name in the project.
var svcEpSSHAlreadyExists = regexp.MustCompile(`already exists`)

// The tests below use the shared fixture project (SharedFixtureProjectName):
// the organisation is at its project cap, so a test that creates a project
// fails before it reaches the endpoint.

func TestAccServiceEndpointSSH_basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSSHResourceType + ".test"
	config := hclSvcEndpointSSHResourceBasic(serviceEndpointName, "1.2.3.4", "username")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSSHResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "host", "1.2.3.4"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "port", "22"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence(svcEpSSHEvidenceLabel, tfSvcEpNode),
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

func TestAccServiceEndpointSSH_complete(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSSHResourceType + ".test"
	config := hclSvcEndpointSSHResourceComplete(serviceEndpointName, description)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSSHResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "private_key"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "password"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "host", "1.2.3.4"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "port", "2222"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					captureSvcEpEvidence(svcEpSSHEvidenceLabel, tfSvcEpNode),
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

func TestAccServiceEndpointSSH_update(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSSHResourceType + ".test"
	updated := hclSvcEndpointSSHResourceUpdate(serviceEndpointNameSecond, "2.2.3.4", 23, "newname", description)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSSHResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSSHResourceBasic(serviceEndpointNameFirst, "1.2.3.4", "username"),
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
					resource.TestCheckResourceAttr(tfSvcEpNode, "host", "2.2.3.4"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "port", "23"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "newname"),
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

// TestAccServiceEndpointSSH_importAndDataSource covers import and the
// betterado_serviceendpoint_ssh data source: apply with non-default values,
// idempotency, the data source by ID and by name, then import by project ID
// and by project name (the password and private key are write-only, so they
// are ignored when comparing the imported state).
func TestAccServiceEndpointSSH_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	node := svcEpSSHResourceType + ".test"
	dsByID := "data." + svcEpSSHResourceType + ".by_id"
	dsByName := "data." + svcEpSSHResourceType + ".by_name"

	config := hclSvcEndpointSSHResourceComplete(name, description) + hclSvcEndpointSSHDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSSHResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "host", "1.2.3.4"),
					resource.TestCheckResourceAttr(dsByID, "port", "2222"),
					resource.TestCheckResourceAttr(dsByID, "username", "username"),
					resource.TestCheckResourceAttr(dsByID, "description", description),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "host", "1.2.3.4"),
					resource.TestCheckResourceAttr(dsByName, "port", "2222"),
					resource.TestCheckResourceAttr(dsByName, "username", "username"),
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
				ImportStateVerifyIgnore: []string{"password", "private_key"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password", "private_key"},
			},
		},
	})
}

func TestAccServiceEndpointSSH_RequiresImportErrorStep(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpSSHResourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpSSHResourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointSSHResourceBasic(serviceEndpointName, "1.2.3.4", "username"),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointSSHResourceRequiresImport(serviceEndpointName, "1.2.3.4", "username"),
				ExpectError: svcEpSSHAlreadyExists,
			},
		},
	})
}

func hclSvcEndpointSSHResourceBasic(serviceEndpointName string, host string, username string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_serviceendpoint_ssh" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  host                  = %[2]q
  username              = %[3]q
}
`, serviceEndpointName, host, username, SharedFixtureProjectName)
}

func hclSvcEndpointSSHResourceComplete(serviceEndpointName string, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_ssh" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  host                  = "1.2.3.4"
  port                  = 2222
  private_key           = "privateKey"
  username              = "username"
  password              = "password"
  description           = %[2]q
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}

func hclSvcEndpointSSHResourceUpdate(serviceEndpointName string, host string, port int, username string, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[6]q
}

resource "betterado_serviceendpoint_ssh" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  host                  = %[2]q
  port                  = %[3]d
  private_key           = "privateKey"
  username              = %[4]q
  password              = "password"
  description           = %[5]q
}
`, serviceEndpointName, host, port, username, description, SharedFixtureProjectName)
}

func hclSvcEndpointSSHResourceRequiresImport(serviceEndpointName string, host string, username string) string {
	template := hclSvcEndpointSSHResourceBasic(serviceEndpointName, host, username)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_ssh" "import" {
  project_id            = betterado_serviceendpoint_ssh.test.project_id
  service_endpoint_name = betterado_serviceendpoint_ssh.test.service_endpoint_name
  description           = betterado_serviceendpoint_ssh.test.description
  host                  = betterado_serviceendpoint_ssh.test.host
  username              = betterado_serviceendpoint_ssh.test.username
}
`, template)
}

// hclSvcEndpointSSHDataSources returns data sources reading the "test"
// endpoint by ID and by name.
func hclSvcEndpointSSHDataSources() string {
	return `
data "betterado_serviceendpoint_ssh" "by_id" {
  project_id          = betterado_serviceendpoint_ssh.test.project_id
  service_endpoint_id = betterado_serviceendpoint_ssh.test.id
}

data "betterado_serviceendpoint_ssh" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_ssh.test.service_endpoint_name
}
`
}

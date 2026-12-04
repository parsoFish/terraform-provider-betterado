//go:build (all || resource_serviceendpoint_jenkins) && !exclude_resource_serviceendpoint_jenkins

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointJenkins_basic_usernamepassword(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_jenkins"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointJenkinsResourceBasicUsernamePassword(serviceEndpointName, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointJenkins_complete_usernamepassword(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := t.Name()

	resourceType := "betterado_serviceendpoint_jenkins"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointJenkinsResourceCompleteUsernamePassword(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/1"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "username"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "password"),
				),
			},
		},
	})
}

func TestAccServiceEndpointJenkins_update_usernamepassword(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := t.Name()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_jenkins"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointJenkinsResourceBasicUsernamePassword(serviceEndpointNameFirst, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: hclSvcEndpointJenkinsResourceUpdateUsernamePassword(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://url.com/2"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "username"),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "password"),
				),
			},
		},
	})
}

func TestAccServiceEndpointJenkins_RequiresImportErrorStepUsernamePassword(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_jenkins"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointJenkinsResourceBasicUsernamePassword(serviceEndpointName, t.Name()),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointJenkinsResourceRequiresImportUsernamePassword(serviceEndpointName, t.Name()),
				ExpectError: svcEndpoint26RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointJenkinsResourceBasicUsernamePassword(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_jenkins" "test" {
  project_id             = data.betterado_project.project.id
  service_endpoint_name  = "%s"
  username               = "u"
  password               = "redacted"
  url                    = "http://url.com/1"
  description            = "%s"
  accept_untrusted_certs = false
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpoint26SharedProject("project"), serviceEndpointResource)
}

func hclSvcEndpointJenkinsResourceCompleteUsernamePassword(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_jenkins" "test" {
  project_id             = data.betterado_project.project.id
  service_endpoint_name  = "%s"
  description            = "%s"
  username               = "u"
  password               = "redacted"
  url                    = "https://url.com/1"
  accept_untrusted_certs = false
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpoint26SharedProject("project"), serviceEndpointResource)
}

func hclSvcEndpointJenkinsResourceUpdateUsernamePassword(serviceEndpointName string, description string) string {
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_jenkins" "test" {
  project_id             = data.betterado_project.project.id
  service_endpoint_name  = "%s"
  description            = "%s"
  username               = "u2"
  password               = "redacted2"
  url                    = "https://url.com/2"
  accept_untrusted_certs = false
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", hclSvcEndpoint26SharedProject("project"), serviceEndpointResource)
}

func hclSvcEndpointJenkinsResourceRequiresImportUsernamePassword(serviceEndpointName string, description string) string {
	template := hclSvcEndpointJenkinsResourceBasicUsernamePassword(serviceEndpointName, description)
	return fmt.Sprintf(`
%s
resource "betterado_serviceendpoint_jenkins" "import" {
  project_id             = betterado_serviceendpoint_jenkins.test.project_id
  service_endpoint_name  = betterado_serviceendpoint_jenkins.test.service_endpoint_name
  description            = betterado_serviceendpoint_jenkins.test.description
  url                    = betterado_serviceendpoint_jenkins.test.url
  accept_untrusted_certs = false
  username               = "u"
  password               = "redacted"
}
`, template)
}

// TestAccServiceEndpointJenkins_importAndDataSource covers import and the
// betterado_serviceendpoint_jenkins data source in the shared fixture project:
// apply with a non-default accept_untrusted_certs, idempotency, update, the
// data source by ID and by name, then import by project ID and by project name
// (the password is write-only).
func TestAccServiceEndpointJenkins_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_jenkins"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointJenkinsShared(name, "first", true) + hclSvcEndpointJenkinsDataSources()
	updated := hclSvcEndpointJenkinsShared(updatedName, "second", false) + hclSvcEndpointJenkinsDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.jenkins.example.com"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://first.jenkins.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "first-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "first description"),
					resource.TestCheckResourceAttr(dsByID, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					captureSvcEpEvidence("acceptance-resource-jenkins", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.jenkins.example.com"),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.jenkins.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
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

// hclSvcEndpointJenkinsShared returns HCL for a Jenkins endpoint in the shared
// fixture project; prefix varies every value that can be updated.
func hclSvcEndpointJenkinsShared(serviceEndpointName, prefix string, acceptUntrustedCerts bool) string {
	return hclSvcEndpoint26SharedProject("test") + fmt.Sprintf(`
resource "betterado_serviceendpoint_jenkins" "test" {
  project_id             = data.betterado_project.test.id
  service_endpoint_name  = %[1]q
  description            = "%[2]s description"
  url                    = "https://%[2]s.jenkins.example.com"
  username               = "%[2]s-user"
  password               = "not-a-real-password"
  accept_untrusted_certs = %[3]t
}
`, serviceEndpointName, prefix, acceptUntrustedCerts)
}

func hclSvcEndpointJenkinsDataSources() string {
	return `
data "betterado_serviceendpoint_jenkins" "by_id" {
  project_id          = betterado_serviceendpoint_jenkins.test.project_id
  service_endpoint_id = betterado_serviceendpoint_jenkins.test.id
}

data "betterado_serviceendpoint_jenkins" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_jenkins.test.service_endpoint_name
}
`
}

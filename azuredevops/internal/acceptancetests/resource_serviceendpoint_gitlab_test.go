//go:build (all || resource_serviceendpoint_gitlab) && !exclude_resource_serviceendpoint_gitlab

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointGitLab_basic(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpGitLabExtensionEnv, "gitlab")
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_gitlab"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitLabResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://gitlab.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitLab_complete(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpGitLabExtensionEnv, "gitlab")
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_gitlab"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitLabResourceComplete(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://gitlab.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitLab_update(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpGitLabExtensionEnv, "gitlab")
	serviceEndpointNameFirst := testutils.GenerateResourceName()

	description := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_gitlab"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitLabResourceBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst), resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://gitlab.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "username"),
				),
			},
			{
				Config: hclSvcEndpointGitLabResourceUpdate(serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://gitlab.com/update"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "username", "usernameupdate"),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitLab_requiresImportErrorStep(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpGitLabExtensionEnv, "gitlab")
	serviceEndpointName := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_gitlab"
	tfSvcEpNode := resourceType + ".test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitLabResourceBasic(serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
			{
				Config:      hclSvcEndpointGitLabResourceRequiresImport(serviceEndpointName),
				ExpectError: svcEndpoint26RequiresImportError(serviceEndpointName),
			},
		},
	})
}

func hclSvcEndpointGitLabResourceBasic(serviceEndpointName string) string {
	return hclSvcEndpoint26SharedProject("test") + fmt.Sprintf(`
resource "betterado_serviceendpoint_gitlab" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  url                   = "https://gitlab.com"
  username              = "username"
  api_token             = "token"
}`, serviceEndpointName)
}

func hclSvcEndpointGitLabResourceComplete(serviceEndpointName string, description string) string {
	return hclSvcEndpoint26SharedProject("test") + fmt.Sprintf(`
resource "betterado_serviceendpoint_gitlab" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  description           = "%s"
  url                   = "https://gitlab.com"
  username              = "username"
  api_token             = "token"
}`, serviceEndpointName, description)
}

func hclSvcEndpointGitLabResourceUpdate(serviceEndpointName string, description string) string {
	return hclSvcEndpoint26SharedProject("test") + fmt.Sprintf(`
resource "betterado_serviceendpoint_gitlab" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = "%s"
  description           = "%s"
  url                   = "https://gitlab.com/update"
  username              = "usernameupdate"
  api_token             = "tokenupdate"
}`, serviceEndpointName, description)
}

func hclSvcEndpointGitLabResourceRequiresImport(serviceEndpointName string) string {
	template := hclSvcEndpointGitLabResourceBasic(serviceEndpointName)
	return fmt.Sprintf(`
%s

resource "betterado_serviceendpoint_gitlab" "import" {
  project_id            = betterado_serviceendpoint_gitlab.test.project_id
  service_endpoint_name = betterado_serviceendpoint_gitlab.test.service_endpoint_name
  description           = betterado_serviceendpoint_gitlab.test.description
  url                   = betterado_serviceendpoint_gitlab.test.url
  username              = betterado_serviceendpoint_gitlab.test.username
  api_token             = betterado_serviceendpoint_gitlab.test.api_token
}
`, template)
}

// svcEpGitLabExtensionEnv names the variable an operator sets when the GitLab
// marketplace extension (endpoint type gitlab) is installed in the
// organisation under test.
const svcEpGitLabExtensionEnv = "AZDO_TEST_GITLAB_EXTENSION"

// TestAccServiceEndpointGitLab_importAndDataSource covers import and the
// betterado_serviceendpoint_gitlab data source in the shared fixture project:
// apply, idempotency, update, the data source by ID and by name, then import
// by project ID and by project name (the API token is write-only).
func TestAccServiceEndpointGitLab_importAndDataSource(t *testing.T) {
	requireSvcEpExtensionEnv(t, svcEpGitLabExtensionEnv, "gitlab")

	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_gitlab"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointGitLabShared(name, "first") + hclSvcEndpointGitLabDataSources()
	updated := hclSvcEndpointGitLabShared(updatedName, "second") + hclSvcEndpointGitLabDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.gitlab.example.com"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://first.gitlab.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "first-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "first description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					captureSvcEpEvidence("acceptance-resource-gitlab", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.gitlab.example.com"),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.gitlab.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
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

// hclSvcEndpointGitLabShared returns HCL for a GitLab endpoint in the shared
// fixture project; prefix varies every value that can be updated.
func hclSvcEndpointGitLabShared(serviceEndpointName, prefix string) string {
	return hclSvcEndpoint26SharedProject("test") + fmt.Sprintf(`
resource "betterado_serviceendpoint_gitlab" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.gitlab.example.com"
  username              = "%[2]s-user"
  api_token             = "not-a-real-token"
}
`, serviceEndpointName, prefix)
}

func hclSvcEndpointGitLabDataSources() string {
	return `
data "betterado_serviceendpoint_gitlab" "by_id" {
  project_id          = betterado_serviceendpoint_gitlab.test.project_id
  service_endpoint_id = betterado_serviceendpoint_gitlab.test.id
}

data "betterado_serviceendpoint_gitlab" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_gitlab.test.service_endpoint_name
}
`
}

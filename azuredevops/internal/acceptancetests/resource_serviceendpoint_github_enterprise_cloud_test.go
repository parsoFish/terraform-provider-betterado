//go:build (all || resource_serviceendpoint_github_enterprise_cloud) && !exclude_resource_serviceendpoint_github_enterprise_cloud

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointGitHubEnterpriseCloud_complete covers the GitHub
// Enterprise Cloud with data residency service connection and its data source
// in the shared fixture project, authorized through an OAuth configuration the
// test creates and removes (placeholder client ID and secret; the OAuth grant
// is interactive and never exercised): apply, idempotency, update (rename,
// description, switch to a second configuration), the data source by ID and by
// name, then import by project ID and by project name.
func TestAccServiceEndpointGitHubEnterpriseCloud_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_github_enterprise_cloud"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointGitHubEnterpriseCloudShared(name, "first")
	updated := hclSvcEndpointGitHubEnterpriseCloudShared(updatedName, "second") + hclSvcEndpointGitHubEnterpriseCloudDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: resource.ComposeTestCheckFunc(
			se28CheckEndpointGone(resourceType),
			se28CheckOAuthConfigurationGone("betterado_serviceendpoint_oauth_configuration"),
		),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.ghe.com"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttrPair(node, "oauth_configuration_id", "betterado_serviceendpoint_oauth_configuration.first", "id"),
					resource.TestCheckResourceAttr(node, "installation_name", ""),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "OAuth2"),
					resource.TestCheckResourceAttrSet(node, "id"),
					se28CaptureEndpointEvidence("acceptance-resource-serviceendpoint-github-enterprise-cloud", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.ghe.com"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(node, "oauth_configuration_id", "betterado_serviceendpoint_oauth_configuration.second", "id"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.ghe.com"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "oauth_configuration_id", node, "oauth_configuration_id"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "OAuth2"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://second.ghe.com"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: se28EndpointImportID(node),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: se28EndpointImportIDByProjectName(node),
			},
		},
	})
}

// hclSvcEndpointGitHubEnterpriseCloudShared returns HCL for a GitHub
// Enterprise Cloud endpoint in the shared fixture project plus the two OAuth
// configurations it can reference; prefix selects the values and the
// configuration.
func hclSvcEndpointGitHubEnterpriseCloudShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_oauth_configuration" "first" {
  name          = "%[1]s-first"
  endpoint_type = "githubproximapipelines"
  url           = "https://first.ghe.com"
  client_id     = "first-client-id"
  client_secret = "not-a-real-secret-first"
}

resource "betterado_serviceendpoint_oauth_configuration" "second" {
  name          = "%[1]s-second"
  endpoint_type = "githubproximapipelines"
  url           = "https://second.ghe.com"
  client_id     = "second-client-id"
  client_secret = "not-a-real-secret-second"
}

resource "betterado_serviceendpoint_github_enterprise_cloud" "test" {
  project_id             = data.betterado_project.test.id
  service_endpoint_name  = %[1]q
  description            = "%[2]s description"
  url                    = "https://%[2]s.ghe.com"
  oauth_configuration_id = betterado_serviceendpoint_oauth_configuration.%[2]s.id
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointGitHubEnterpriseCloudDataSources() string {
	return `
data "betterado_serviceendpoint_github_enterprise_cloud" "by_id" {
  project_id          = betterado_serviceendpoint_github_enterprise_cloud.test.project_id
  service_endpoint_id = betterado_serviceendpoint_github_enterprise_cloud.test.id
}

data "betterado_serviceendpoint_github_enterprise_cloud" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_github_enterprise_cloud.test.service_endpoint_name
}
`
}

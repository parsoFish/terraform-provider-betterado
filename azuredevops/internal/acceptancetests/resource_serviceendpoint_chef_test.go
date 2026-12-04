//go:build (all || resource_serviceendpoint_chef) && !exclude_resource_serviceendpoint_chef

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointChef_complete covers the Chef service connection and
// its data source in the shared fixture project: apply, idempotency, update,
// the data source by ID and by name, then import by project ID and by project
// name (the client key is write-only).
func TestAccServiceEndpointChef_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_chef"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointChefShared(name, "first")
	updated := hclSvcEndpointChefShared(updatedName, "second") + hclSvcEndpointChefDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             se28CheckEndpointGone(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://first.chef.example.com"),
					resource.TestCheckResourceAttr(node, "username", "first-node"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrSet(node, "id"),
					se28CaptureEndpointEvidence("acceptance-resource-serviceendpoint-chef", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "https://second.chef.example.com"),
					resource.TestCheckResourceAttr(node, "username", "second-node"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.chef.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-node"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "username", "second-node"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       se28EndpointImportID(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       se28EndpointImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}

// hclSvcEndpointChefShared returns HCL for a Chef endpoint in the shared
// fixture project; prefix varies every value that can be updated.
func hclSvcEndpointChefShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_chef" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.chef.example.com"
  username              = "%[2]s-node"
  password              = "not-a-real-client-key-%[2]s"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointChefDataSources() string {
	return `
data "betterado_serviceendpoint_chef" "by_id" {
  project_id          = betterado_serviceendpoint_chef.test.project_id
  service_endpoint_id = betterado_serviceendpoint_chef.test.id
}

data "betterado_serviceendpoint_chef" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_chef.test.service_endpoint_name
}
`
}

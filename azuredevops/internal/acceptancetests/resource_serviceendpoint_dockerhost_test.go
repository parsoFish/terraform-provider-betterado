//go:build (all || resource_serviceendpoint_dockerhost) && !exclude_resource_serviceendpoint_dockerhost

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointDockerhost_complete covers the Docker Host service connection and
// its data source in the shared fixture project: apply, idempotency, update,
// the data source by ID and by name, then import by project ID and by project
// name (the certificates and key are write-only).
func TestAccServiceEndpointDockerhost_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_dockerhost"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointDockerhostShared(name, "first")
	updated := hclSvcEndpointDockerhostShared(updatedName, "second") + hclSvcEndpointDockerhostDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             se28CheckEndpointGone(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "tcp://first.docker.example.com:2376"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Certificate"),
					resource.TestCheckResourceAttrSet(node, "id"),
					se28CaptureEndpointEvidence("acceptance-resource-serviceendpoint-dockerhost", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "url", "tcp://second.docker.example.com:2376"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "url", "tcp://second.docker.example.com:2376"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Certificate"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       se28EndpointImportID(node),
				ImportStateVerifyIgnore: []string{"ca_certificate", "client_certificate", "client_key"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       se28EndpointImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"ca_certificate", "client_certificate", "client_key"},
			},
		},
	})
}

// hclSvcEndpointDockerhostShared returns HCL for a Dockerhost endpoint in the shared
// fixture project; prefix varies every value that can be updated.
func hclSvcEndpointDockerhostShared(serviceEndpointName, prefix string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_dockerhost" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "tcp://%[2]s.docker.example.com:2376"
  ca_certificate        = "not-a-real-ca-%[2]s"
  client_certificate    = "not-a-real-cert-%[2]s"
  client_key            = "not-a-real-key-%[2]s"
}
`, serviceEndpointName, prefix, SharedFixtureProjectName)
}

func hclSvcEndpointDockerhostDataSources() string {
	return `
data "betterado_serviceendpoint_dockerhost" "by_id" {
  project_id          = betterado_serviceendpoint_dockerhost.test.project_id
  service_endpoint_id = betterado_serviceendpoint_dockerhost.test.id
}

data "betterado_serviceendpoint_dockerhost" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_dockerhost.test.service_endpoint_name
}
`
}

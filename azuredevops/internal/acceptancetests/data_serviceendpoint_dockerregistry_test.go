//go:build (all || data_serviceendpoint_dockerregistry) && !exclude_data_serviceendpoint_dockerregistry

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source tests use the shared fixture project (betterado-standing-demo):
// the organisation sits at its project cap, so a test that creates a project fails.

func TestAccServiceEndpointDockerRegistry_data_withName(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "data.betterado_serviceendpoint_dockerregistry"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpDockerRegistryType),
		Steps: []resource.TestStep{
			{
				Config: hclDataServiceConnectionDockerRegistryWithName(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_username", "testuser"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_email", "test@email.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_registry", "https://index.docker.io/v1/"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "registry_type", "DockerHub"),
					resource.TestCheckResourceAttrPair(tfSvcEpNode, "service_endpoint_id", svcEpDockerRegistryType+".test", "id"),
				),
			},
		},
	})
}

func TestAccServiceEndpointDockerRegistry_data_withID(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	resourceType := "data.betterado_serviceendpoint_dockerregistry"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpDockerRegistryType),
		Steps: []resource.TestStep{
			{
				Config: hclDataServiceConnectionDockerRegistryWithID(serviceEndpointName, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttrPair(tfSvcEpNode, "service_endpoint_id", svcEpDockerRegistryType+".test", "id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
				),
			},
		},
	})
}

func hclDataServiceConnectionDockerRegistryWithName(serviceEndpointName, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  docker_email          = "test@email.com"
  docker_username       = "testuser"
  docker_password       = "secret"
}

data "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = betterado_serviceendpoint_dockerregistry.test.service_endpoint_name
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}

func hclDataServiceConnectionDockerRegistryWithID(serviceEndpointName, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  docker_email          = "test@email.com"
  docker_username       = "testuser"
  docker_password       = "secret"
}

data "betterado_serviceendpoint_dockerregistry" "test" {
  project_id          = data.betterado_project.test.id
  service_endpoint_id = betterado_serviceendpoint_dockerregistry.test.id
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}

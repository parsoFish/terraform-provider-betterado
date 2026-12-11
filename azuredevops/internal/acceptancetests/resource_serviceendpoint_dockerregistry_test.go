//go:build (all || resource_serviceendpoint_dockerregistry) && !exclude_resource_serviceendpoint_dockerregistry

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpDockerRegistryType = "betterado_serviceendpoint_dockerregistry"

// TestAccServiceEndpointDockerRegistry_basic verifies the framework-migrated
// betterado_serviceendpoint_dockerregistry resource end-to-end:
//
//  1. apply — creates a DockerRegistry service endpoint in the pre-existing shared project
//  2. read-back — asserts name, project_id, the server defaults
//  3. idempotency — re-plan produces no diff (ExpectNonEmptyPlan: false)
//  4. import — by project ID and by project name (the password is write-only)
//  5. destroy — endpoint is removed cleanly
//
// Uses SharedFixtureProjectName (betterado-standing-demo) so no new ADO project
// is created — the org is at the 1000-project cap; project creates would fail.
func TestAccServiceEndpointDockerRegistry_basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()
	tfSvcEpNode := svcEpDockerRegistryType + ".test"

	config := hclSvcEndpointDockerRegistryBasic(serviceEndpointName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpDockerRegistryType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_registry", "https://index.docker.io/v1/"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_username", "testuser"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_email", "test@email.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "registry_type", "DockerHub"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "authorization.scheme", "UsernamePassword"),
				),
			},
			{
				// idempotency: re-plan must produce no diff
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(tfSvcEpNode),
				ImportStateVerifyIgnore: []string{"docker_password"},
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(tfSvcEpNode),
				ImportStateVerifyIgnore: []string{"docker_password"},
			},
		},
	})
}

// TestAccServiceEndpointDockerRegistry_CreateAndUpdate validates apply, an
// in-place update of every updatable attribute to a non-default value, the
// idempotency of the updated configuration and an import of the result.
func TestAccServiceEndpointDockerRegistry_CreateAndUpdate(t *testing.T) {
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()

	tfSvcEpNode := svcEpDockerRegistryType + ".test"
	updated := hclSvcEndpointDockerRegistryComplete(serviceEndpointNameSecond, description)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testutils.PreCheck(t, nil)
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(svcEpDockerRegistryType),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointDockerRegistryBasic(serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_username", "testuser"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_email", "test@email.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_password", "testpassword"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_registry", "https://registry.example.com/v2/"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_username", "updateduser"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_email", "updated@email.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "docker_password", "updatedsecret"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "registry_type", "DockerHub"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tfSvcEpNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(tfSvcEpNode),
				ImportStateVerifyIgnore: []string{"docker_password"},
			},
		},
	})
}

// hclSvcEndpointDockerRegistryBasic returns HCL for a minimal DockerRegistry service endpoint
// using the pre-existing shared project (looked up by name via data source).
func hclSvcEndpointDockerRegistryBasic(serviceEndpointName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  docker_username       = "testuser"
  docker_email          = "test@email.com"
  docker_password       = "testpassword"
  registry_type         = "DockerHub"
}
`, serviceEndpointName, SharedFixtureProjectName)
}

// hclSvcEndpointDockerRegistryComplete returns HCL for a DockerRegistry service endpoint with
// a non-default value for every updatable attribute.
func hclSvcEndpointDockerRegistryComplete(serviceEndpointName, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[2]q
  docker_registry       = "https://registry.example.com/v2/"
  docker_username       = "updateduser"
  docker_email          = "updated@email.com"
  docker_password       = "updatedsecret"
  registry_type         = "DockerHub"
}
`, serviceEndpointName, description, SharedFixtureProjectName)
}

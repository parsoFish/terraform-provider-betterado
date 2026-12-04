//go:build (all || resource_serviceendpoint_dockerregistry) && !exclude_resource_serviceendpoint_dockerregistry

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpDockerRegistryType = "betterado_serviceendpoint_dockerregistry"

// TestAccServiceEndpointDockerRegistry_basic verifies the framework-migrated
// betterado_serviceendpoint_dockerregistry resource end-to-end:
//
//  1. apply — creates a DockerRegistry service endpoint in the pre-existing shared project
//  2. read-back — asserts name, project_id, the server defaults + captures live evidence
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
					captureServiceEndpointDockerRegistryEvidence(tfSvcEpNode),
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

// checkServiceEndpointDockerRegistryDestroyed verifies all dockerregistry service endpoints in
// the state have been deleted. Uses getDirectClient (not testutils.GetProvider().Meta())
// because ProtoV6ProviderFactories does not wire the SDKv2 provider singleton's Meta.
func checkServiceEndpointDockerRegistryDestroyed(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkServiceEndpointDockerRegistryDestroyed: build client: %w", err)
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != resourceType {
				continue
			}
			id, err := uuid.Parse(res.Primary.ID)
			if err != nil {
				return fmt.Errorf("invalid service endpoint ID %q: %w", res.Primary.ID, err)
			}
			projectID := res.Primary.Attributes["project_id"]
			ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(clients.Ctx,
				serviceendpoint.GetServiceEndpointDetailsArgs{
					EndpointId: &id,
					Project:    &projectID,
				})
			if err == nil && ep != nil && ep.Id != nil {
				return fmt.Errorf("service endpoint %s still exists after destroy", id)
			}
		}
		return nil
	}
}

// captureServiceEndpointDockerRegistryEvidence performs a real live API GET of the
// created service endpoint and persists the response as forge demo live-evidence
// (before destroy). Label "acceptance-resource-dockerregistry" matches the forge
// unifier checkpoint. Best-effort: a capture failure never fails the test.
func captureServiceEndpointDockerRegistryEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		ep, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(clients.Ctx,
			serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &id,
				Project:    &projectID,
			})
		if err != nil || ep == nil {
			return nil
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		endpointURL := fmt.Sprintf("%s/_apis/serviceendpoint/endpoints/%s?api-version=7.1", orgURL, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-dockerregistry", endpointURL, ep)
		return nil
	}
}

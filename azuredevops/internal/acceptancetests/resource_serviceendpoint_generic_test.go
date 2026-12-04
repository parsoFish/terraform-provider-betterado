//go:build (all || resource_serviceendpoint_generic) && !exclude_resource_serviceendpoint_generic

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpGenericEvidenceLabel = "acceptance-resource-generic"

// TestAccServiceEndpointGeneric_basic verifies the framework-migrated
// betterado_serviceendpoint_generic resource end-to-end:
//
//  1. apply — creates a Generic service endpoint in the pre-existing shared project
//  2. read-back — asserts name, url, project_id + captures live evidence
//  3. idempotency — re-plan produces no diff (ExpectNonEmptyPlan: false)
//  4. destroy — endpoint is removed cleanly
//
// Uses SharedFixtureProjectName (betterado-standing-demo) so no new ADO project
// is created — the org is at the 1000-project cap; project creates would fail.
func TestAccServiceEndpointGeneric_basic(t *testing.T) {
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_generic"
	tfSvcEpNode := resourceType + ".test"

	config := hclSvcEndpointGenericBasic(serviceEndpointName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "server_url", "https://some-server.example.com"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					captureSvcEpEvidence(svcEpGenericEvidenceLabel, tfSvcEpNode),
				),
			},
			{
				// idempotency: re-plan must produce no diff
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccServiceEndpointGeneric_importAndDataSource covers import and the
// betterado_serviceendpoint_generic data source: apply with non-default values,
// idempotency, an update, the data source by ID and by name, then import by
// project ID and by project name (the password is write-only, so it is ignored
// when comparing the imported state).
func TestAccServiceEndpointGeneric_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_generic"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointGenericComplete(name, "https://first.example.com", "first-user", "first description")
	updated := hclSvcEndpointGenericComplete(updatedName, "https://second.example.com", "second-user", "second description") +
		hclSvcEndpointGenericDataSources(resourceType)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "server_url", "https://first.example.com"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					captureSvcEpEvidence(svcEpGenericEvidenceLabel, node),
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
					resource.TestCheckResourceAttr(node, "server_url", "https://second.example.com"),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "server_url", "https://second.example.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "server_url", "https://second.example.com"),
					resource.TestCheckResourceAttr(dsByName, "username", "second-user"),
					resource.TestCheckResourceAttr(dsByName, "description", "second description"),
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

// hclSvcEndpointGenericBasic returns HCL for a minimal Generic service endpoint
// using the pre-existing shared project (looked up by name via data source).
func hclSvcEndpointGenericBasic(serviceEndpointName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  server_url            = "https://some-server.example.com"
}
`, serviceEndpointName, SharedFixtureProjectName)
}

// hclSvcEndpointGenericComplete returns HCL for a Generic service endpoint with
// every optional attribute set to a non-default value.
func hclSvcEndpointGenericComplete(serviceEndpointName, serverURL, username, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_serviceendpoint_generic" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  server_url            = %[2]q
  username              = %[3]q
  password              = "not-a-real-password"
  description           = %[4]q
}
`, serviceEndpointName, serverURL, username, description, SharedFixtureProjectName)
}

// hclSvcEndpointGenericDataSources returns data sources reading the "test"
// endpoint by ID and by name.
func hclSvcEndpointGenericDataSources(resourceType string) string {
	return fmt.Sprintf(`
data %[1]q "by_id" {
  project_id          = %[2]s.test.project_id
  service_endpoint_id = %[2]s.test.id
}

data %[1]q "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = %[2]s.test.service_endpoint_name
}
`, resourceType, resourceType)
}

//go:build (all || resource_serviceendpoint_appcenter) && !exclude_resource_serviceendpoint_appcenter

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointAppCenter_importAndDataSource covers the resource and
// its data source in the shared fixture project: apply with the default URL,
// idempotency, update (rename, URL, token, description), the data source by ID
// and by name, then import by project ID and by project name (the API token is
// write-only).
func TestAccServiceEndpointAppCenter_importAndDataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_appcenter"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointAppCenterShared(name, "first")
	updated := hclSvcEndpointAppCenterSharedWithURL(updatedName, "second", "https://second.appcenter.example.com/v0.1") + hclSvcEndpointAppCenterDataSources()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "url", "https://api.appcenter.ms/v0.1"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-appcenter", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "url", "https://second.appcenter.example.com/v0.1"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.appcenter.example.com/v0.1"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://second.appcenter.example.com/v0.1"),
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

// hclSvcEndpointAppCenterShared returns HCL for an App Center endpoint with the
// default URL in the shared fixture project; prefix varies every value that
// can be updated.
func hclSvcEndpointAppCenterShared(serviceEndpointName, prefix string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_appcenter" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  api_token             = "%[2]s-not-a-real-token"
}
`, serviceEndpointName, prefix)
}

// hclSvcEndpointAppCenterSharedWithURL is hclSvcEndpointAppCenterShared with an explicit URL.
func hclSvcEndpointAppCenterSharedWithURL(serviceEndpointName, prefix, url string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_appcenter" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = %[3]q
  api_token             = "%[2]s-not-a-real-token"
}
`, serviceEndpointName, prefix, url)
}

func hclSvcEndpointAppCenterDataSources() string {
	return `
data "betterado_serviceendpoint_appcenter" "by_id" {
  project_id          = betterado_serviceendpoint_appcenter.test.project_id
  service_endpoint_id = betterado_serviceendpoint_appcenter.test.id
}

data "betterado_serviceendpoint_appcenter" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_appcenter.test.service_endpoint_name
}
`
}

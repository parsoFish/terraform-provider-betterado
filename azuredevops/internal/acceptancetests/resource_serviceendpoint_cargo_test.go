//go:build (all || resource_serviceendpoint_cargo) && !exclude_resource_serviceendpoint_cargo

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointCargo_token covers the token scheme and the data
// source in the shared fixture project: apply, idempotency, update (rename,
// URL, token, description), the data source by ID and by name, then import by
// project ID and by project name (the token is write-only).
func TestAccServiceEndpointCargo_token(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"

	resourceType := "betterado_serviceendpoint_cargo"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointCargoTokenShared(name, "first")
	updated := hclSvcEndpointCargoTokenShared(updatedName, "second") + hclSvcEndpointCargoDataSources()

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
					resource.TestCheckResourceAttr(node, "url", "https://first.crates.example.com/index"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					resource.TestCheckNoResourceAttr(node, "username"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-cargo", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "url", "https://second.crates.example.com/index"),
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(dsByID, "description", "second description"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://second.crates.example.com/index"),
					resource.TestCheckResourceAttr(dsByID, "username", ""),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://second.crates.example.com/index"),
				),
			},
			{Config: updated, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"token"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"token"},
			},
		},
	})
}

// TestAccServiceEndpointCargo_usernamePassword covers the user name and
// password scheme: apply, idempotency, update (user name, password, URL),
// switching to the token scheme in place, and import (the password is
// write-only).
func TestAccServiceEndpointCargo_usernamePassword(t *testing.T) {
	name := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_cargo"
	node := resourceType + ".test"

	first := hclSvcEndpointCargoBasicShared(name, "first")
	updated := hclSvcEndpointCargoBasicShared(name, "second")
	switched := hclSvcEndpointCargoTokenShared(name, "third")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "url", "https://first.crates.example.com/index"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "url", "https://second.crates.example.com/index"),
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
				Config: switched,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					resource.TestCheckNoResourceAttr(node, "username"),
					resource.TestCheckNoResourceAttr(node, "password"),
				),
			},
			{Config: switched, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// hclSvcEndpointCargoTokenShared returns HCL for a token authenticated Cargo
// endpoint in the shared fixture project; prefix varies every value that can
// be updated.
func hclSvcEndpointCargoTokenShared(serviceEndpointName, prefix string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_cargo" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.crates.example.com/index"
  token                 = "%[2]s-not-a-real-token"
}
`, serviceEndpointName, prefix)
}

// hclSvcEndpointCargoBasicShared returns HCL for a user name and password
// authenticated Cargo endpoint in the shared fixture project.
func hclSvcEndpointCargoBasicShared(serviceEndpointName, prefix string) string {
	return hclSvcEp27SharedProject() + fmt.Sprintf(`
resource "betterado_serviceendpoint_cargo" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = "%[2]s description"
  url                   = "https://%[2]s.crates.example.com/index"
  username              = "%[2]s-user"
  password              = "%[2]s-not-a-real-password"
}
`, serviceEndpointName, prefix)
}

func hclSvcEndpointCargoDataSources() string {
	return `
data "betterado_serviceendpoint_cargo" "by_id" {
  project_id          = betterado_serviceendpoint_cargo.test.project_id
  service_endpoint_id = betterado_serviceendpoint_cargo.test.id
}

data "betterado_serviceendpoint_cargo" "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = betterado_serviceendpoint_cargo.test.service_endpoint_name
}
`
}

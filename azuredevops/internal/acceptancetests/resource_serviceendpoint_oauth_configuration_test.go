//go:build (all || resource_serviceendpoint_oauth_configuration) && !exclude_resource_serviceendpoint_oauth_configuration

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointOAuthConfiguration_complete covers the organisation
// level OAuth configuration and its data source: apply, idempotency, update,
// the data source by ID and by name, then import (the client secret is
// write-only). Only the name updates in place. The configuration is created and removed by the test; the
// client ID and secret are placeholders, never a real OAuth app.
func TestAccServiceEndpointOAuthConfiguration_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := name + "-upd"

	resourceType := "betterado_serviceendpoint_oauth_configuration"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	first := hclSvcEndpointOAuthConfiguration(name, "first")
	renamedConfig := hclSvcEndpointOAuthConfiguration(renamed, "first") + hclSvcEndpointOAuthConfigurationDataSources()
	replaced := hclSvcEndpointOAuthConfiguration(renamed, "second") + hclSvcEndpointOAuthConfigurationDataSources()

	var firstID string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             se28CheckOAuthConfigurationGone(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "name", name),
					resource.TestCheckResourceAttr(node, "endpoint_type", "githubenterprise"),
					resource.TestCheckResourceAttr(node, "url", "https://first.ghe.example.com"),
					resource.TestCheckResourceAttr(node, "client_id", "first-client-id"),
					resource.TestCheckResourceAttrSet(node, "created_by"),
					resource.TestCheckResourceAttrSet(node, "created_on"),
					resource.TestCheckResourceAttrWith(node, "id", func(v string) error { firstID = v; return nil }),
					se28CaptureOAuthConfigurationEvidence("acceptance-resource-serviceendpoint-oauth-configuration", node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				// The name is the only attribute the service updates in place.
				Config: renamedConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", renamed),
					resource.TestCheckResourceAttrWith(node, "id", func(v string) error {
						if v != firstID {
							return fmt.Errorf("a rename must update in place, but the ID changed from %s to %s", firstID, v)
						}
						return nil
					}),
					resource.TestCheckResourceAttrSet(node, "modified_on"),
					resource.TestCheckResourceAttrPair(dsByID, "id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "name", renamed),
					resource.TestCheckResourceAttr(dsByID, "endpoint_type", "githubenterprise"),
					resource.TestCheckResourceAttr(dsByID, "url", "https://first.ghe.example.com"),
					resource.TestCheckResourceAttr(dsByID, "client_id", "first-client-id"),
					resource.TestCheckResourceAttrPair(dsByID, "created_on", node, "created_on"),
					resource.TestCheckResourceAttrPair(dsByName, "id", node, "id"),
				),
			},
			{Config: renamedConfig, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				// The URL, client ID and client secret cannot be updated: they replace the configuration.
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "url", "https://second.ghe.example.com"),
					resource.TestCheckResourceAttr(node, "client_id", "second-client-id"),
					resource.TestCheckResourceAttrWith(node, "id", func(v string) error {
						if v == firstID {
							return fmt.Errorf("changing the client ID must replace the configuration, but the ID stayed %s", v)
						}
						return nil
					}),
					resource.TestCheckResourceAttrPair(dsByID, "client_id", node, "client_id"),
				),
			},
			{Config: replaced, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret"},
			},
		},
	})
}

// hclSvcEndpointOAuthConfiguration returns HCL for an OAuth configuration;
// prefix varies every value that can be updated.
func hclSvcEndpointOAuthConfiguration(name, prefix string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_oauth_configuration" "test" {
  name          = %[1]q
  endpoint_type = "githubenterprise"
  url           = "https://%[2]s.ghe.example.com"
  client_id     = "%[2]s-client-id"
  client_secret = "not-a-real-secret-%[2]s"
}
`, name, prefix)
}

func hclSvcEndpointOAuthConfigurationDataSources() string {
	return `
data "betterado_serviceendpoint_oauth_configuration" "by_id" {
  id = betterado_serviceendpoint_oauth_configuration.test.id
}

data "betterado_serviceendpoint_oauth_configuration" "by_name" {
  name = betterado_serviceendpoint_oauth_configuration.test.name
}
`
}

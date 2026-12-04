//go:build (all || data_serviceendpoint_github_enterprise) && !exclude_data_serviceendpoint_github_enterprise

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccServiceEndpointGitHubEnterprise_dataSource reads a GitHub Enterprise
// endpoint with non-default values by ID and by name.
func TestAccServiceEndpointGitHubEnterprise_dataSource(t *testing.T) {
	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_github_enterprise"
	node := resourceType + ".test"
	dsByID := "data." + resourceType + ".by_id"
	dsByName := "data." + resourceType + ".by_name"

	config := hclSvcEpGitHubEnterpriseBasicAuth(name, "ds-user", "ds-password", "ds description", true) +
		fmt.Sprintf(`
data %[1]q "by_id" {
  project_id          = %[2]s.project_id
  service_endpoint_id = %[2]s.id
}

data %[1]q "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = %[2]s.service_endpoint_name
}
`, resourceType, node)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(dsByID, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByID, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(dsByID, "url", "https://github.contoso.com"),
					resource.TestCheckResourceAttr(dsByID, "username", "ds-user"),
					resource.TestCheckResourceAttr(dsByID, "description", "ds description"),
					resource.TestCheckResourceAttr(dsByID, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(dsByID, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttrPair(dsByName, "service_endpoint_id", node, "id"),
					resource.TestCheckResourceAttr(dsByName, "url", "https://github.contoso.com"),
					resource.TestCheckResourceAttr(dsByName, "username", "ds-user"),
					resource.TestCheckResourceAttr(dsByName, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(dsByName, "description", "ds description"),
				),
			},
		},
	})
}

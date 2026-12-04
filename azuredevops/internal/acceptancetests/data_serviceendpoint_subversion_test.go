//go:build (all || data_serviceendpoint_subversion) && !exclude_data_serviceendpoint_subversion

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataServiceEndpointSubversion_byIDAndName reads a Subversion endpoint
// of the shared fixture project through the data source, by ID and by name, and
// compares every attribute with the resource.
func TestAccDataServiceEndpointSubversion_byIDAndName(t *testing.T) {
	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_subversion"
	node := resourceType + ".test"
	byID, byName := "data."+resourceType+".by_id", "data."+resourceType+".by_name"

	config := hclSvcEpSubversion(name, "svn://svn.example.com:3690/repo", "a description", true, "Data Realm", "data-user") + fmt.Sprintf(`
data %[1]q "by_id" {
  project_id          = %[2]s.project_id
  service_endpoint_id = %[2]s.id
}

data %[1]q "by_name" {
  project_id            = data.betterado_project.test.name
  service_endpoint_name = %[2]s.service_endpoint_name
}
`, resourceType, node)

	checks := []resource.TestCheckFunc{}
	for _, ds := range []string{byID, byName} {
		checks = append(
			checks,
			resource.TestCheckResourceAttrPair(ds, "service_endpoint_id", node, "id"),
			resource.TestCheckResourceAttr(ds, "service_endpoint_name", name),
			resource.TestCheckResourceAttr(ds, "url", "svn://svn.example.com:3690/repo"),
			resource.TestCheckResourceAttr(ds, "description", "a description"),
			resource.TestCheckResourceAttr(ds, "accept_untrusted_certs", "true"),
			resource.TestCheckResourceAttr(ds, "realm_name", "Data Realm"),
			resource.TestCheckResourceAttr(ds, "username", "data-user"),
			resource.TestCheckResourceAttr(ds, "authorization.scheme", "UsernamePassword"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{{
			Config: config,
			Check:  resource.ComposeTestCheckFunc(checks...),
		}},
	})
}

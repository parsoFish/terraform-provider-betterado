//go:build (all || data_serviceendpoint_python_download) && !exclude_data_serviceendpoint_python_download

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataServiceEndpointPythonDownload_byIDAndName reads a Python download
// endpoint of the shared fixture project through the data source, by ID and by
// name, and compares every attribute with the resource.
func TestAccDataServiceEndpointPythonDownload_byIDAndName(t *testing.T) {
	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_python_download"
	node := resourceType + ".test"
	byID, byName := "data."+resourceType+".by_id", "data."+resourceType+".by_name"

	config := hclSvcEpPythonDownload(name, "https://pypi.example.com/simple", "a description",
		`username = "data-user"
  password = "not-a-real-password"`) + fmt.Sprintf(`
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
			resource.TestCheckResourceAttr(ds, "url", "https://pypi.example.com/simple"),
			resource.TestCheckResourceAttr(ds, "description", "a description"),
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

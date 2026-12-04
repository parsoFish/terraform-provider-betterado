//go:build (all || data_connected_services) && !exclude_data_connected_services

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccConnectedServices_dataSource lists the connected services of the
// shared fixture project, unfiltered and by kind. The service has no delete
// route, so the test creates none: it asserts the list is served and the
// filters are accepted.
func TestAccConnectedServices_dataSource(t *testing.T) {
	all := "data.betterado_connected_services.all"
	custom := "data.betterado_connected_services.custom"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}

data "betterado_connected_services" "all" {
  project_id = data.betterado_project.fixture.id
}

data "betterado_connected_services" "custom" {
  project_id = data.betterado_project.fixture.id
  kind       = "custom"
}
`, SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrSet(all, "services.#"),
					resource.TestCheckResourceAttrSet(custom, "services.#"),
				),
			},
		},
	})
}

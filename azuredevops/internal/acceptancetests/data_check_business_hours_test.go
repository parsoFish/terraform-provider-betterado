//go:build (all || data_check_business_hours) && !exclude_data_check_business_hours

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source finds a check by its id and by the resource it is attached to, and both reads
// agree with the resource that created it.
func TestAccCheckBusinessHoursDataSource_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	checkName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	config := hclCheckBusinessHoursDataSource(projectID, serviceEndpointName, checkName)
	resourceNode := businessHoursResourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBusinessHoursDestroyed(businessHoursResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_id", "id", resourceNode, "id"),
					resource.TestCheckResourceAttr("data.betterado_check_business_hours.by_id", "display_name", checkName),
					resource.TestCheckResourceAttr("data.betterado_check_business_hours.by_id", "start_time", "05:30"),
					resource.TestCheckResourceAttr("data.betterado_check_business_hours.by_id", "end_time", "06:30"),
					resource.TestCheckResourceAttr("data.betterado_check_business_hours.by_id", "time_zone", "UTC"),
					resource.TestCheckResourceAttr("data.betterado_check_business_hours.by_id", "friday", "true"),
					resource.TestCheckResourceAttr("data.betterado_check_business_hours.by_id", "monday", "false"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_id", "target_resource_name", resourceNode, "target_resource_name"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_id", "created_by", resourceNode, "created_by"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_id", "created_on", resourceNode, "created_on"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_id", "check_type_name", resourceNode, "check_type_name"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_id", "version", resourceNode, "version"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_target", "id", resourceNode, "id"),
					resource.TestCheckResourceAttrPair("data.betterado_check_business_hours.by_target", "display_name", resourceNode, "display_name"),
				),
			},
		},
	})
}

// A check that does not exist is an error, not an empty result.
func TestAccCheckBusinessHoursDataSource_notFound(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_check_business_hours" "missing" {
  project_id = %q
  id         = "2147483000"
}`, projectID),
				ExpectError: regexp.MustCompile(`not found|Error reading business hours check`),
			},
		},
	})
}

func hclCheckBusinessHoursDataSource(projectID, serviceEndpointName, checkName string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = "%[2]s"
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_business_hours" "test" {
  project_id           = %[1]q
  display_name         = "%[3]s"
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  time_zone            = "UTC"
  start_time           = "05:30"
  end_time             = "06:30"
  friday               = true
}

data "betterado_check_business_hours" "by_id" {
  project_id = %[1]q
  id         = betterado_check_business_hours.test.id
}

data "betterado_check_business_hours" "by_target" {
  project_id           = %[1]q
  target_resource_id   = betterado_check_business_hours.test.target_resource_id
  target_resource_type = betterado_check_business_hours.test.target_resource_type
}`, projectID, serviceEndpointName, checkName)
}

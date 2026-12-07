//go:build (all || data_check_exclusive_lock) && !exclude_data_check_exclusive_lock

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	dataCheckExclusiveLockResourceNode = "betterado_check_exclusive_lock.test"
	dataCheckExclusiveLockByIDNode     = "data.betterado_check_exclusive_lock.by_id"
	dataCheckExclusiveLockByTargetNode = "data.betterado_check_exclusive_lock.by_target"
)

var dataCheckExclusiveLockMirroredAttributes = []string{
	"id", "project_id", "target_resource_id", "target_resource_type", "target_resource_name", "check_type_name",
	"timeout", "lock_behavior", "version", "created_by", "created_on", "modified_by", "modified_on",
}

func TestAccDataCheckExclusiveLock_byIDAndByTarget(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	serviceEndpointName := testutils.GenerateResourceName()

	checks := []resource.TestCheckFunc{}
	for _, node := range []string{dataCheckExclusiveLockByIDNode, dataCheckExclusiveLockByTargetNode} {
		for _, attr := range dataCheckExclusiveLockMirroredAttributes {
			checks = append(checks, resource.TestCheckResourceAttrPair(node, attr, dataCheckExclusiveLockResourceNode, attr))
		}
		checks = append(
			checks,
			resource.TestCheckResourceAttr(node, "target_resource_type", "endpoint"),
			resource.TestCheckResourceAttr(node, "timeout", "21600"),
			resource.TestCheckResourceAttr(node, "lock_behavior", "runLatest"),
			resource.TestCheckResourceAttrSet(node, "created_on"),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkExclusiveLockDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataCheckExclusiveLock(projectID, serviceEndpointName),
				Check:  resource.ComposeTestCheckFunc(checks...),
			},
		},
	})
}

func hclDataCheckExclusiveLock(projectID, serviceEndpointName string) string {
	return fmt.Sprintf(`
resource "betterado_serviceendpoint_generic" "test" {
  project_id            = %[1]q
  service_endpoint_name = %[2]q
  description           = "test"
  server_url            = "https://test/"
  username              = "test"
  password              = "test"
}

resource "betterado_check_exclusive_lock" "test" {
  project_id           = %[1]q
  target_resource_id   = betterado_serviceendpoint_generic.test.id
  target_resource_type = "endpoint"
  timeout              = 21600
  lock_behavior        = "runLatest"
}

data "betterado_check_exclusive_lock" "by_id" {
  project_id = betterado_check_exclusive_lock.test.project_id
  id         = betterado_check_exclusive_lock.test.id
}

data "betterado_check_exclusive_lock" "by_target" {
  project_id           = betterado_check_exclusive_lock.test.project_id
  target_resource_id   = betterado_check_exclusive_lock.test.target_resource_id
  target_resource_type = betterado_check_exclusive_lock.test.target_resource_type
}`, projectID, serviceEndpointName)
}

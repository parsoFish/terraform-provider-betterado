//go:build (all || data_check_approval) && !exclude_data_check_approval

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccCheckApprovalDataSource reads an approval check by its id and by the
// environment it is placed on, and compares both with the resource.
func TestAccCheckApprovalDataSource(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	environmentName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	groupName2 := testutils.GenerateResourceName()

	resourceNode := "betterado_check_approval.test"
	byID := "data.betterado_check_approval.by_id"
	byTarget := "data.betterado_check_approval.by_target"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             approvalCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclCheckApprovalDataSource(projectID, environmentName, groupName, groupName2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", resourceNode, "id"),
					resource.TestCheckResourceAttrPair(byID, "target_resource_id", resourceNode, "target_resource_id"),
					resource.TestCheckResourceAttr(byID, "target_resource_type", "environment"),
					resource.TestCheckResourceAttr(byID, "target_resource_name", environmentName),
					resource.TestCheckResourceAttr(byID, "check_type_name", "Approval"),
					resource.TestCheckResourceAttr(byID, "execution_order", "inSequence"),
					resource.TestCheckResourceAttr(byID, "approvers.#", "1"),
					resource.TestCheckResourceAttr(byID, "blocked_approvers.#", "1"),
					resource.TestCheckResourceAttr(byID, "instructions", "sign off"),
					resource.TestCheckResourceAttr(byID, "timeout", "1000"),
					resource.TestCheckResourceAttrSet(byID, "created_by"),
					resource.TestCheckResourceAttrSet(byID, "created_on"),
					resource.TestCheckResourceAttrSet(byID, "modified_on"),
					resource.TestCheckResourceAttrPair(byTarget, "id", resourceNode, "id"),
					resource.TestCheckResourceAttrPair(byTarget, "approvers.0", resourceNode, "approvers.0"),
					resource.TestCheckResourceAttrPair(byTarget, "version", resourceNode, "version"),
				),
			},
		},
	})
}

func hclCheckApprovalDataSource(projectID string, environmentName string, groupName string, groupName2 string) string {
	return fmt.Sprintf(`
resource "betterado_environment" "test" {
  project_id = %q
  name       = "%s"
}

resource "betterado_group" "test" {
  display_name = "%s"
}

resource "betterado_group" "blocked" {
  display_name = "%s"
}

resource "betterado_check_approval" "test" {
  project_id           = %q
  target_resource_id   = betterado_environment.test.id
  target_resource_type = "environment"
  approvers            = [betterado_group.test.origin_id]
  blocked_approvers    = [betterado_group.blocked.origin_id]
  execution_order      = "inSequence"
  instructions         = "sign off"
  timeout              = 1000
}

data "betterado_check_approval" "by_id" {
  project_id = betterado_check_approval.test.project_id
  id         = betterado_check_approval.test.id
}

data "betterado_check_approval" "by_target" {
  project_id           = betterado_check_approval.test.project_id
  target_resource_type = "environment"
  target_resource_id   = betterado_environment.test.id
}
`, projectID, environmentName, groupName, groupName2, projectID)
}

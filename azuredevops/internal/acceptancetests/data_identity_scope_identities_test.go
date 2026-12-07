//go:build (all || data_identity_scope_identities) && !exclude_data_identity_scope_identities

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccIdentityScopeIdentitiesDataSource_basic lists the identities of the
// shared project scope and asserts that a group created for the test, and a
// built-in project group, are among them with the values the API holds.
func TestAccIdentityScopeIdentitiesDataSource_basic(t *testing.T) {
	const (
		node  = "data.betterado_identity_scope_identities.test"
		group = "betterado_group.test"
	)
	groupName := testutils.GenerateResourceName()
	config := hclIdentityScopeIdentities(groupName)
	projectGroup := func(name string) string { return fmt.Sprintf("[%s]\\%s", SharedFixtureProjectName, name) }

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "scope_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(node, "query_membership", "None"),
					resource.TestCheckResourceAttr(node, "properties", "*"),
					resource.TestCheckResourceAttrSet(node, "identities.#"),
					// the group made for the test, with its origin id as identity id
					resource.TestCheckTypeSetElemNestedAttrs(node, "identities.*", map[string]string{
						"display_name":           projectGroup(groupName),
						"is_container":           "true",
						"properties.ScopeName":   SharedFixtureProjectName,
						"properties.Account":     groupName,
						"properties.SpecialType": "Generic",
					}),
					resource.TestCheckTypeSetElemAttrPair(node, "identities.*.id", group, "origin_id"),
					// a built-in project group
					resource.TestCheckTypeSetElemNestedAttrs(node, "identities.*", map[string]string{
						"display_name": projectGroup("Project Valid Users"),
						"is_container": "true",
					}),
					identityAccCaptureEvidence("acceptance-data-identity-scope-identities", group),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclIdentityScopeIdentities(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_group" "test" {
  scope        = data.betterado_project.project.id
  display_name = %[2]q
}

data "betterado_identity_scope_identities" "test" {
  scope_id         = data.betterado_project.project.id
  query_membership = "None"
  properties       = "*"
  depends_on       = [betterado_group.test]
}
`, SharedFixtureProjectName, groupName)
}

//go:build (all || data_feed_global_permissions) && !exclude_data_feed_global_permissions

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedGlobalPermissionsDataSource_lists lists the organisation-wide feed
// roles and finds the feedCreator row of a group the test grants it to, next to
// the rows the organisation already has.
func TestAccFeedGlobalPermissionsDataSource_lists(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	cfg := feedGlobalPermissionTestConfig(groupName, "feedCreator") + `
data "betterado_feed_global_permissions" "test" {
  depends_on = [betterado_feed_global_permission.test]
}
`
	const ds = "data.betterado_feed_global_permissions.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedGlobalPermissionDestroyed,
		Steps: []resource.TestStep{
			// The service lists a role grant a moment after it is written, so
			// the grant is applied on its own first and the data source is added
			// in the next step.
			{Config: feedGlobalPermissionTestConfig(groupName, "feedCreator")},
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "feed-global-permissions"),
					func(s *terraform.State) error {
						attrs := s.RootModule().Resources[ds].Primary.Attributes
						want := s.RootModule().Resources["betterado_feed_global_permission.test"].Primary.Attributes["identity_id"]
						n, err := strconv.Atoi(attrs["permissions.#"])
						if err != nil || n < 1 {
							return fmt.Errorf("permissions.# = %q, want at least the group's row", attrs["permissions.#"])
						}
						for i := 0; i < n; i++ {
							p := fmt.Sprintf("permissions.%d.", i)
							if attrs[p+"role"] == "" || attrs[p+"identity_descriptor"] == "" {
								return fmt.Errorf("row %d has an empty role or descriptor", i)
							}
							if attrs[p+"identity_id"] == want {
								if attrs[p+"role"] != "feedCreator" {
									return fmt.Errorf("the group's row has role %q, want feedCreator", attrs[p+"role"])
								}
								return nil
							}
						}
						return fmt.Errorf("no row of the %d lists identity %s", n, want)
					},
				),
			},
		},
	})
}

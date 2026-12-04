//go:build (all || data_feed_package_upstreaming_behavior) && !exclude_data_feed_package_upstreaming_behavior

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedPackageUpstreamingBehaviorDataSource_reads reads the behaviour of a
// package the resource set to allowExternalVersions and of packages the service
// has no setting for, which read as auto, for the npm and Cargo routes.
func TestAccFeedPackageUpstreamingBehaviorDataSource_reads(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	set := "pkg-" + feedUpstreamingPackageSuffix()
	unset := "unset-" + feedUpstreamingPackageSuffix()
	cfg := feedUpstreamingConfig(feedName, "npm", set, "allowExternalVersions") + fmt.Sprintf(`
data "betterado_feed_package_upstreaming_behavior" "set" {
  feed_id      = betterado_feed.test.id
  project_id   = data.betterado_project.test.id
  protocol     = "npm"
  package_name = betterado_feed_package_upstreaming_behavior.test.package_name

  # The package name is known at plan time: without this the read would run before the resource is applied.
  depends_on = [betterado_feed_package_upstreaming_behavior.test]
}

data "betterado_feed_package_upstreaming_behavior" "unset_npm" {
  feed_id      = betterado_feed.test.id
  project_id   = data.betterado_project.test.id
  protocol     = "npm"
  package_name = %[1]q
}

data "betterado_feed_package_upstreaming_behavior" "unset_cargo" {
  feed_id      = betterado_feed.test.id
  project_id   = data.betterado_project.test.id
  protocol     = "cargo"
  package_name = %[1]q
}
`, unset)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.betterado_feed_package_upstreaming_behavior.set", "versions_from_external_upstreams", "allowExternalVersions"),
					resource.TestCheckResourceAttrSet("data.betterado_feed_package_upstreaming_behavior.set", "id"),
					resource.TestCheckResourceAttr("data.betterado_feed_package_upstreaming_behavior.unset_npm", "versions_from_external_upstreams", "auto"),
					resource.TestCheckResourceAttr("data.betterado_feed_package_upstreaming_behavior.unset_cargo", "versions_from_external_upstreams", "auto"),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

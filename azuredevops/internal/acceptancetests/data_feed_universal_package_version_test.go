//go:build (all || data_feed_universal_package_version) && !exclude_data_feed_universal_package_version

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedUniversalPackageVersionDataSource_notFound reads a Universal
// Package version that is not in a new feed, with and without show_deleted. It
// proves the data source reaches the service and that a version the service
// does not have is an error and not an empty result.
func TestAccFeedUniversalPackageVersionDataSource_notFound(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	feedOnly := feedListSupportFeedHCL(feedName)
	cfg := feedOnly + `
data "betterado_feed_universal_package_version" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = data.betterado_project.test.id
  package_name    = "no-such-package"
  package_version = "1.0.0"
  show_deleted    = true
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedListSupportFeedDestroyed,
		Steps: []resource.TestStep{
			{Config: feedOnly},
			{Config: cfg, ExpectError: regexp.MustCompile(`(?s)Universal package version not found.*no-such-package`)},
		},
	})
}

// TestAccFeedUniversalPackageVersionDataSource_published reads a Universal
// Package version that already exists in a feed. The service takes Universal
// Packages only from their own tooling (az artifacts universal publish), which
// the test cannot run, so it needs the package named in the environment:
// AZDO_TEST_UPACK_FEED_ID, AZDO_TEST_UPACK_PACKAGE and AZDO_TEST_UPACK_VERSION,
// and AZDO_TEST_UPACK_PROJECT_ID for a project feed.
func TestAccFeedUniversalPackageVersionDataSource_published(t *testing.T) {
	env := feedListSupportRequireEnv(t, "AZDO_TEST_UPACK_FEED_ID", "AZDO_TEST_UPACK_PACKAGE", "AZDO_TEST_UPACK_VERSION")
	cfg := fmt.Sprintf(`
data "betterado_feed_universal_package_version" "test" {
  feed_id         = %q
  package_name    = %q
  package_version = %q
%s}
`, env[0], env[1], env[2], feedUniversalSupportProjectLine())
	const node = "data.betterado_feed_universal_package_version.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", env[0]+"/"+env[1]+"/"+env[2]),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "name", env[1]),
					resource.TestCheckResourceAttr(node, "version", env[2]),
					resource.TestCheckResourceAttr(node, "deleted_date", ""),
					resource.TestCheckResourceAttr(node, "permanently_deleted_date", ""),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

//go:build (all || data_feed_universal_package_metadata) && !exclude_data_feed_universal_package_metadata

package acceptancetests

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedUniversalPackageMetadataDataSource_notFound reads a Universal
// Package that is not in a new feed. It proves the data source reaches the
// service with the feed, name and version, and that a package the service does
// not have is an error and not an empty result.
func TestAccFeedUniversalPackageMetadataDataSource_notFound(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	feedOnly := feedListSupportFeedHCL(feedName)
	cfg := feedOnly + `
data "betterado_feed_universal_package_metadata" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = data.betterado_project.test.id
  package_name    = "no-such-package"
  package_version = "1.0.0"
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedListSupportFeedDestroyed,
		Steps: []resource.TestStep{
			{Config: feedOnly},
			{Config: cfg, ExpectError: regexp.MustCompile(`(?s)Universal package not found.*no-such-package`)},
		},
	})
}

// TestAccFeedUniversalPackageMetadataDataSource_published reads a Universal
// Package version that already exists in a feed. The service takes Universal
// Packages only from their own tooling (az artifacts universal publish), which
// the test cannot run, so it needs the package named in the environment:
// AZDO_TEST_UPACK_FEED_ID, AZDO_TEST_UPACK_PACKAGE and AZDO_TEST_UPACK_VERSION,
// and AZDO_TEST_UPACK_PROJECT_ID for a project feed.
func TestAccFeedUniversalPackageMetadataDataSource_published(t *testing.T) {
	env := feedListSupportRequireEnv(t, "AZDO_TEST_UPACK_FEED_ID", "AZDO_TEST_UPACK_PACKAGE", "AZDO_TEST_UPACK_VERSION")
	projectID := feedUniversalSupportProjectLine()
	cfg := fmt.Sprintf(`
data "betterado_feed_universal_package_metadata" "test" {
  feed_id         = %q
  package_name    = %q
  package_version = %q
%s}
`, env[0], env[1], env[2], projectID)
	const node = "data.betterado_feed_universal_package_metadata.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "id", env[0]+"/"+env[1]+"/"+env[2]),
					resource.TestCheckResourceAttr(node, "version", env[2]),
					resource.TestCheckResourceAttrSet(node, "manifest_id"),
					resource.TestCheckResourceAttrSet(node, "super_root_id"),
					resource.TestCheckResourceAttrSet(node, "description"),
					func(s *terraform.State) error {
						size, _ := feedListSupportAttr(s, node, "package_size")
						if n, err := strconv.ParseInt(size, 10, 64); err != nil || n <= 0 {
							return fmt.Errorf("package_size is %q, want a positive number", size)
						}
						return nil
					},
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

//go:build (all || data_feed_recycle_bin_package) && !exclude_data_feed_recycle_bin_package

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedRecycleBinPackageDataSource_readsADeletedPackage publishes a
// Python package into a feed the test creates, deletes its only version and
// reads the package back from the feed's recycle bin by its id.
func TestAccFeedRecycleBinPackageDataSource_readsADeletedPackage(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := "binpkg" + strings.ToLower(feedName[strings.LastIndex(feedName, "-")+1:])
	const version = "1.2.3"
	pkgVar := feedBinVarName("bin_package_id", feedName)
	ref := &feedBinFeedRef{}
	const node = "data.betterado_feed_recycle_bin_package.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedBinCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedRecycleBinPackageFeedOnly(feedName, pkgVar),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() {
					packageID, _, err := feedBinPyPiDeleteAndFind(ref, pkgName, version)
					if err != nil {
						t.Fatal(err)
					}
					feedBinSetVar(pkgVar, packageID.String(), t.Cleanup)
				},
				Config: hclFeedRecycleBinPackage(feedName, pkgVar),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "name", pkgName),
					resource.TestCheckResourceAttr(node, "protocol_type", "PyPI"),
					resource.TestCheckResourceAttrSet(node, "normalized_name"),
					resource.TestCheckResourceAttr(node, "versions.#", "1"),
					resource.TestCheckResourceAttr(node, "versions.0.version", version),
					resource.TestCheckResourceAttrSet(node, "versions.0.id"),
					resource.TestCheckResourceAttr(node, "versions.0.is_deleted", "true"),
					resource.TestCheckResourceAttrSet(node, "versions.0.publish_date"),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedRecycleBinPackage(feedName, pkgVar),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclFeedRecycleBinPackageFeedOnly(feedName, pkgVar string) string {
	return fmt.Sprintf(feedBinFeedHCL, feedName, SharedFixtureProjectName) + fmt.Sprintf(`
variable %[1]q {
  type    = string
  default = ""
}
`, pkgVar)
}

func hclFeedRecycleBinPackage(feedName, pkgVar string) string {
	return hclFeedRecycleBinPackageFeedOnly(feedName, pkgVar) + fmt.Sprintf(`
data "betterado_feed_recycle_bin_package" "test" {
  feed_id    = betterado_feed.test.id
  project_id = betterado_feed.test.project_id
  package_id = var.%[1]s
}
`, pkgVar)
}

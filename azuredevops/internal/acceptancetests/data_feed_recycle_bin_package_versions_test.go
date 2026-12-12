//go:build (all || data_feed_recycle_bin_package_versions) && !exclude_data_feed_recycle_bin_package_versions

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedRecycleBinPackageVersionsDataSource_listsDeletedVersions publishes
// a Python package into a feed the test creates, deletes its version and lists
// the package's deleted versions from the recycle bin.
func TestAccFeedRecycleBinPackageVersionsDataSource_listsDeletedVersions(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := "binvers" + strings.ToLower(feedName[strings.LastIndex(feedName, "-")+1:])
	const version = "1.2.3"
	pkgVar := feedBinVarName("bin_package_id", feedName)
	ref := &feedBinFeedRef{}
	const node = "data.betterado_feed_recycle_bin_package_versions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedBinCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedRecycleBinPackageVersionsFeedOnly(feedName, pkgVar),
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
				Config: hclFeedRecycleBinPackageVersions(feedName, pkgVar),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "versions.#", "1"),
					resource.TestCheckResourceAttrSet(node, "versions.0.id"),
					resource.TestCheckResourceAttr(node, "versions.0.version", version),
					resource.TestCheckResourceAttr(node, "versions.0.is_deleted", "true"),
					resource.TestCheckResourceAttrSet(node, "versions.0.deleted_date"),
					resource.TestCheckResourceAttrSet(node, "versions.0.scheduled_permanent_delete_date"),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedRecycleBinPackageVersions(feedName, pkgVar),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclFeedRecycleBinPackageVersionsFeedOnly(feedName, pkgVar string) string {
	return fmt.Sprintf(feedBinFeedHCL, feedName, SharedFixtureProjectName) + fmt.Sprintf(`
variable %[1]q {
  type    = string
  default = ""
}
`, pkgVar)
}

func hclFeedRecycleBinPackageVersions(feedName, pkgVar string) string {
	return hclFeedRecycleBinPackageVersionsFeedOnly(feedName, pkgVar) + fmt.Sprintf(`
data "betterado_feed_recycle_bin_package_versions" "test" {
  feed_id    = betterado_feed.test.id
  project_id = betterado_feed.test.project_id
  package_id = var.%[1]s
}
`, pkgVar)
}

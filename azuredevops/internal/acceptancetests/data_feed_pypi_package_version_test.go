//go:build (all || data_feed_pypi_package_version) && !exclude_data_feed_pypi_package_version

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedPyPiPackageVersionDataSource_readsPublishedThenDeleted publishes a
// Python package into a feed the test creates and reads the version through the
// data source: the package id is set and it carries no deletion dates and no
// upstream source chain. It then deletes the version and reads it again with
// show_deleted: the deletion date is set, the permanent deletion date is not.
func TestAccFeedPyPiPackageVersionDataSource_readsPublishedThenDeleted(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := "pypiver" + strings.ToLower(feedName[strings.LastIndex(feedName, "-")+1:])
	const version = "1.2.3"
	ref := &feedBinFeedRef{}
	const node = "data.betterado_feed_pypi_package_version.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedBinCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(feedBinFeedHCL, feedName, SharedFixtureProjectName),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() {
					if err := feedBinPyPiPush(ref, pkgName, version); err != nil {
						t.Fatalf("publishing %s %s: %v", pkgName, version, err)
					}
					if err := feedBinWait(pkgName+" published", func() error {
						_, getErr := feedBinPyPiGet(ref, pkgName, version, false)
						return getErr
					}); err != nil {
						t.Fatal(err)
					}
				},
				Config: hclFeedPyPiPackageVersion(feedName, pkgName, version, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "package_name", pkgName),
					resource.TestCheckResourceAttr(node, "package_version", version),
					resource.TestCheckNoResourceAttr(node, "deleted_date"),
					resource.TestCheckNoResourceAttr(node, "permanently_deleted_date"),
					resource.TestCheckResourceAttr(node, "source_chain.#", "0"),
					captureFeedPyPiPackageVersionEvidence(ref, pkgName, version),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedPyPiPackageVersion(feedName, pkgName, version, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// The version is deleted: it is only readable with show_deleted.
			{
				PreConfig: func() {
					if err := feedBinPyPiDelete(ref, pkgName, version); err != nil {
						t.Fatalf("deleting %s %s: %v", pkgName, version, err)
					}
					if err := feedBinWait(pkgName+" deleted", func() error {
						got, getErr := feedBinPyPiGet(ref, pkgName, version, true)
						if getErr != nil {
							return getErr
						}
						if got.DeletedDate == nil {
							return fmt.Errorf("the service still reports no deletion date")
						}
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				},
				Config: hclFeedPyPiPackageVersion(feedName, pkgName, version, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "show_deleted", "true"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttrSet(node, "deleted_date"),
					resource.TestCheckNoResourceAttr(node, "permanently_deleted_date"),
				),
			},
		},
	})
}

// captureFeedPyPiPackageVersionEvidence does a real GET of the version and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedPyPiPackageVersionEvidence(ref *feedBinFeedRef, name, version string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		pkg, err := feedBinPyPiGet(ref, name, version, false)
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		pkgsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://pkgs.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-pypi-package-version",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/pypi/packages/%s/versions/%s?api-version=7.1-preview.1", pkgsURL, projectID, feedID, name, version), pkg)
		return nil
	}
}

func hclFeedPyPiPackageVersion(feedName, pkgName, version string, showDeleted bool) string {
	return fmt.Sprintf(feedBinFeedHCL, feedName, SharedFixtureProjectName) + fmt.Sprintf(`
data "betterado_feed_pypi_package_version" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = betterado_feed.test.project_id
  package_name    = %[1]q
  package_version = %[2]q
  show_deleted    = %[3]t
}
`, pkgName, version, showDeleted)
}

//go:build (all || data_feed_recycle_bin_package_versions) && !exclude_data_feed_recycle_bin_package_versions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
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
					captureFeedRecycleBinPackageVersionsEvidence(ref, node),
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

// captureFeedRecycleBinPackageVersionsEvidence does a real GET of the versions
// and persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedRecycleBinPackageVersionsEvidence(ref *feedBinFeedRef, node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		packageID, err := uuid.Parse(rs.Primary.Attributes["package_id"])
		if err != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		got, err := clients.FeedClient.GetRecycleBinPackageVersions(context.Background(), feedapi.GetRecycleBinPackageVersionsArgs{
			FeedId: &feedID, Project: feedBinNilIfEmpty(projectID), PackageId: &packageID,
		})
		if err != nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-recycle-bin-package-versions",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/RecycleBin/packages/%s/versions?api-version=7.1-preview.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, feedID, packageID), got)
		return nil
	}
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

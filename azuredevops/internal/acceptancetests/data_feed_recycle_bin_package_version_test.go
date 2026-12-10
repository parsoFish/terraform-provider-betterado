//go:build (all || data_feed_recycle_bin_package_version) && !exclude_data_feed_recycle_bin_package_version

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

// TestAccFeedRecycleBinPackageVersionDataSource_readsADeletedVersion publishes
// a Python package into a feed the test creates, deletes the version and reads
// it back from the recycle bin by package and version id: it is flagged
// deleted, has a deletion date and is scheduled for permanent deletion.
func TestAccFeedRecycleBinPackageVersionDataSource_readsADeletedVersion(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := "binver" + strings.ToLower(feedName[strings.LastIndex(feedName, "-")+1:])
	const version = "1.2.3"
	pkgVar := feedBinVarName("bin_package_id", feedName)
	verVar := feedBinVarName("bin_version_id", feedName)
	ref := &feedBinFeedRef{}
	const node = "data.betterado_feed_recycle_bin_package_version.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedBinCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedRecycleBinPackageVersionFeedOnly(feedName, pkgVar, verVar),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() {
					packageID, versionID, err := feedBinPyPiDeleteAndFind(ref, pkgName, version)
					if err != nil {
						t.Fatal(err)
					}
					feedBinSetVar(pkgVar, packageID.String(), t.Cleanup)
					feedBinSetVar(verVar, versionID.String(), t.Cleanup)
				},
				Config: hclFeedRecycleBinPackageVersion(feedName, pkgVar, verVar),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttrSet(node, "package_version_id"),
					resource.TestCheckResourceAttr(node, "version", version),
					resource.TestCheckResourceAttr(node, "is_deleted", "true"),
					resource.TestCheckResourceAttrSet(node, "publish_date"),
					resource.TestCheckResourceAttrSet(node, "deleted_date"),
					resource.TestCheckResourceAttrSet(node, "scheduled_permanent_delete_date"),
					resource.TestCheckResourceAttr(node, "source_chain.#", "0"),
					captureFeedRecycleBinPackageVersionEvidence(ref, node),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedRecycleBinPackageVersion(feedName, pkgVar, verVar),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// captureFeedRecycleBinPackageVersionEvidence does a real GET of the version and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedRecycleBinPackageVersionEvidence(ref *feedBinFeedRef, node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		packageID, pErr := uuid.Parse(rs.Primary.Attributes["package_id"])
		versionID, vErr := uuid.Parse(rs.Primary.Attributes["package_version_id"])
		if pErr != nil || vErr != nil {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		got, err := clients.FeedClient.GetRecycleBinPackageVersion(context.Background(), feedapi.GetRecycleBinPackageVersionArgs{
			FeedId: &feedID, Project: feedBinNilIfEmpty(projectID), PackageId: &packageID, PackageVersionId: &versionID,
		})
		if err != nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-recycle-bin-package-version",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/RecycleBin/packages/%s/versions/%s?api-version=7.1-preview.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, feedID, packageID, versionID), got)
		return nil
	}
}

func hclFeedRecycleBinPackageVersionFeedOnly(feedName, pkgVar, verVar string) string {
	return fmt.Sprintf(feedBinFeedHCL, feedName, SharedFixtureProjectName) + fmt.Sprintf(`
variable %[1]q {
  type    = string
  default = ""
}

variable %[2]q {
  type    = string
  default = ""
}
`, pkgVar, verVar)
}

func hclFeedRecycleBinPackageVersion(feedName, pkgVar, verVar string) string {
	return hclFeedRecycleBinPackageVersionFeedOnly(feedName, pkgVar, verVar) + fmt.Sprintf(`
data "betterado_feed_recycle_bin_package_version" "test" {
  feed_id            = betterado_feed.test.id
  project_id         = betterado_feed.test.project_id
  package_id         = var.%[1]s
  package_version_id = var.%[2]s
}
`, pkgVar, verVar)
}

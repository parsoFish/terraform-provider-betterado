//go:build (all || data_feed_package_version) && !exclude_data_feed_package_version

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedPackageVersionDataSource_byVersionAndID reads one version of an npm
// package by its version string and by its id.
func TestAccFeedPackageVersionDataSource_byVersionAndID(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "npm", name: feedPackageStateName(testutils.GenerateResourceName()), versions: []string{"1.0.0", "2.0.0"}}
	byVersion := "data.betterado_feed_package_version.by_version"
	byID := "data.betterado_feed_package_version.by_id"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageVersionData(feedName, ""),
				Check:  checkFeedPackageStatePushed("betterado_feed.test", pkg),
			},
			{
				Config: hclFeedPackageVersionData(feedName, pkg.name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byVersion, "version", "2.0.0"),
					resource.TestCheckResourceAttrSet(byVersion, "package_version_id"),
					resource.TestCheckResourceAttrPair(byVersion, "id", byVersion, "package_version_id"),
					resource.TestCheckResourceAttr(byVersion, "is_latest", "true"),
					resource.TestCheckResourceAttr(byVersion, "is_deleted", "false"),
					resource.TestCheckResourceAttrSet(byVersion, "publish_date"),
					resource.TestCheckResourceAttr(byVersion, "other_versions.#", "2"),
					resource.TestCheckResourceAttrSet(byVersion, "protocol_metadata_json"),
					resource.TestCheckResourceAttrPair(byID, "version", byVersion, "version"),
					resource.TestCheckResourceAttrPair(byID, "package_version_id", byVersion, "package_version_id"),
					resource.TestCheckResourceAttrPair(byID, "normalized_version", byVersion, "normalized_version"),
					checkFeedPackageVersionDataLive(byVersion),
				),
			},
		},
	})
}

func checkFeedPackageVersionDataLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		a := res.Primary.Attributes
		feedID, packageID, versionID := a["feed_id"], a["package_id"], a["package_version_id"]
		projectID := a["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		got, err := clients.FeedClient.GetPackageVersion(context.Background(), feedapi.GetPackageVersionArgs{
			FeedId: &feedID, Project: nilIfEmptyStr(projectID), PackageId: &packageID, PackageVersionId: &versionID,
		})
		if err != nil {
			return fmt.Errorf("reading version %s of package %s: %v", versionID, packageID, err)
		}
		if got == nil || got.Version == nil || *got.Version != a["version"] {
			return fmt.Errorf("the API reports version %v, the data source %s", got, a["version"])
		}
		url := fmt.Sprintf("%s/_apis/packaging/feeds/%s/packages/%s/versions/%s?api-version=7.1-preview.1", feedPackageStateOrgURL(), feedID, packageID, versionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-package-version", url, got)
		return nil
	}
}

func hclFeedPackageVersionData(feedName, pkgName string) string {
	feed := fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q

  features {
    permanent_delete = true
  }
}
`, feedName)
	if pkgName == "" {
		return feed
	}
	return feed + fmt.Sprintf(`
data "betterado_feed_packages" "test" {
  feed_id            = betterado_feed.test.id
  protocol_type      = "npm"
  package_name_query = %[1]q
}

data "betterado_feed_package_version" "by_version" {
  feed_id    = betterado_feed.test.id
  package_id = data.betterado_feed_packages.test.packages[0].id
  version    = "2.0.0"
}

data "betterado_feed_package_version" "by_id" {
  feed_id            = betterado_feed.test.id
  package_id         = data.betterado_feed_packages.test.packages[0].id
  package_version_id = data.betterado_feed_package_version.by_version.package_version_id
}
`, pkgName)
}

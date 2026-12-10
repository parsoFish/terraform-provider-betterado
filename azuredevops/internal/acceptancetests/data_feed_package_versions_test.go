//go:build (all || data_feed_package_versions) && !exclude_data_feed_package_versions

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

// TestAccFeedPackageVersionsDataSource_npm lists the versions of an npm
// package that carries two versions, the package id coming from
// betterado_feed_packages.
func TestAccFeedPackageVersionsDataSource_npm(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "npm", name: feedPackageStateName(testutils.GenerateResourceName()), versions: []string{"1.0.0", "2.0.0"}}
	tfNode := "data.betterado_feed_package_versions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageVersionsData(feedName, ""),
				Check:  checkFeedPackageStatePushed("betterado_feed.test", pkg),
			},
			{
				Config: hclFeedPackageVersionsData(feedName, pkg.name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "package_id", "data.betterado_feed_packages.test", "packages.0.id"),
					resource.TestCheckResourceAttr(tfNode, "versions.#", "2"),
					resource.TestCheckResourceAttrSet(tfNode, "versions.0.id"),
					resource.TestCheckResourceAttrSet(tfNode, "versions.0.version"),
					resource.TestCheckResourceAttrSet(tfNode, "versions.0.normalized_version"),
					resource.TestCheckResourceAttrSet(tfNode, "versions.0.publish_date"),
					resource.TestCheckResourceAttr(tfNode, "versions.0.is_deleted", "false"),
					resource.TestCheckResourceAttr(tfNode, "versions.0.views.#", "1"),
					checkFeedPackageVersionsDataLive(tfNode, 2),
				),
			},
		},
	})
}

func checkFeedPackageVersionsDataLive(tfNode string, wantCount int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		feedID, packageID := res.Primary.Attributes["feed_id"], res.Primary.Attributes["package_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		got, err := clients.FeedClient.GetPackageVersions(context.Background(), feedapi.GetPackageVersionsArgs{FeedId: &feedID, PackageId: &packageID})
		if err != nil {
			return fmt.Errorf("listing versions of package %s: %v", packageID, err)
		}
		if got == nil || len(*got) != wantCount {
			return fmt.Errorf("the API lists %v versions, want %d", got, wantCount)
		}
		url := fmt.Sprintf("%s/_apis/packaging/feeds/%s/packages/%s/versions?api-version=7.1-preview.1", feedPackageStateOrgURL(), feedID, packageID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-package-versions", url, got)
		return nil
	}
}

func hclFeedPackageVersionsData(feedName, pkgName string) string {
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

data "betterado_feed_package_versions" "test" {
  feed_id    = betterado_feed.test.id
  package_id = data.betterado_feed_packages.test.packages[0].id
}
`, pkgName)
}

//go:build (all || data_feed_packages) && !exclude_data_feed_packages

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

// TestAccFeedPackagesDataSource_npm publishes two versions of an npm package and
// lists the feed's packages: filtered by type and name, with every version and
// with only the latest.
func TestAccFeedPackagesDataSource_npm(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "npm", name: feedPackageStateName(testutils.GenerateResourceName()), versions: []string{"1.0.0", "2.0.0"}}
	all := "data.betterado_feed_packages.all"
	latest := "data.betterado_feed_packages.latest"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackagesData(feedName, ""),
				Check:  checkFeedPackageStatePushed("betterado_feed.test", pkg),
			},
			{
				Config: hclFeedPackagesData(feedName, pkg.name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(all, "id"),
					resource.TestCheckResourceAttr(all, "packages.#", "1"),
					resource.TestCheckResourceAttr(all, "packages.0.name", pkg.name),
					resource.TestCheckResourceAttr(all, "packages.0.protocol_type", "Npm"),
					resource.TestCheckResourceAttrSet(all, "packages.0.id"),
					resource.TestCheckResourceAttr(all, "packages.0.versions.#", "2"),
					resource.TestCheckResourceAttrSet(all, "packages.0.versions.0.id"),
					resource.TestCheckResourceAttrSet(all, "packages.0.versions.0.version"),
					resource.TestCheckResourceAttrSet(all, "packages.0.versions.0.publish_date"),
					resource.TestCheckResourceAttr(latest, "packages.#", "1"),
					resource.TestCheckResourceAttr(latest, "packages.0.versions.#", "1"),
					resource.TestCheckResourceAttr(latest, "packages.0.versions.0.version", "2.0.0"),
					resource.TestCheckResourceAttr(latest, "packages.0.versions.0.is_latest", "true"),
					checkFeedPackagesDataLive(all, "npm", pkg.name),
				),
			},
		},
	})
}

func checkFeedPackagesDataLive(tfNode, protocol, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		feedID := res.Primary.Attributes["feed_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		got, err := clients.FeedClient.GetPackages(context.Background(), feedapi.GetPackagesArgs{
			FeedId: &feedID, ProtocolType: &protocol, PackageNameQuery: &name, IncludeAllVersions: feedPackageStateBoolPtr(true),
		})
		if err != nil {
			return fmt.Errorf("listing packages of feed %s: %v", feedID, err)
		}
		if got == nil || len(*got) != 1 || (*got)[0].Id == nil {
			return fmt.Errorf("the API lists %v for %s, want exactly one package", got, name)
		}
		if want := (*got)[0].Id.String(); res.Primary.Attributes["packages.0.id"] != want {
			return fmt.Errorf("packages.0.id = %s, the API reports %s", res.Primary.Attributes["packages.0.id"], want)
		}
		url := fmt.Sprintf("%s/_apis/packaging/feeds/%s/packages?protocolType=%s&packageNameQuery=%s&api-version=7.1-preview.1", feedPackageStateOrgURL(), feedID, protocol, name)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-packages", url, got)
		return nil
	}
}

func hclFeedPackagesData(feedName, pkgName string) string {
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
data "betterado_feed_packages" "all" {
  feed_id              = betterado_feed.test.id
  protocol_type        = "npm"
  package_name_query   = %[1]q
  include_all_versions = true
}

data "betterado_feed_packages" "latest" {
  feed_id            = betterado_feed.test.id
  protocol_type      = "npm"
  package_name_query = %[1]q
}
`, pkgName)
}

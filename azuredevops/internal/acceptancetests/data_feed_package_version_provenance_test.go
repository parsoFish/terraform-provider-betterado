//go:build (all || data_feed_package_version_provenance) && !exclude_data_feed_package_version_provenance

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedPackageVersionProvenanceDataSource_npm reads the provenance of a
// version published with a personal access token and compares it with the API.
func TestAccFeedPackageVersionProvenanceDataSource_npm(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "npm", name: feedPackageStateName(testutils.GenerateResourceName()), versions: []string{"1.0.0"}}
	tfNode := "data.betterado_feed_package_version_provenance.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageProvenanceData(feedName, ""),
				Check:  checkFeedPackageStatePushed("betterado_feed.test", pkg),
			},
			{
				Config: hclFeedPackageProvenanceData(feedName, pkg.name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "package_version_id", "data.betterado_feed_package_version.test", "package_version_id"),
					checkFeedPackageProvenanceDataLive(tfNode),
				),
			},
		},
	})
}

func checkFeedPackageProvenanceDataLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		a := res.Primary.Attributes
		packageID, err := uuid.Parse(a["package_id"])
		if err != nil {
			return err
		}
		versionID, err := uuid.Parse(a["package_version_id"])
		if err != nil {
			return err
		}
		feedID := a["feed_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		got, err := clients.FeedClient.GetPackageVersionProvenance(context.Background(), feedapi.GetPackageVersionProvenanceArgs{
			FeedId: &feedID, PackageId: &packageID, PackageVersionId: &versionID,
		})
		if err != nil {
			return fmt.Errorf("reading provenance of version %s: %v", versionID, err)
		}
		if got == nil || got.Provenance == nil {
			return fmt.Errorf("the API returned no provenance for version %s: %v", versionID, got)
		}
		want := ""
		if got.Provenance.ProvenanceSource != nil {
			want = *got.Provenance.ProvenanceSource
		}
		if a["provenance_source"] != want {
			return fmt.Errorf("provenance_source = %q, the API reports %q", a["provenance_source"], want)
		}
		if got.Provenance.UserAgent != nil && a["user_agent"] != *got.Provenance.UserAgent {
			return fmt.Errorf("user_agent = %q, the API reports %q", a["user_agent"], *got.Provenance.UserAgent)
		}
		if got.Provenance.PublisherUserIdentity != nil && a["publisher_user_identity_id"] != got.Provenance.PublisherUserIdentity.String() {
			return fmt.Errorf("publisher_user_identity_id = %q, the API reports %s", a["publisher_user_identity_id"], got.Provenance.PublisherUserIdentity)
		}
		url := fmt.Sprintf("%s/_apis/packaging/feeds/%s/packages/%s/versions/%s/provenance?api-version=7.1-preview.1", feedPackageStateOrgURL(), feedID, packageID, versionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-package-version-provenance", url, got)
		return nil
	}
}

func hclFeedPackageProvenanceData(feedName, pkgName string) string {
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

data "betterado_feed_package_version" "test" {
  feed_id    = betterado_feed.test.id
  package_id = data.betterado_feed_packages.test.packages[0].id
  version    = "1.0.0"
}

data "betterado_feed_package_version_provenance" "test" {
  feed_id            = betterado_feed.test.id
  package_id         = data.betterado_feed_packages.test.packages[0].id
  package_version_id = data.betterado_feed_package_version.test.package_version_id
}
`, pkgName)
}

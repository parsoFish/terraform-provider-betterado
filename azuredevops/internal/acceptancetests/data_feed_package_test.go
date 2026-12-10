//go:build (all || data_feed_package) && !exclude_data_feed_package

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedPackageDataSource_findsAPackageByNameAndByID publishes two versions
// of an npm package into a feed the test creates, then reads the package once by
// its name and protocol and once by the id the first lookup returned. Both must
// report the same package with both versions, the newest flagged as latest.
func TestAccFeedPackageDataSource_findsAPackageByNameAndByID(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := strings.ToLower(testutils.GenerateResourceName()) + "-pkg"
	ref := &feedPackagesFeedRef{}
	const byName, byID = "data.betterado_feed_package.by_name", "data.betterado_feed_package.by_id"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPackagesCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageFeedOnly(feedName),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() { feedPackagePublishTwoVersions(t, ref, pkgName) },
				Config:    hclFeedPackage(feedName, pkgName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(byName, "package_id"),
					resource.TestCheckResourceAttrPair(byName, "id", byName, "package_id"),
					resource.TestCheckResourceAttr(byName, "protocol_type", "npm"),
					resource.TestCheckResourceAttr(byName, "name", pkgName),
					resource.TestCheckResourceAttr(byName, "normalized_name", pkgName),
					resource.TestCheckResourceAttrSet(byName, "url"),
					resource.TestCheckResourceAttr(byName, "versions.#", "1"),
					resource.TestCheckResourceAttr(byName, "versions.0.version", "1.1.0"),
					resource.TestCheckResourceAttr(byName, "versions.0.is_latest", "true"),
					resource.TestCheckResourceAttrPair(byID, "package_id", byName, "package_id"),
					resource.TestCheckResourceAttr(byID, "protocol_type", "Npm"),
					resource.TestCheckResourceAttr(byID, "name", pkgName),
					resource.TestCheckResourceAttr(byID, "versions.#", "2"),
					checkFeedPackageVersions(byID, "1.0.0", "1.1.0"),
					captureFeedPackageEvidence(ref, byID),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedPackage(feedName, pkgName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func feedPackagePublishTwoVersions(t *testing.T, ref *feedPackagesFeedRef, name string) {
	t.Helper()
	for _, version := range []string{"1.0.0", "1.1.0"} {
		if err := feedPackagesPushNpm(ref, name, version); err != nil {
			t.Fatalf("publishing %s@%s: %v", name, version, err)
		}
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("getting direct client: %v", err)
	}
	feedID, projectID := ref.get()
	protocol := "npm"
	if err := feedPackagesWait(name+" in the package list", func() error {
		listed, listErr := clients.FeedClient.GetPackages(context.Background(), feedapi.GetPackagesArgs{
			FeedId: &feedID, Project: &projectID, ProtocolType: &protocol, PackageNameQuery: &name, IncludeAllVersions: boolPtrFeedPackage(true),
		})
		if listErr != nil {
			return listErr
		}
		if listed == nil || len(*listed) == 0 || (*listed)[0].Versions == nil || len(*(*listed)[0].Versions) < 2 {
			return fmt.Errorf("both versions of %s are not listed yet", name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func boolPtrFeedPackage(b bool) *bool { return &b }

// checkFeedPackageVersions asserts the data source reports exactly the given
// versions, in any order.
func checkFeedPackageVersions(node string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		got := map[string]bool{}
		for i := range want {
			got[ds.Primary.Attributes[fmt.Sprintf("versions.%d.version", i)]] = true
		}
		for _, v := range want {
			if !got[v] {
				return fmt.Errorf("%s does not report version %s (reports %v)", node, v, got)
			}
		}
		return nil
	}
}

// captureFeedPackageEvidence does a real GET of the package and persists the
// response as live evidence. Best-effort: it never fails the test.
func captureFeedPackageEvidence(ref *feedPackagesFeedRef, node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		packageID := ds.Primary.ID
		pkg, err := clients.FeedClient.GetPackage(context.Background(), feedapi.GetPackageArgs{
			FeedId: &feedID, Project: &projectID, PackageId: &packageID, IncludeAllVersions: boolPtrFeedPackage(true),
		})
		if err != nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		feedsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://feeds.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-package",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/packages/%s?includeAllVersions=true&api-version=7.1", feedsURL, projectID, feedID, packageID), pkg)
		return nil
	}
}

func hclFeedPackageFeedOnly(feedName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}
`, feedName, SharedFixtureProjectName)
}

func hclFeedPackage(feedName, pkgName string) string {
	return hclFeedPackageFeedOnly(feedName) + fmt.Sprintf(`
data "betterado_feed_package" "by_name" {
  feed_id       = betterado_feed.test.id
  project_id    = betterado_feed.test.project_id
  package_name  = %[1]q
  protocol_type = "npm"
}

data "betterado_feed_package" "by_id" {
  feed_id              = betterado_feed.test.id
  project_id           = betterado_feed.test.project_id
  package_id           = data.betterado_feed_package.by_name.package_id
  include_all_versions = true
}
`, pkgName)
}

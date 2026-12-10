//go:build (all || data_feed_npm_package_version) && !exclude_data_feed_npm_package_version

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackages"
)

// TestAccFeedNpmPackageVersionDataSource_readsAPublishedVersion publishes a
// scoped npm package into a feed the test creates, reads the version through
// the data source, and asserts the npm-specific state: the package id is set,
// and a version that was published directly carries no deprecation, no
// unpublish date and no upstream source chain.
func TestAccFeedNpmPackageVersionDataSource_readsAPublishedVersion(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := "@" + strings.ToLower(testutils.GenerateResourceName()) + "/npm-fixture"
	const version = "1.2.3"
	ref := &feedPackagesFeedRef{}
	const node = "data.betterado_feed_npm_package_version.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPackagesCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedNpmPackageVersionFeedOnly(feedName),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() { feedNpmPackageVersionPublish(t, ref, pkgName, version) },
				Config:    hclFeedNpmPackageVersion(feedName, pkgName, version),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "package_name", pkgName),
					resource.TestCheckResourceAttr(node, "package_version", version),
					resource.TestCheckNoResourceAttr(node, "deprecate_message"),
					resource.TestCheckNoResourceAttr(node, "unpublished_date"),
					resource.TestCheckNoResourceAttr(node, "permanently_deleted_date"),
					resource.TestCheckResourceAttr(node, "source_chain.#", "0"),
					captureFeedNpmPackageVersionEvidence(ref, pkgName, version),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedNpmPackageVersion(feedName, pkgName, version),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// feedNpmPackageVersionPublish pushes name@version and waits until the service
// serves it.
func feedNpmPackageVersionPublish(t *testing.T, ref *feedPackagesFeedRef, name, version string) {
	t.Helper()
	if err := feedPackagesPushNpm(ref, name, version); err != nil {
		t.Fatalf("publishing %s@%s: %v", name, version, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("getting direct client: %v", err)
	}
	feedID, projectID := ref.get()
	if err := feedPackagesWait(name+"@"+version, func() error {
		_, getErr := clients.FeedPackagesClient.GetNpmPackageVersion(context.Background(), feedpackages.NpmVersionArgs{
			Project: projectID, FeedID: feedID, PackageName: name, Version: version,
		})
		return getErr
	}); err != nil {
		t.Fatal(err)
	}
}

// captureFeedNpmPackageVersionEvidence does a real GET of the version and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedNpmPackageVersionEvidence(ref *feedPackagesFeedRef, name, version string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		pkg, err := clients.FeedPackagesClient.GetNpmPackageVersion(context.Background(), feedpackages.NpmVersionArgs{
			Project: projectID, FeedID: feedID, PackageName: name, Version: version,
		})
		if err != nil {
			return nil
		}
		scope, unscoped, _ := feedpackages.SplitNpmScope(name)
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		pkgsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://pkgs.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-npm-package-version",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/npm/@%s/%s/versions/%s?api-version=7.1-preview.1", pkgsURL, projectID, feedID, scope, unscoped, version), pkg)
		return nil
	}
}

func hclFeedNpmPackageVersionFeedOnly(feedName string) string {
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

func hclFeedNpmPackageVersion(feedName, pkgName, version string) string {
	return hclFeedNpmPackageVersionFeedOnly(feedName) + fmt.Sprintf(`
data "betterado_feed_npm_package_version" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = betterado_feed.test.project_id
  package_name    = %[1]q
  package_version = %[2]q
}
`, pkgName, version)
}

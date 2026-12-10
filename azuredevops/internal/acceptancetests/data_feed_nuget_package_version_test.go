//go:build (all || data_feed_nuget_package_version) && !exclude_data_feed_nuget_package_version

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/nuget"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedNugetPackageVersionDataSource_readsAPublishedVersion publishes a
// NuGet package into a feed the test creates and reads the version through the
// data source: the package id is set, the version is listed, and it carries no
// deletion dates and no upstream source chain.
func TestAccFeedNugetPackageVersionDataSource_readsAPublishedVersion(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := strings.ToLower(testutils.GenerateResourceName()) + ".fixture"
	const version = "1.4.0"
	ref := &feedPackagesFeedRef{}
	const node = "data.betterado_feed_nuget_package_version.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPackagesCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedNugetPackageVersionFeedOnly(feedName),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() { feedNugetPackageVersionPublish(t, ref, pkgName, version) },
				Config:    hclFeedNugetPackageVersion(feedName, pkgName, version),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "package_name", pkgName),
					resource.TestCheckResourceAttr(node, "package_version", version),
					resource.TestCheckResourceAttr(node, "listed", "true"),
					resource.TestCheckNoResourceAttr(node, "deleted_date"),
					resource.TestCheckNoResourceAttr(node, "permanently_deleted_date"),
					resource.TestCheckResourceAttr(node, "source_chain.#", "0"),
					captureFeedNugetPackageVersionEvidence(ref, pkgName, version),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedNugetPackageVersion(feedName, pkgName, version),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func feedNugetPackageVersionPublish(t *testing.T, ref *feedPackagesFeedRef, name, version string) {
	t.Helper()
	if err := feedPackagesPushNuget(ref, name, version); err != nil {
		t.Fatalf("publishing %s %s: %v", name, version, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("getting direct client: %v", err)
	}
	feedID, projectID := ref.get()
	if err := feedPackagesWait(name+" "+version, func() error {
		_, getErr := clients.FeedPackagesClient.GetNugetPackageVersion(context.Background(), nuget.GetPackageVersionArgs{
			FeedId: &feedID, Project: &projectID, PackageName: &name, PackageVersion: &version,
		})
		return getErr
	}); err != nil {
		t.Fatal(err)
	}
}

// captureFeedNugetPackageVersionEvidence does a real GET of the version and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedNugetPackageVersionEvidence(ref *feedPackagesFeedRef, name, version string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		pkg, err := clients.FeedPackagesClient.GetNugetPackageVersion(context.Background(), nuget.GetPackageVersionArgs{
			FeedId: &feedID, Project: &projectID, PackageName: &name, PackageVersion: &version,
		})
		if err != nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		pkgsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://pkgs.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-nuget-package-version",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/nuget/packages/%s/versions/%s?api-version=7.1-preview.1", pkgsURL, projectID, feedID, name, version), pkg)
		return nil
	}
}

func hclFeedNugetPackageVersionFeedOnly(feedName string) string {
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

func hclFeedNugetPackageVersion(feedName, pkgName, version string) string {
	return hclFeedNugetPackageVersionFeedOnly(feedName) + fmt.Sprintf(`
data "betterado_feed_nuget_package_version" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = betterado_feed.test.project_id
  package_name    = %[1]q
  package_version = %[2]q
}
`, pkgName, version)
}

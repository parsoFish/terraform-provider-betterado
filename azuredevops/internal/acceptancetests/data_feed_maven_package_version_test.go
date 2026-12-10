//go:build (all || data_feed_maven_package_version) && !exclude_data_feed_maven_package_version

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/maven"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedMavenPackageVersionDataSource_readsAPublishedVersion publishes a
// Maven artifact into a feed the test creates and reads the version through the
// data source: the package id and name are set, and it carries no deletion
// dates and no upstream source chain.
func TestAccFeedMavenPackageVersionDataSource_readsAPublishedVersion(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	const group = "com.betterado.acceptance"
	artifact := strings.ToLower(testutils.GenerateResourceName())
	const version = "2.5.1"
	ref := &feedPackagesFeedRef{}
	const node = "data.betterado_feed_maven_package_version.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPackagesCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedMavenPackageVersionFeedOnly(feedName),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() { feedMavenPackageVersionPublish(t, ref, group, artifact, version) },
				Config:    hclFeedMavenPackageVersion(feedName, group, artifact, version),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "package_id"),
					resource.TestCheckResourceAttr(node, "name", group+":"+artifact),
					resource.TestCheckResourceAttr(node, "package_version", version),
					resource.TestCheckNoResourceAttr(node, "deleted_date"),
					resource.TestCheckNoResourceAttr(node, "permanently_deleted_date"),
					resource.TestCheckResourceAttr(node, "source_chain.#", "0"),
					captureFeedMavenPackageVersionEvidence(ref, group, artifact, version),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedMavenPackageVersion(feedName, group, artifact, version),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func feedMavenPackageVersionPublish(t *testing.T, ref *feedPackagesFeedRef, group, artifact, version string) {
	t.Helper()
	if err := feedPackagesPushMaven(ref, group, artifact, version); err != nil {
		t.Fatalf("publishing %s:%s %s: %v", group, artifact, version, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("getting direct client: %v", err)
	}
	feedID, projectID := ref.get()
	if err := feedPackagesWait(group+":"+artifact+" "+version, func() error {
		_, getErr := clients.FeedPackagesClient.GetMavenPackageVersion(context.Background(), maven.GetPackageVersionArgs{
			Feed: &feedID, Project: &projectID, GroupId: &group, ArtifactId: &artifact, Version: &version,
		})
		return getErr
	}); err != nil {
		t.Fatal(err)
	}
}

// captureFeedMavenPackageVersionEvidence does a real GET of the version and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedMavenPackageVersionEvidence(ref *feedPackagesFeedRef, group, artifact, version string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		pkg, err := clients.FeedPackagesClient.GetMavenPackageVersion(context.Background(), maven.GetPackageVersionArgs{
			Feed: &feedID, Project: &projectID, GroupId: &group, ArtifactId: &artifact, Version: &version,
		})
		if err != nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		pkgsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://pkgs.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-maven-package-version",
			fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/maven/groups/%s/artifacts/%s/versions/%s?api-version=7.1-preview.1", pkgsURL, projectID, feedID, group, artifact, version), pkg)
		return nil
	}
}

func hclFeedMavenPackageVersionFeedOnly(feedName string) string {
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

func hclFeedMavenPackageVersion(feedName, group, artifact, version string) string {
	return hclFeedMavenPackageVersionFeedOnly(feedName) + fmt.Sprintf(`
data "betterado_feed_maven_package_version" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = betterado_feed.test.project_id
  group_id        = %[1]q
  artifact_id     = %[2]q
  package_version = %[3]q
}
`, group, artifact, version)
}

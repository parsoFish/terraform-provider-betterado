//go:build (all || resource_feed_npm_package_dist_tag) && !exclude_resource_feed_npm_package_dist_tag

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackages"
)

// TestAccFeedNpmPackageDistTag_basic publishes two versions of a scoped npm
// package into a feed the test creates, points the dist-tag "beta" at the first
// (non-default: the registry's own "latest" tag points at the newest), moves it
// to the second, imports it, and checks every step against the registry.
func TestAccFeedNpmPackageDistTag_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := "@" + strings.ToLower(testutils.GenerateResourceName()) + "/tagged"
	const first, second = "1.0.0", "2.0.0"
	ref := &feedPackagesFeedRef{}
	const node = "betterado_feed_npm_package_dist_tag.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedNpmPackageDistTagDestroyed(ref, pkgName, "beta"),
		Steps: []resource.TestStep{
			{
				Config: hclFeedNpmPackageDistTagFeedOnly(feedName),
				Check:  ref.capture("betterado_feed.test"),
			},
			// Create: the tag points at the first version.
			{
				PreConfig: func() { feedNpmPackageDistTagPublish(t, ref, pkgName, first, second) },
				Config:    hclFeedNpmPackageDistTag(feedName, pkgName, "beta", first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "package_name", pkgName),
					resource.TestCheckResourceAttr(node, "tag", "beta"),
					resource.TestCheckResourceAttr(node, "version", first),
					resource.TestCheckResourceAttrSet(node, "id"),
					checkFeedNpmPackageDistTagOnRegistry(ref, pkgName, "beta", first),
					checkFeedNpmPackageDistTagOnRegistry(ref, pkgName, "latest", second),
					captureFeedNpmPackageDistTagEvidence(ref, pkgName),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedNpmPackageDistTag(feedName, pkgName, "beta", first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the tag moves to the second version, in place.
			{
				Config: hclFeedNpmPackageDistTag(feedName, pkgName, "beta", second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "version", second),
					checkFeedNpmPackageDistTagOnRegistry(ref, pkgName, "beta", second),
				),
			},
			// Import.
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Removing the resource removes the tag, and only the tag.
			{
				Config: hclFeedNpmPackageDistTagFeedOnly(feedName),
				Check: resource.ComposeTestCheckFunc(
					checkFeedNpmPackageDistTagAbsentFromRegistry(ref, pkgName, "beta"),
					checkFeedNpmPackageDistTagOnRegistry(ref, pkgName, "latest", second),
				),
			},
		},
	})
}

// TestAccFeedNpmPackageDistTag_organisationFeed covers the routes of an
// organisation-scoped feed (no project) with an unscoped package: create,
// idempotency, import.
func TestAccFeedNpmPackageDistTag_organisationFeed(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := strings.ToLower(testutils.GenerateResourceName()) + "-org"
	ref := &feedPackagesFeedRef{}
	const node = "betterado_feed_npm_package_dist_tag.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedNpmPackageDistTagDestroyed(ref, pkgName, "next"),
		Steps: []resource.TestStep{
			{
				Config: hclFeedNpmPackageDistTagOrgFeedOnly(feedName),
				Check:  ref.capture("betterado_feed.test"),
			},
			{
				PreConfig: func() { feedNpmPackageDistTagPublish(t, ref, pkgName, "0.9.0", "1.0.0") },
				Config:    hclFeedNpmPackageDistTagOrg(feedName, pkgName, "next", "0.9.0"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(node, "project_id"),
					resource.TestCheckResourceAttr(node, "tag", "next"),
					resource.TestCheckResourceAttr(node, "version", "0.9.0"),
					checkFeedNpmPackageDistTagOnRegistry(ref, pkgName, "next", "0.9.0"),
				),
			},
			{
				Config:             hclFeedNpmPackageDistTagOrg(feedName, pkgName, "next", "0.9.0"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// feedNpmPackageDistTagPublish publishes each version and waits until the
// registry serves them all.
func feedNpmPackageDistTagPublish(t *testing.T, ref *feedPackagesFeedRef, name string, versions ...string) {
	t.Helper()
	for _, version := range versions {
		if err := feedPackagesPushNpm(ref, name, version); err != nil {
			t.Fatalf("publishing %s@%s: %v", name, version, err)
		}
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("getting direct client: %v", err)
	}
	feedID, projectID := ref.get()
	for _, version := range versions {
		if err := feedPackagesWait(name+"@"+version, func() error {
			_, getErr := clients.FeedPackagesClient.GetNpmPackageVersion(context.Background(), feedpackages.NpmVersionArgs{
				Project: projectID, FeedID: feedID, PackageName: name, Version: version,
			})
			return getErr
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// checkFeedNpmPackageDistTagOnRegistry asserts, against the registry itself, that
// tag points at version.
func checkFeedNpmPackageDistTagOnRegistry(ref *feedPackagesFeedRef, name, tag, version string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %w", err)
		}
		feedID, projectID := ref.get()
		return feedPackagesWait(fmt.Sprintf("dist-tag %s=%s", tag, version), func() error {
			tags, getErr := clients.FeedPackagesClient.GetNpmDistTags(context.Background(), feedpackages.DistTagArgs{
				Project: projectID, FeedID: feedID, PackageName: name,
			})
			if getErr != nil {
				return getErr
			}
			if tags[tag] != version {
				return fmt.Errorf("registry reports %s=%q, want %q (all tags: %v)", tag, tags[tag], version, tags)
			}
			return nil
		})
	}
}

// checkFeedNpmPackageDistTagAbsentFromRegistry asserts, against the registry
// itself, that the package no longer has the tag.
func checkFeedNpmPackageDistTagAbsentFromRegistry(ref *feedPackagesFeedRef, name, tag string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %w", err)
		}
		feedID, projectID := ref.get()
		return feedPackagesWait("dist-tag "+tag+" to be removed", func() error {
			tags, getErr := clients.FeedPackagesClient.GetNpmDistTags(context.Background(), feedpackages.DistTagArgs{
				Project: projectID, FeedID: feedID, PackageName: name,
			})
			if getErr != nil {
				return getErr
			}
			if _, still := tags[tag]; still {
				return fmt.Errorf("registry still reports dist-tag %q (all tags: %v)", tag, tags)
			}
			return nil
		})
	}
}

// checkFeedNpmPackageDistTagDestroyed asserts the tag no longer exists once the
// resource (and the feed that held it) is destroyed: the registry either does
// not know the package any more (404) or no longer lists the tag.
func checkFeedNpmPackageDistTagDestroyed(ref *feedPackagesFeedRef, name, tag string) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %w", err)
		}
		feedID, projectID := ref.get()
		return testutils.EventuallyGone(func() error {
			tags, getErr := clients.FeedPackagesClient.GetNpmDistTags(context.Background(), feedpackages.DistTagArgs{
				Project: projectID, FeedID: feedID, PackageName: name,
			})
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return fmt.Errorf("reading the dist-tags after destroy: %w", getErr)
			}
			if _, still := tags[tag]; still {
				return fmt.Errorf("dist-tag %q of %s still exists after destroy", tag, name)
			}
			return nil
		})
	}
}

// captureFeedNpmPackageDistTagEvidence does a real GET of the dist-tags and
// persists the response as live evidence. Best-effort: it never fails the test.
func captureFeedNpmPackageDistTagEvidence(ref *feedPackagesFeedRef, name string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		feedID, projectID := ref.get()
		tags, err := clients.FeedPackagesClient.GetNpmDistTags(context.Background(), feedpackages.DistTagArgs{
			Project: projectID, FeedID: feedID, PackageName: name,
		})
		if err != nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		pkgsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://pkgs.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feed-npm-package-dist-tag",
			fmt.Sprintf("%s/%s/_packaging/%s/npm/registry/-/package/%s/dist-tags", pkgsURL, projectID, feedID, strings.Replace(name, "/", "%2f", 1)), tags)
		return nil
	}
}

func hclFeedNpmPackageDistTagFeedOnly(feedName string) string {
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

func hclFeedNpmPackageDistTag(feedName, pkgName, tag, version string) string {
	return hclFeedNpmPackageDistTagFeedOnly(feedName) + fmt.Sprintf(`
resource "betterado_feed_npm_package_dist_tag" "test" {
  feed_id      = betterado_feed.test.id
  project_id   = betterado_feed.test.project_id
  package_name = %[1]q
  tag          = %[2]q
  version      = %[3]q
}
`, pkgName, tag, version)
}

func hclFeedNpmPackageDistTagOrgFeedOnly(feedName string) string {
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q
}
`, feedName)
}

func hclFeedNpmPackageDistTagOrg(feedName, pkgName, tag, version string) string {
	return hclFeedNpmPackageDistTagOrgFeedOnly(feedName) + fmt.Sprintf(`
resource "betterado_feed_npm_package_dist_tag" "test" {
  feed_id      = betterado_feed.test.id
  package_name = %[1]q
  tag          = %[2]q
  version      = %[3]q
}
`, pkgName, tag, version)
}

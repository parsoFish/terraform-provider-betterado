//go:build (all || resource_feed_package_version_listing) && !exclude_resource_feed_package_version_listing

package acceptancetests

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
)

// TestAccFeedPackageVersionListing_basic exercises
// betterado_feed_package_version_listing on an org-scoped feed: a NuGet package
// is pushed and unlisted through the API (so the version is not in the state a
// new one starts in), then the resource adopts it, re-plans, lists it, unlists
// it, imports it, and destroy puts back what the version had before: unlisted.
func TestAccFeedPackageVersionListing_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "nuget", name: "Betterado.Acc" + feedPackageStateAlnum(testutils.GenerateResourceName()), versions: []string{"1.0.0"}}
	tfNode := "betterado_feed_package_version_listing.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedPackageVersionListingDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageListing(feedName, "", false),
				Check: resource.ComposeTestCheckFunc(
					checkFeedPackageStatePushed("betterado_feed.test", pkg),
					checkFeedPackageVersionListingPriorSet("betterado_feed.test", pkg),
				),
			},
			{
				Config: hclFeedPackageListing(feedName, pkg.name, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "package_name", pkg.name),
					resource.TestCheckResourceAttr(tfNode, "package_version", "1.0.0"),
					resource.TestCheckResourceAttr(tfNode, "listed", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					checkFeedPackageVersionListingLive(tfNode, false),
				),
			},
			{
				Config:             hclFeedPackageListing(feedName, pkg.name, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedPackageListing(feedName, pkg.name, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "listed", "true"),
					checkFeedPackageVersionListingLive(tfNode, true),
				),
			},
			{
				Config: hclFeedPackageListing(feedName, pkg.name, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "listed", "false"),
					checkFeedPackageVersionListingLive(tfNode, false),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclFeedPackageListing(feedName, pkg.name, true),
				Check:  checkFeedPackageVersionListingLive(tfNode, true),
			},
			// The resource leaves the configuration, the feed stays: destroy put the prior listing back.
			{
				Config: hclFeedPackageListing(feedName, "", false),
				Check:  checkFeedPackageVersionListingPriorRestored("betterado_feed.test", pkg),
			},
		},
	})
}

// TestAccFeedPackageVersionListing_projectFeed covers a project-scoped feed and
// the <project_id>/<feed_id>/<package_name>/<package_version> import form. The
// version is unlisted through the API first, the resource lists it, and destroy
// puts back the unlisted state it adopted.
func TestAccFeedPackageVersionListing_projectFeed(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "nuget", name: "Betterado.Acc" + feedPackageStateAlnum(testutils.GenerateResourceName()), versions: []string{"3.2.1"}}
	tfNode := "betterado_feed_package_version_listing.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedPackageVersionListingDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageListingProject(feedName, "", "", false),
				Check: resource.ComposeTestCheckFunc(
					checkFeedPackageStatePushed("betterado_feed.test", pkg),
					checkFeedPackageVersionListingPriorSet("betterado_feed.test", pkg),
				),
			},
			{
				Config: hclFeedPackageListingProject(feedName, pkg.name, "3.2.1", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "listed", "true"),
					checkFeedPackageVersionListingLive(tfNode, true),
				),
			},
			{
				Config:             hclFeedPackageListingProject(feedName, pkg.name, "3.2.1", true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					res, ok := s.RootModule().Resources[tfNode]
					if !ok {
						return "", fmt.Errorf("%s not found in state", tfNode)
					}
					a := res.Primary.Attributes
					return strings.Join([]string{a["project_id"], a["feed_id"], a["package_name"], a["package_version"]}, "/"), nil
				},
			},
			// The resource leaves the configuration, the feed stays: destroy put the prior listing back.
			{
				Config: hclFeedPackageListingProject(feedName, "", "", false),
				Check:  checkFeedPackageVersionListingPriorRestored("betterado_feed.test", pkg),
			},
		},
	})
}

func feedPackageStateAlnum(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func checkFeedPackageVersionListingLive(tfNode string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		a := res.Primary.Attributes
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		ref := feedpackagestate.VersionRef{Project: a["project_id"], FeedID: a["feed_id"], PackageName: a["package_name"], Version: a["package_version"]}
		got, err := clients.FeedPackageStateClient.GetNuGetListed(context.Background(), ref)
		if err != nil {
			return fmt.Errorf("reading the listing of %s %s: %v", ref.PackageName, ref.Version, err)
		}
		if got == nil || *got != want {
			return fmt.Errorf("NuGet package %s %s has listed=%v, want %t", ref.PackageName, ref.Version, got, want)
		}
		scope := ""
		if ref.Project != "" {
			scope = "/" + ref.Project
		}
		restURL := fmt.Sprintf("%s%s/_apis/packaging/feeds/%s/nuget/packages/%s/versions/%s?api-version=7.1-preview.1",
			feedPackageStateOrgURL(), scope, ref.FeedID, ref.PackageName, ref.Version)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feed-package-version-listing", restURL, map[string]bool{"listed": *got})
		return nil
	}
}

// checkFeedPackageVersionListingRef is the version ref of the first version of pkg in the feed at
// feedNode, a feed the test created.
func checkFeedPackageVersionListingRef(s *terraform.State, feedNode string, pkg feedPackageStateSpec) (feedpackagestate.VersionRef, error) {
	res, ok := s.RootModule().Resources[feedNode]
	if !ok {
		return feedpackagestate.VersionRef{}, fmt.Errorf("%s not found in state", feedNode)
	}
	return feedpackagestate.VersionRef{
		Project: res.Primary.Attributes["project_id"], FeedID: res.Primary.Attributes["id"], PackageName: pkg.name, Version: pkg.versions[0],
	}, nil
}

// checkFeedPackageVersionListingPriorSet unlists the pushed version through the API, so the resource
// adopts a version that is not in the state a new one starts in.
func checkFeedPackageVersionListingPriorSet(feedNode string, pkg feedPackageStateSpec) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ref, err := checkFeedPackageVersionListingRef(s, feedNode, pkg)
		if err != nil {
			return err
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		if err := clients.FeedPackageStateClient.SetNuGetListed(context.Background(), ref, false); err != nil {
			return fmt.Errorf("unlisting %s %s before the resource adopts it: %v", ref.PackageName, ref.Version, err)
		}
		return checkFeedPackageVersionListingValue(ref, false)
	}
}

// checkFeedPackageVersionListingPriorRestored asserts, through the API, that the version is unlisted
// again, as it was before the resource adopted it: destroying the resource put that back.
func checkFeedPackageVersionListingPriorRestored(feedNode string, pkg feedPackageStateSpec) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ref, err := checkFeedPackageVersionListingRef(s, feedNode, pkg)
		if err != nil {
			return err
		}
		return checkFeedPackageVersionListingValue(ref, false)
	}
}

// checkFeedPackageVersionListingValue reads the listing of a version until it is want.
func checkFeedPackageVersionListingValue(ref feedpackagestate.VersionRef, want bool) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	return testutils.EventuallyGone(func() error {
		got, err := clients.FeedPackageStateClient.GetNuGetListed(context.Background(), ref)
		if err != nil {
			return fmt.Errorf("reading the listing of %s %s: %v", ref.PackageName, ref.Version, err)
		}
		// The service leaves the flag out for a version that was never unlisted: it is listed.
		if listed := got == nil || *got; listed != want {
			return fmt.Errorf("NuGet package %s %s has listed=%v, want %t", ref.PackageName, ref.Version, got, want)
		}
		return nil
	})
}

// checkFeedPackageVersionListingDestroyed asserts that after destroy the feed that held the version
// is gone. What destroying the resource did to the listing is checked by the step that removes the
// resource while the feed still exists.
func checkFeedPackageVersionListingDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return checkFeedFrameworkDestroyed(s) })
}

func hclFeedPackageListing(feedName, pkgName string, listed bool) string {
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
resource "betterado_feed_package_version_listing" "test" {
  feed_id         = betterado_feed.test.id
  package_name    = %[1]q
  package_version = "1.0.0"
  listed          = %[2]t
}
`, pkgName, listed)
}

func hclFeedPackageListingProject(feedName, pkgName, version string, listed bool) string {
	feed := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id

  features {
    permanent_delete = true
  }
}
`, feedName, SharedFixtureProjectName)
	if pkgName == "" {
		return feed
	}
	return feed + fmt.Sprintf(`
resource "betterado_feed_package_version_listing" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = data.betterado_project.test.id
  package_name    = %[1]q
  package_version = %[2]q
  listed          = %[3]t
}
`, pkgName, version, listed)
}

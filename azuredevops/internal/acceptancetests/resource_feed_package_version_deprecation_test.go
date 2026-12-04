//go:build (all || resource_feed_package_version_deprecation) && !exclude_resource_feed_package_version_deprecation

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
)

const (
	feedPackageDeprecationMessage = "betterado acceptance: use the newer release"
	feedPackageDeprecationUpdated = "betterado acceptance: this release is retired"
)

// TestAccFeedPackageVersionDeprecation_basic exercises
// betterado_feed_package_version_deprecation on an org-scoped feed: an npm
// package is published, then deprecated with a message, re-planned, the message
// is changed in place, the resource is imported, and destroy removes the
// deprecation.
func TestAccFeedPackageVersionDeprecation_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkg := feedPackageStateSpec{protocol: "npm", name: feedPackageStateName(testutils.GenerateResourceName()), versions: []string{"1.0.0"}}
	tfNode := "betterado_feed_package_version_deprecation.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedPackageVersionDeprecationDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageDeprecation(feedName, "", ""),
				Check:  checkFeedPackageStatePushed("betterado_feed.test", pkg),
			},
			{
				Config: hclFeedPackageDeprecation(feedName, pkg.name, feedPackageDeprecationMessage),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "package_name", pkg.name),
					resource.TestCheckResourceAttr(tfNode, "package_version", "1.0.0"),
					resource.TestCheckResourceAttr(tfNode, "deprecate_message", feedPackageDeprecationMessage),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					checkFeedPackageVersionDeprecationLive(tfNode, feedPackageDeprecationMessage),
				),
			},
			{
				Config:             hclFeedPackageDeprecation(feedName, pkg.name, feedPackageDeprecationMessage),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedPackageDeprecation(feedName, pkg.name, feedPackageDeprecationUpdated),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "deprecate_message", feedPackageDeprecationUpdated),
					checkFeedPackageVersionDeprecationLive(tfNode, feedPackageDeprecationUpdated),
				),
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccFeedPackageVersionDeprecation_scopedProjectFeed covers a scoped npm
// package (@scope/name) on a project-scoped feed, including the
// <project_id>/<feed_id>/<package_name>/<package_version> import form.
func TestAccFeedPackageVersionDeprecation_scopedProjectFeed(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	name := "@betterado/" + feedPackageStateName(testutils.GenerateResourceName())
	pkg := feedPackageStateSpec{protocol: "npm", name: name, versions: []string{"2.1.0"}}
	tfNode := "betterado_feed_package_version_deprecation.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedPackageVersionDeprecationDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedPackageDeprecationProject(feedName, "", "", ""),
				Check:  checkFeedPackageStatePushed("betterado_feed.test", pkg),
			},
			{
				Config: hclFeedPackageDeprecationProject(feedName, name, "2.1.0", feedPackageDeprecationMessage),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "package_name", name),
					resource.TestCheckResourceAttr(tfNode, "deprecate_message", feedPackageDeprecationMessage),
					checkFeedPackageVersionDeprecationLive(tfNode, feedPackageDeprecationMessage),
				),
			},
			{
				Config:             hclFeedPackageDeprecationProject(feedName, name, "2.1.0", feedPackageDeprecationMessage),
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
		},
	})
}

func checkFeedPackageVersionDeprecationLive(tfNode, want string) resource.TestCheckFunc {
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
		got, err := clients.FeedPackageStateClient.GetNpmDeprecation(clients.Ctx, ref)
		if err != nil {
			return fmt.Errorf("reading the deprecation of %s %s: %v", ref.PackageName, ref.Version, err)
		}
		if got != want {
			return fmt.Errorf("npm package %s %s has deprecation %q, want %q", ref.PackageName, ref.Version, got, want)
		}
		scope := ""
		if ref.Project != "" {
			scope = "/" + ref.Project
		}
		restURL := fmt.Sprintf("%s%s/_apis/packaging/feeds/%s/npm/%s/versions/%s?api-version=7.1-preview.1",
			feedPackageStateOrgURL(), scope, ref.FeedID, ref.PackageName, ref.Version)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feed-package-version-deprecation", restURL, map[string]string{"deprecateMessage": got})
		return nil
	}
}

// checkFeedPackageVersionDeprecationDestroyed asserts that no deprecation is
// still served after destroy: the version reports no message, or the feed that
// held it is gone.
func checkFeedPackageVersionDeprecationDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_feed_package_version_deprecation" {
			continue
		}
		a := res.Primary.Attributes
		ref := feedpackagestate.VersionRef{Project: a["project_id"], FeedID: a["feed_id"], PackageName: a["package_name"], Version: a["package_version"]}
		err := testutils.EventuallyGone(func() error {
			got, err := clients.FeedPackageStateClient.GetNpmDeprecation(clients.Ctx, ref)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading the deprecation of %s %s: %v", ref.PackageName, ref.Version, err)
			}
			if got != "" {
				return fmt.Errorf("npm package %s %s is still deprecated (%q) after destroy", ref.PackageName, ref.Version, got)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclFeedPackageDeprecation(feedName, pkgName, message string) string {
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
resource "betterado_feed_package_version_deprecation" "test" {
  feed_id           = betterado_feed.test.id
  package_name      = %[1]q
  package_version   = "1.0.0"
  deprecate_message = %[2]q
}
`, pkgName, message)
}

func hclFeedPackageDeprecationProject(feedName, pkgName, version, message string) string {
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
resource "betterado_feed_package_version_deprecation" "test" {
  feed_id           = betterado_feed.test.id
  project_id        = data.betterado_project.test.id
  package_name      = %[1]q
  package_version   = %[2]q
  deprecate_message = %[3]q
}
`, pkgName, version, message)
}

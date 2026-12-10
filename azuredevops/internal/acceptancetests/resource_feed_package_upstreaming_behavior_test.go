//go:build (all || resource_feed_package_upstreaming_behavior) && !exclude_resource_feed_package_upstreaming_behavior

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packageupstreaming"
)

// feedUpstreamingFeedConfig is a project-scoped feed in the shared fixture
// project: the packaging service keeps upstreaming behaviour per package name,
// so no package has to be published for the tests.
func feedUpstreamingFeedConfig(feedName string) string {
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

// feedUpstreamingConfig adds the resource under test to the feed.
func feedUpstreamingConfig(feedName, protocol, packageName, behavior string) string {
	return feedUpstreamingFeedConfig(feedName) + fmt.Sprintf(`
resource "betterado_feed_package_upstreaming_behavior" "test" {
  feed_id                          = betterado_feed.test.id
  project_id                       = data.betterado_project.test.id
  protocol                         = %[1]q
  package_name                     = %[2]q
  versions_from_external_upstreams = %[3]q
}
`, protocol, packageName, behavior)
}

// feedUpstreamingLive reads the behaviour of the package the resource manages
// from the service, waiting for it to match want.
func feedUpstreamingLive(tf, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tf]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tf)
		}
		return feedUpstreamingLiveOf(rs.Primary.Attributes["feed_id"], rs.Primary.Attributes["project_id"],
			rs.Primary.Attributes["protocol"], rs.Primary.Attributes["package_name"], want)
	}
}

func feedUpstreamingLiveOf(feedID, projectID, protocol, packageName, want string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the API client: %w", err)
	}
	args := packageupstreaming.PackageArgs{
		Protocol: packageupstreaming.Protocol(protocol), Project: projectID, FeedID: feedID, PackageName: packageName,
	}
	return testutils.EventuallyGone(func() error {
		got, gerr := clients.PackageUpstreamingClient.Get(context.Background(), args)
		if gerr != nil {
			return fmt.Errorf("reading the upstreaming behaviour: %w", gerr)
		}
		if got != want {
			return fmt.Errorf("the service reports %q for %s package %s, want %q", got, protocol, packageName, want)
		}
		return nil
	})
}

// feedUpstreamingPriorSet gives the package a behaviour of its own through the API before the
// resource adopts it: the non-default one, so that destroying the resource has something to put back.
func feedUpstreamingPriorSet(protocol, packageName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		fs, ok := s.RootModule().Resources["betterado_feed.test"]
		if !ok {
			return fmt.Errorf("the feed is not in state")
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the API client: %w", err)
		}
		args := packageupstreaming.PackageArgs{
			Protocol: packageupstreaming.Protocol(protocol), Project: fs.Primary.Attributes["project_id"], FeedID: fs.Primary.ID, PackageName: packageName,
		}
		if err := clients.PackageUpstreamingClient.Set(context.Background(), args, packageupstreaming.BehaviorAllowExternalVersions); err != nil {
			return fmt.Errorf("setting the upstreaming behaviour before the resource adopts it: %w", err)
		}
		return feedUpstreamingLiveOf(fs.Primary.ID, fs.Primary.Attributes["project_id"], protocol, packageName, packageupstreaming.BehaviorAllowExternalVersions)
	}
}

// feedUpstreamingProtocolTest runs the whole life cycle of the resource for one
// protocol and package name: the package gets the non-default behaviour through
// the API, the resource adopts it, idempotency, import, switch to auto and back
// and to auto again, then remove the resource (the feed stays) and check the
// package is back at the behaviour it had before the resource adopted it.
func feedUpstreamingProtocolTest(t *testing.T, protocol, packageName string) {
	t.Helper()
	feedName := testutils.GenerateResourceName()
	tf := "betterado_feed_package_upstreaming_behavior.test"
	allow, auto := packageupstreaming.BehaviorAllowExternalVersions, packageupstreaming.BehaviorAuto

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedUpstreamingDestroyed,
		Steps: []resource.TestStep{
			// The feed alone; the package gets its behaviour once the feed exists.
			{
				Config: feedUpstreamingFeedConfig(feedName),
				Check:  feedUpstreamingPriorSet(protocol, packageName),
			},
			{
				Config: feedUpstreamingConfig(feedName, protocol, packageName, allow),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(tf, "protocol", protocol),
					resource.TestCheckResourceAttr(tf, "package_name", packageName),
					resource.TestCheckResourceAttr(tf, "versions_from_external_upstreams", allow),
					resource.TestCheckResourceAttrSet(tf, "id"),
					feedUpstreamingLive(tf, allow),
					feedUpstreamingEvidence(tf),
				),
			},
			{
				Config:             feedUpstreamingConfig(feedName, protocol, packageName, allow),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: feedUpstreamingConfig(feedName, protocol, packageName, auto),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "versions_from_external_upstreams", auto),
					feedUpstreamingLive(tf, auto),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config: feedUpstreamingConfig(feedName, protocol, packageName, allow),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "versions_from_external_upstreams", allow),
					feedUpstreamingLive(tf, allow),
				),
			},
			{
				Config: feedUpstreamingConfig(feedName, protocol, packageName, auto),
				Check:  feedUpstreamingLive(tf, auto),
			},
			// The resource leaves the configuration, the feed stays: destroy put back the behaviour
			// the package had when the resource adopted it, not the one the resource last set.
			{
				Config: feedUpstreamingFeedConfig(feedName),
				Check: func(s *terraform.State) error {
					fs, ok := s.RootModule().Resources["betterado_feed.test"]
					if !ok {
						return fmt.Errorf("the feed is not in state")
					}
					return feedUpstreamingLiveOf(fs.Primary.ID, fs.Primary.Attributes["project_id"], protocol, packageName, allow)
				},
			},
		},
	})
}

// feedUpstreamingDestroyed asserts the feed the test created is gone once the
// whole configuration is destroyed. The behaviour is stored per package inside the
// feed, so a feed that is gone takes the package's behaviour with it.
func feedUpstreamingDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return checkFeedFrameworkDestroyed(s) })
}

// feedUpstreamingPackageSuffix is a lower-case token that carries the run tag.
func feedUpstreamingPackageSuffix() string {
	return strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")
}

func TestAccFeedPackageUpstreamingBehavior_npm(t *testing.T) {
	feedUpstreamingProtocolTest(t, "npm", "pkg-"+feedUpstreamingPackageSuffix())
}

// A scoped npm package name has its own route.
func TestAccFeedPackageUpstreamingBehavior_npmScoped(t *testing.T) {
	feedUpstreamingProtocolTest(t, "npm", "@scope"+feedUpstreamingPackageSuffix()[:6]+"/pkg-"+feedUpstreamingPackageSuffix())
}

func TestAccFeedPackageUpstreamingBehavior_nuget(t *testing.T) {
	feedUpstreamingProtocolTest(t, "nuget", "Pkg."+feedUpstreamingPackageSuffix())
}

// A Maven package is named by groupId:artifactId.
func TestAccFeedPackageUpstreamingBehavior_maven(t *testing.T) {
	feedUpstreamingProtocolTest(t, "maven", "com.example.p060:art-"+feedUpstreamingPackageSuffix())
}

func TestAccFeedPackageUpstreamingBehavior_pypi(t *testing.T) {
	feedUpstreamingProtocolTest(t, "pypi", "pkg-"+feedUpstreamingPackageSuffix())
}

// Cargo is served by a route the vendored SDK does not cover.
func TestAccFeedPackageUpstreamingBehavior_cargo(t *testing.T) {
	feedUpstreamingProtocolTest(t, "cargo", "pkg-"+feedUpstreamingPackageSuffix())
}

// TestAccFeedPackageUpstreamingBehavior_validation rejects at plan time what the
// service would reject or what cannot be a package of the protocol.
func TestAccFeedPackageUpstreamingBehavior_validation(t *testing.T) {
	const zeroUUID = "00000000-0000-0000-0000-000000000000"
	cfg := func(protocol, name, behavior string) string {
		return fmt.Sprintf(`
resource "betterado_feed_package_upstreaming_behavior" "test" {
  feed_id                          = %q
  protocol                         = %q
  package_name                     = %q
  versions_from_external_upstreams = %q
}
`, zeroUUID, protocol, name, behavior)
	}
	steps := []resource.TestStep{
		{Config: cfg("rubygems", "x", "auto"), PlanOnly: true, ExpectError: regexp.MustCompile(`must be one of`)},
		{Config: cfg("npm", "x", "block"), PlanOnly: true, ExpectError: regexp.MustCompile(`must be one of`)},
		{Config: cfg("npm", "  ", "auto"), PlanOnly: true, ExpectError: regexp.MustCompile(`must not be empty or whitespace`)},
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}

func feedUpstreamingEvidence(tf string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tf]
		if !ok {
			return nil
		}
		a := rs.Primary.Attributes
		url := fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/%s/packages/%s/upstreaming?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), a["project_id"], a["feed_id"], a["protocol"], a["package_name"])
		_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_feed_package_upstreaming_behavior", url, a["versions_from_external_upstreams"])
		return nil
	}
}

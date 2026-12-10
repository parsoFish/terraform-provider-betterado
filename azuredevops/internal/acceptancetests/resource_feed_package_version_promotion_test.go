//go:build (all || resource_feed_package_version_promotion) && !exclude_resource_feed_package_version_promotion

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	feedPromotionNode         = "betterado_feed_package_version_promotion.test"
	feedPromotionFeedNode     = "betterado_feed.test"
	feedPromotionFirstView    = "Release"
	feedPromotionSecondView   = "Prerelease"
	feedPromotionPollWait     = 90 * time.Second
	feedPromotionPollInterval = 2 * time.Second
)

// feedPromotionCase describes one protocol's acceptance test.
type feedPromotionCase struct {
	spec          feedPromotionPackageSpec
	projectScoped bool
}

func feedPromotionDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// feedPromotionViewsOf lists the names of the views the package version is a
// member of, as the feed API reports them, and the raw package list.
func feedPromotionViewsOf(projectID, feedID string, spec feedPromotionPackageSpec) ([]string, *[]feedapi.Package, error) {
	c, err := feedPromotionDirectClient()
	if err != nil {
		return nil, nil, err
	}
	includeAll := true
	var project *string
	if projectID != "" {
		project = &projectID
	}
	pkgs, err := c.FeedClient.GetPackages(context.Background(), feedapi.GetPackagesArgs{
		FeedId: &feedID, Project: project, ProtocolType: &spec.protocol, PackageNameQuery: &spec.name, IncludeAllVersions: &includeAll,
	})
	if err != nil {
		return nil, nil, err
	}
	var names []string
	if pkgs != nil {
		for _, p := range *pkgs {
			if p.Name == nil || !strings.EqualFold(*p.Name, spec.name) || p.Versions == nil {
				continue
			}
			for _, v := range *p.Versions {
				if v.Version != nil && strings.EqualFold(*v.Version, spec.version) && v.Views != nil {
					for _, view := range *v.Views {
						if view.Name != nil {
							names = append(names, *view.Name)
						}
					}
				}
			}
		}
	}
	return names, pkgs, nil
}

func feedPromotionContains(names []string, want string) bool {
	for _, n := range names {
		if strings.EqualFold(n, want) {
			return true
		}
	}
	return false
}

// feedPromotionWaitForPackage polls until the pushed version is listed by the feed.
func feedPromotionWaitForPackage(projectID, feedID string, spec feedPromotionPackageSpec) error {
	deadline := time.Now().Add(feedPromotionPollWait)
	for {
		names, _, err := feedPromotionViewsOf(projectID, feedID, spec)
		if err == nil && len(names) > 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("pushed %s package %s %s never appeared in the feed (last error: %v)", spec.protocol, spec.name, spec.version, err)
		}
		time.Sleep(feedPromotionPollInterval)
	}
}

// feedPromotionPushCheck publishes the package into the feed the test created.
func feedPromotionPushCheck(spec feedPromotionPackageSpec) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[feedPromotionFeedNode]
		if !ok {
			return fmt.Errorf("%s not in state", feedPromotionFeedNode)
		}
		feedID, projectID := rs.Primary.ID, rs.Primary.Attributes["project_id"]
		if err := feedPromotionPush(projectID, feedID, spec); err != nil {
			return fmt.Errorf("publishing the %s fixture package: %w", spec.protocol, err)
		}
		return feedPromotionWaitForPackage(projectID, feedID, spec)
	}
}

// feedPromotionMembershipCheck asserts by API read-back that the version is (or
// is not) a member of view.
func feedPromotionMembershipCheck(spec feedPromotionPackageSpec, view string, wantMember bool, evidence bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[feedPromotionFeedNode]
		if !ok {
			return fmt.Errorf("%s not in state", feedPromotionFeedNode)
		}
		feedID, projectID := rs.Primary.ID, rs.Primary.Attributes["project_id"]
		names, pkgs, err := feedPromotionViewsOf(projectID, feedID, spec)
		if err != nil {
			return err
		}
		if got := feedPromotionContains(names, view); got != wantMember {
			return fmt.Errorf("%s %s %s: member of view %s = %v, want %v (views: %v)", spec.protocol, spec.name, spec.version, view, got, wantMember, names)
		}
		if evidence {
			orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
			scope := ""
			if projectID != "" {
				scope = "/" + projectID
			}
			_ = testutils.CaptureLiveEvidence("acceptance-resource-feed_package_version_promotion",
				fmt.Sprintf("%s%s/_apis/packaging/feeds/%s/packages?protocolType=%s&includeAllVersions=true&api-version=7.1", orgURL, scope, feedID, spec.protocol), pkgs)
		}
		return nil
	}
}

// checkFeedPromotionDestroyed asserts that the feed the test created is gone
// (permanently deleted with it: the packaging service cannot remove a version
// from a view, so deleting the feed is what removes the promoted version).
func checkFeedPromotionDestroyed(s *terraform.State) error {
	c, err := feedPromotionDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_feed" {
			continue
		}
		feedID, projectID := rs.Primary.ID, rs.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			var project *string
			if projectID != "" {
				project = &projectID
			}
			f, getErr := c.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{FeedId: &feedID, Project: project})
			if getErr != nil {
				return nil // 404: gone
			}
			if f != nil && f.DeletedDate != nil {
				return nil
			}
			return fmt.Errorf("feed %s still exists after destroy", feedID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func feedPromotionImportID(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[feedPromotionNode]
	if !ok {
		return "", fmt.Errorf("%s not in state", feedPromotionNode)
	}
	return rs.Primary.ID, nil
}

func hclFeedPromotionFeed(feedName string, projectScoped bool) string {
	if projectScoped {
		return fmt.Sprintf(`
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
	}
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q

  features {
    permanent_delete = true
  }
}
`, feedName)
}

func hclFeedPromotion(feedName string, c feedPromotionCase, view string) string {
	project := ""
	if c.projectScoped {
		project = "\n  project_id      = betterado_feed.test.project_id"
	}
	return hclFeedPromotionFeed(feedName, c.projectScoped) + fmt.Sprintf(`
resource "betterado_feed_package_version_promotion" "test" {
  feed_id         = betterado_feed.test.id%[1]s
  protocol        = %[2]q
  package_name    = %[3]q
  package_version = %[4]q
  view            = %[5]q
}
`, project, c.spec.protocol, c.spec.name, c.spec.version, view)
}

// runFeedPromotionAcceptance is the shared body of every protocol's test:
// publish a package into a fresh feed, promote it into a view, check by API
// read-back, re-plan, promote it into a second view (a replacement: the
// service cannot remove a version from a view, so the first membership stays),
// import it, and destroy the feed.
func runFeedPromotionAcceptance(t *testing.T, c feedPromotionCase) {
	feedName := testutils.GenerateResourceName()
	spec := c.spec

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedPromotionDestroyed,
		Steps: []resource.TestStep{
			{
				// The feed exists and the package is published into it.
				Config: hclFeedPromotionFeed(feedName, c.projectScoped),
				Check:  feedPromotionPushCheck(spec),
			},
			{
				Config: hclFeedPromotion(feedName, c, feedPromotionFirstView),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(feedPromotionNode, "protocol", spec.protocol),
					resource.TestCheckResourceAttr(feedPromotionNode, "package_name", spec.name),
					resource.TestCheckResourceAttr(feedPromotionNode, "package_version", spec.version),
					resource.TestCheckResourceAttr(feedPromotionNode, "view", feedPromotionFirstView),
					resource.TestCheckResourceAttrSet(feedPromotionNode, "view_id"),
					resource.TestCheckResourceAttrSet(feedPromotionNode, "id"),
					feedPromotionMembershipCheck(spec, feedPromotionFirstView, true, true),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclFeedPromotion(feedName, c, feedPromotionFirstView),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Every argument forces a new resource: naming another view
			// replaces the promotion. The old membership cannot be undone, so
			// the version is now in both views.
			{
				Config: hclFeedPromotion(feedName, c, feedPromotionSecondView),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(feedPromotionNode, "view", feedPromotionSecondView),
					feedPromotionMembershipCheck(spec, feedPromotionSecondView, true, false),
					feedPromotionMembershipCheck(spec, feedPromotionFirstView, true, false),
				),
			},
			{
				ResourceName:      feedPromotionNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: feedPromotionImportID,
			},
		},
	})
}

func TestAccFeedPackageVersionPromotion_npm(t *testing.T) {
	runFeedPromotionAcceptance(t, feedPromotionCase{spec: feedPromotionPackageSpec{protocol: "npm", name: "betterado-promo", version: "1.2.3"}})
}

func TestAccFeedPackageVersionPromotion_npmScopedProjectFeed(t *testing.T) {
	runFeedPromotionAcceptance(t, feedPromotionCase{
		spec:          feedPromotionPackageSpec{protocol: "npm", name: "@betterado/promo", version: "2.0.0"},
		projectScoped: true,
	})
}

func TestAccFeedPackageVersionPromotion_nuget(t *testing.T) {
	runFeedPromotionAcceptance(t, feedPromotionCase{spec: feedPromotionPackageSpec{protocol: "nuget", name: "Betterado.Promo", version: "1.0.0"}})
}

func TestAccFeedPackageVersionPromotion_maven(t *testing.T) {
	runFeedPromotionAcceptance(t, feedPromotionCase{spec: feedPromotionPackageSpec{protocol: "maven", name: "io.betterado:promo", version: "1.0.0"}})
}

func TestAccFeedPackageVersionPromotion_pypi(t *testing.T) {
	runFeedPromotionAcceptance(t, feedPromotionCase{spec: feedPromotionPackageSpec{protocol: "pypi", name: "betterado-promo", version: "1.0.0"}})
}

// TestAccFeedPackageVersionPromotion_universalNotPublished reaches the
// Universal Packages route without a published package: promoting a version
// that does not exist must fail with the not-found error, not succeed and not
// time out. It covers the part of the Universal route a test can exercise
// without the Azure DevOps CLI.
func TestAccFeedPackageVersionPromotion_universalNotPublished(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	c := feedPromotionCase{spec: feedPromotionPackageSpec{protocol: "upack", name: "betterado-promo-missing", version: "1.0.0"}}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedPromotionDestroyed,
		Steps: []resource.TestStep{{
			Config:      hclFeedPromotion(feedName, c, feedPromotionFirstView),
			ExpectError: regexp.MustCompile(`Package version not found`),
		}},
	})
}

// TestAccFeedPackageVersionPromotion_universal promotes a Universal Package
// version the operator has already published: a Universal Package can only be
// pushed with the Azure DevOps CLI (`az artifacts universal publish`), not
// over plain HTTP, so there is nothing for the test to push itself.
//
// Prerequisites (skipped when absent): AZDO_TEST_UPACK_FEED_ID, a feed of the
// organisation holding a Universal Package; AZDO_TEST_UPACK_PACKAGE and
// AZDO_TEST_UPACK_VERSION, that package and one of its versions;
// optionally AZDO_TEST_UPACK_PROJECT_ID for a project-scoped feed. The test
// adds the version to the Prerelease view; the service cannot take it out
// again, so use a package version whose view membership does not matter.
func TestAccFeedPackageVersionPromotion_universal(t *testing.T) {
	feedID := os.Getenv("AZDO_TEST_UPACK_FEED_ID")
	name := os.Getenv("AZDO_TEST_UPACK_PACKAGE")
	version := os.Getenv("AZDO_TEST_UPACK_VERSION")
	if feedID == "" || name == "" || version == "" {
		t.Skip("Universal package prerequisite AZDO_TEST_UPACK_FEED_ID / AZDO_TEST_UPACK_PACKAGE / AZDO_TEST_UPACK_VERSION not set")
	}
	projectID := os.Getenv("AZDO_TEST_UPACK_PROJECT_ID")
	spec := feedPromotionPackageSpec{protocol: "upack", name: name, version: version}
	project := "null"
	if projectID != "" {
		project = fmt.Sprintf("%q", projectID)
	}
	config := fmt.Sprintf(`
resource "betterado_feed_package_version_promotion" "test" {
  feed_id         = %[1]q
  project_id      = %[2]s
  protocol        = "upack"
  package_name    = %[3]q
  package_version = %[4]q
  view            = %[5]q
}
`, feedID, project, name, version, feedPromotionSecondView)

	memberCheck := func(want bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			names, _, err := feedPromotionViewsOf(projectID, feedID, spec)
			if err != nil {
				return err
			}
			if got := feedPromotionContains(names, feedPromotionSecondView); got != want {
				return fmt.Errorf("member of %s = %v, want %v (views: %v)", feedPromotionSecondView, got, want, names)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// Nothing to check after destroy: the promotion cannot be undone.
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(feedPromotionNode, "view_id"),
					memberCheck(true),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: feedPromotionNode, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: feedPromotionImportID},
		},
	})
}

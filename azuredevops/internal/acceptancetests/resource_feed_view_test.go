//go:build (all || resource_feed_view) && !exclude_resource_feed_view

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// feedViewTestConfig is a project-scoped feed in the shared fixture project with
// one view.
func feedViewTestConfig(feedName, viewName, visibility string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}

resource "betterado_feed_view" "test" {
  feed_id    = betterado_feed.test.id
  project_id = data.betterado_project.test.id
  name       = %[2]q
  visibility = %[3]q
}
`, feedName, viewName, visibility, SharedFixtureProjectName)
}

// TestAccFeedViewResource_basic creates a view with a non-default visibility,
// reads every attribute back from the service, renames it in place, changes its
// visibility, imports it and checks the view is gone after destroy.
func TestAccFeedViewResource_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	viewName := "view" + strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")
	renamed := viewName + "-r"
	tf := "betterado_feed_view.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedViewDestroyed,
		Steps: []resource.TestStep{
			{
				Config: feedViewTestConfig(feedName, viewName, "collection"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPair(tf, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttr(tf, "name", viewName),
					resource.TestCheckResourceAttr(tf, "visibility", "collection"),
					resource.TestCheckResourceAttrSet(tf, "type"),
					checkFeedViewLive(tf, viewName, feedapi.FeedVisibilityValues.Collection),
				),
			},
			{
				Config:             feedViewTestConfig(feedName, viewName, "collection"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: feedViewImportID(tf),
			},
			// Rename and change visibility in place: the view keeps its id.
			{
				Config: feedViewTestConfig(feedName, renamed, "private"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", renamed),
					resource.TestCheckResourceAttr(tf, "visibility", "private"),
					checkFeedViewLive(tf, renamed, feedapi.FeedVisibilityValues.Private),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
			},
			{
				Config:             feedViewTestConfig(feedName, renamed, "private"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// feedViewOrgFeedConfig is an organisation-scoped feed with one view; an empty
// visibility leaves the attribute to the service.
func feedViewOrgFeedConfig(feedName, viewName, visibility string) string {
	vis := ""
	if visibility != "" {
		vis = fmt.Sprintf("visibility = %q", visibility)
	}
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q
}

resource "betterado_feed_view" "test" {
  feed_id = betterado_feed.test.id
  name    = %[2]q
  %[3]s
}
`, feedName, viewName, vis)
}

// TestAccFeedViewResource_orgFeed creates a view of an organisation-scoped feed
// without naming a visibility, reads the service's default back, then sets the
// organization visibility; the view imports by "<feedId>/<viewId>".
func TestAccFeedViewResource_orgFeed(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	viewName := "view" + strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")
	tf := "betterado_feed_view.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedViewDestroyed,
		Steps: []resource.TestStep{
			{
				Config: feedViewOrgFeedConfig(feedName, viewName, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", viewName),
					resource.TestCheckResourceAttr(tf, "type", "release"),
					resource.TestCheckResourceAttrSet(tf, "visibility"),
					resource.TestCheckNoResourceAttr(tf, "project_id"),
				),
			},
			{Config: feedViewOrgFeedConfig(feedName, viewName, ""), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: feedViewOrgFeedConfig(feedName, viewName, "organization"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "visibility", "organization"),
					checkFeedViewLive(tf, viewName, feedapi.FeedVisibilityValues.Organization),
				),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[tf]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", tf)
					}
					return rs.Primary.Attributes["feed_id"] + "/" + rs.Primary.ID, nil
				},
			},
		},
	})
}

// feedViewStableReads is how many consecutive reads must agree before a
// read-back is trusted.
const feedViewStableReads = 4

func feedViewImportID(tf string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tf]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tf)
		}
		a := rs.Primary.Attributes
		return a["project_id"] + "/" + a["feed_id"] + "/" + rs.Primary.ID, nil
	}
}

// checkFeedViewLive reads the view from the service and compares name and visibility.
func checkFeedViewLive(tf, name string, visibility feedapi.FeedVisibility) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tf]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tf)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the API client: %w", err)
		}
		feedID, projectID, viewID := rs.Primary.Attributes["feed_id"], rs.Primary.Attributes["project_id"], rs.Primary.ID
		// The service serves a write on every replica only after a moment, and
		// replicas can disagree until then: wait until several consecutive reads
		// agree before judging it.
		var view *feedapi.FeedView
		agreeing := 0
		if err := testutils.EventuallyGone(func() error {
			agreeing++
			defer func() {
				if agreeing > 0 && agreeing < feedViewStableReads {
					time.Sleep(time.Second)
				}
			}()
			var gerr error
			view, gerr = clients.FeedClient.GetFeedView(context.Background(), feedapi.GetFeedViewArgs{
				FeedId: &feedID, ViewId: &viewID, Project: nilIfEmptyStr(projectID),
			})
			if gerr != nil {
				agreeing = 0
				return fmt.Errorf("reading view %s: %w", viewID, gerr)
			}
			if view.Name == nil || *view.Name != name {
				agreeing = 0
				return fmt.Errorf("the service reports view name %v, want %q", feedViewStr(view.Name), name)
			}
			if view.Visibility == nil || *view.Visibility != visibility {
				agreeing = 0
				return fmt.Errorf("the service reports visibility %v, want %q", view.Visibility, visibility)
			}
			if agreeing < feedViewStableReads {
				return fmt.Errorf("only %d consecutive reads agree so far", agreeing)
			}
			return nil
		}); err != nil {
			return err
		}
		url := fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/views/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, feedID, viewID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-betterado_feed_view", url, view)
		return nil
	}
}

// checkFeedViewDestroyed asserts that the view is no longer served. A feed that is gone takes its
// views with it, which the service reports as an error on the view too.
func checkFeedViewDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the API client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_feed_view" {
			continue
		}
		feedID, projectID, viewID := rs.Primary.Attributes["feed_id"], rs.Primary.Attributes["project_id"], rs.Primary.ID
		if err := testutils.EventuallyGone(func() error {
			_, verr := clients.FeedClient.GetFeedView(context.Background(), feedapi.GetFeedViewArgs{
				FeedId: &feedID, ViewId: &viewID, Project: nilIfEmptyStr(projectID),
			})
			if verr == nil {
				return fmt.Errorf("view %s of feed %s is still served after destroy", viewID, feedID)
			}
			// The service answers a view that is gone, or whose feed is gone, with an error.
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func feedViewStr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

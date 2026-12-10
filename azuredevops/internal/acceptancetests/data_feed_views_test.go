//go:build (all || data_feed_views) && !exclude_data_feed_views

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedViewsDataSource_lists lists the views a new feed is created with,
// by feed id and by feed name, and finds the feed's default view among them.
func TestAccFeedViewsDataSource_lists(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	cfg := feedListSupportFeedHCL(feedName) + `
data "betterado_feed_views" "by_id" {
  feed_id    = betterado_feed.test.id
  project_id = data.betterado_project.test.id
}

data "betterado_feed_views" "by_name" {
  feed_id    = betterado_feed.test.name
  project_id = data.betterado_project.test.id
}
`
	const byID, byName = "data.betterado_feed_views.by_id", "data.betterado_feed_views.by_name"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedListSupportFeedDestroyed,
		Steps: []resource.TestStep{
			// The service lists no views for a feed in the instant after it is
			// created, so the feed is applied on its own first and the data
			// sources are added in the next step.
			{Config: feedListSupportFeedHCL(feedName)},
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(byName, "id", feedName),
					resource.TestCheckResourceAttr(byID, "views.#", "3"),
					resource.TestCheckResourceAttr(byName, "views.#", "3"),
					func(s *terraform.State) error {
						// A new feed has the implicit Local view and the Prerelease and Release views to promote into.
						want := map[string]string{"Local": "implicit", "Prerelease": "release", "Release": "release"}
						for name, kind := range want {
							i, err := feedListSupportIndexOf(s, byID, "views", "name", name)
							if err != nil {
								return err
							}
							p := fmt.Sprintf("views.%d.", i)
							if got, _ := feedListSupportAttr(s, byID, p+"type"); got != kind {
								return fmt.Errorf("view %s has type %q, want %q", name, got, kind)
							}
							for _, key := range []string{"id", "visibility"} {
								if got, _ := feedListSupportAttr(s, byID, p+key); got == "" {
									return fmt.Errorf("view %s has an empty %s", name, key)
								}
							}
						}
						// The view the service names as the feed's default is one of the listed views.
						res := s.RootModule().Resources["betterado_feed.test"]
						clients, err := getDirectClient()
						if err != nil {
							return fmt.Errorf("getting direct client: %v", err)
						}
						feedID, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
						got, err := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{FeedId: &feedID, Project: feedListSupportNilIfEmpty(projectID)})
						if err != nil || got == nil || got.DefaultViewId == nil {
							return fmt.Errorf("reading the default view of feed %s: %v", feedID, err)
						}
						j, err := feedListSupportIndexOf(s, byID, "views", "id", got.DefaultViewId.String())
						if err != nil {
							return fmt.Errorf("the default view of the feed: %w", err)
						}
						if name, _ := feedListSupportAttr(s, byID, fmt.Sprintf("views.%d.name", j)); name != "Local" {
							return fmt.Errorf("the default view is %q, a new feed's is Local", name)
						}
						return nil
					},
					feedViewsDataSourceEvidence("betterado_feed.test"),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// feedViewsDataSourceEvidence records the service's own answer for the feed's views.
func feedViewsDataSourceEvidence(feedNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return nil
		}
		feedID, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort
		}
		views, err := clients.FeedClient.GetFeedViews(context.Background(), feedapi.GetFeedViewsArgs{FeedId: &feedID, Project: feedListSupportNilIfEmpty(projectID)})
		if err != nil || views == nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-views",
			feedListSupportFeedsURL(projectID)+"/"+feedID+"/views?api-version=7.1", views)
		return nil
	}
}

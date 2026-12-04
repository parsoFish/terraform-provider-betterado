//go:build (all || data_feed_view) && !exclude_data_feed_view

package acceptancetests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedViewDataSource_byNameAndID reads a view of a project-scoped feed by
// name and by id and compares both with the resource that created it.
func TestAccFeedViewDataSource_byNameAndID(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	viewName := "view" + strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")
	byName, byID := "data.betterado_feed_view.by_name", "data.betterado_feed_view.by_id"
	res := "betterado_feed_view.test"

	cfg := feedViewTestConfig(feedName, viewName, "collection") + `
data "betterado_feed_view" "by_name" {
  feed_id    = betterado_feed.test.id
  project_id = data.betterado_project.test.id
  name       = betterado_feed_view.test.name
}

data "betterado_feed_view" "by_id" {
  feed_id    = betterado_feed.test.id
  project_id = data.betterado_project.test.id
  view_id    = betterado_feed_view.test.id
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedViewDestroyed,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byName, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byName, "view_id", res, "id"),
					resource.TestCheckResourceAttr(byName, "name", viewName),
					resource.TestCheckResourceAttr(byName, "visibility", "collection"),
					resource.TestCheckResourceAttr(byName, "type", "release"),
					resource.TestCheckResourceAttrPair(byID, "id", res, "id"),
					resource.TestCheckResourceAttr(byID, "name", viewName),
					resource.TestCheckResourceAttr(byID, "visibility", "collection"),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccFeedViewDataSource_defaultViews reads the Release and Local views every
// feed is created with.
func TestAccFeedViewDataSource_defaultViews(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	cfg := fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %q
}

data "betterado_feed_view" "release" {
  feed_id = betterado_feed.test.id
  name    = "Release"
}

data "betterado_feed_view" "local" {
  feed_id = betterado_feed.test.id
  name    = "Local"
}
`, feedName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.betterado_feed_view.release", "id"),
					resource.TestCheckResourceAttr("data.betterado_feed_view.release", "name", "Release"),
					resource.TestCheckResourceAttrSet("data.betterado_feed_view.release", "visibility"),
					resource.TestCheckResourceAttrSet("data.betterado_feed_view.local", "id"),
					resource.TestCheckResourceAttrSet("data.betterado_feed_view.local", "type"),
				),
			},
		},
	})
}

//go:build (all || data_feed_ids) && !exclude_data_feed_ids

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedIdsDataSource_listsTheFeedsOfAProjectAndTheOrganisation creates a
// feed in the shared fixture project and asserts both the project-scoped and the
// organisation-wide listing report it with its id, name and project. Other
// feeds exist in the organisation, so it looks the new one up by name.
func TestAccFeedIdsDataSource_listsTheFeedsOfAProjectAndTheOrganisation(t *testing.T) {
	feedName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedPackagesCheckFeedsGone,
		Steps: []resource.TestStep{
			{
				Config: hclFeedIdsDataSource(feedName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_feed_ids.project", "id", "betterado_feed.test", "project_id"),
					resource.TestCheckResourceAttr("data.betterado_feed_ids.organization", "id", "organization"),
					checkFeedIdsListsFeed("data.betterado_feed_ids.project", feedName),
					checkFeedIdsListsFeed("data.betterado_feed_ids.organization", feedName),
					captureFeedIdsEvidence("data.betterado_feed_ids.project"),
				),
			},
			// Idempotency — no perpetual diff.
			{
				Config:             hclFeedIdsDataSource(feedName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkFeedIdsListsFeed asserts the data source at node lists exactly one feed
// named feedName, with the id and project of betterado_feed.test.
func checkFeedIdsListsFeed(node, feedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		feed, ok := s.RootModule().Resources["betterado_feed.test"]
		if !ok {
			return fmt.Errorf("betterado_feed.test not found in state")
		}
		count, err := strconv.Atoi(ds.Primary.Attributes["feeds.#"])
		if err != nil {
			return fmt.Errorf("%s has no feeds.#: %w", node, err)
		}
		found := 0
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("feeds.%d.", i)
			if ds.Primary.Attributes[prefix+"name"] != feedName {
				continue
			}
			found++
			if got := ds.Primary.Attributes[prefix+"id"]; got != feed.Primary.ID {
				return fmt.Errorf("%s lists feed %q with id %s, want %s", node, feedName, got, feed.Primary.ID)
			}
			if got, want := ds.Primary.Attributes[prefix+"project_id"], feed.Primary.Attributes["project_id"]; got != want {
				return fmt.Errorf("%s lists feed %q in project %s, want %s", node, feedName, got, want)
			}
			if ds.Primary.Attributes[prefix+"project_name"] != SharedFixtureProjectName {
				return fmt.Errorf("%s lists feed %q in project %q, want %q", node, feedName, ds.Primary.Attributes[prefix+"project_name"], SharedFixtureProjectName)
			}
		}
		if found != 1 {
			return fmt.Errorf("%s lists feed %q %d times, want once (of %d feeds)", node, feedName, found, count)
		}
		return nil
	}
}

// captureFeedIdsEvidence does a real GET of the FeedIds route and persists the
// response as live evidence. Best-effort: it never fails the test.
func captureFeedIdsEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		projectID := ds.Primary.ID
		ids, err := clients.FeedPackagesClient.GetFeedIds(context.Background(), projectID)
		if err != nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		feedsURL := strings.Replace(orgURL, "https://dev.azure.com/", "https://feeds.dev.azure.com/", 1)
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-ids",
			fmt.Sprintf("%s/%s/_apis/Packaging/FeedIds?api-version=7.1-preview.1", feedsURL, projectID), ids)
		return nil
	}
}

func hclFeedIdsDataSource(feedName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}

data "betterado_feed_ids" "project" {
  project_id = betterado_feed.test.project_id

  depends_on = [betterado_feed.test]
}

data "betterado_feed_ids" "organization" {
  depends_on = [betterado_feed.test]
}
`, feedName, SharedFixtureProjectName)
}

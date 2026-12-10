//go:build (all || resource_feed_retention_policy) && !exclude_resource_feed_retention_policy

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccFeedRetentionPolicy_basic exercises betterado_feed_retention_policy on
// an org-scoped feed: create with non-default values, read-back, idempotent
// re-plan, an update step, an import step, destroy.
func TestAccFeedRetentionPolicy_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed_retention_policy.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedRetentionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedRetentionPolicyOrgScoped(feedName, 25, 45),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "count_limit", "25"),
					resource.TestCheckResourceAttr(tfNode, "days_to_keep_recently_downloaded_packages", "45"),
					resource.TestCheckNoResourceAttr(tfNode, "project_id"),
					checkFeedRetentionPolicyLive(tfNode, 25, 45),
				),
			},
			{
				Config:             hclFeedRetentionPolicyOrgScoped(feedName, 25, 45),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedRetentionPolicyOrgScoped(feedName, 30, 60),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "count_limit", "30"),
					resource.TestCheckResourceAttr(tfNode, "days_to_keep_recently_downloaded_packages", "60"),
					checkFeedRetentionPolicyLive(tfNode, 30, 60),
				),
			},
			{
				Config:             hclFeedRetentionPolicyOrgScoped(feedName, 30, 60),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccFeedRetentionPolicy_projectScoped exercises the resource on a
// project-scoped feed in the shared fixture project, including the
// <projectId>/<feedId> import form.
func TestAccFeedRetentionPolicy_projectScoped(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	tfNode := "betterado_feed_retention_policy.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkFeedRetentionPolicyDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclFeedRetentionPolicyProjectScoped(feedName, 12, 34),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.test", "id"),
					resource.TestCheckResourceAttr(tfNode, "count_limit", "12"),
					resource.TestCheckResourceAttr(tfNode, "days_to_keep_recently_downloaded_packages", "34"),
					checkFeedRetentionPolicyLive(tfNode, 12, 34),
				),
			},
			{
				Config:             hclFeedRetentionPolicyProjectScoped(feedName, 12, 34),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeedRetentionPolicyProjectScoped(feedName, 13, 35),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "count_limit", "13"),
					resource.TestCheckResourceAttr(tfNode, "days_to_keep_recently_downloaded_packages", "35"),
					checkFeedRetentionPolicyLive(tfNode, 13, 35),
				),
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
					return res.Primary.Attributes["project_id"] + "/" + res.Primary.Attributes["feed_id"], nil
				},
			},
		},
	})
}

// checkFeedRetentionPolicyLive reads the policy from the API and asserts it
// carries the wanted values, then captures the response as live evidence.
func checkFeedRetentionPolicyLive(tfNode string, wantCount, wantDays int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		feedID := res.Primary.Attributes["feed_id"]
		projectID := res.Primary.Attributes["project_id"]

		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("getting direct client: %v", err)
		}
		policy, err := clients.FeedClient.GetFeedRetentionPolicies(context.Background(), feedapi.GetFeedRetentionPoliciesArgs{
			FeedId:  &feedID,
			Project: feedRetentionPolicyNilIfEmpty(projectID),
		})
		if err != nil {
			return fmt.Errorf("reading retention policy of feed %s: %v", feedID, err)
		}
		if policy == nil || policy.CountLimit == nil || policy.DaysToKeepRecentlyDownloadedPackages == nil {
			return fmt.Errorf("retention policy of feed %s is empty, want count_limit=%d days=%d", feedID, wantCount, wantDays)
		}
		if *policy.CountLimit != wantCount || *policy.DaysToKeepRecentlyDownloadedPackages != wantDays {
			return fmt.Errorf("retention policy of feed %s is count_limit=%d days=%d, want %d/%d",
				feedID, *policy.CountLimit, *policy.DaysToKeepRecentlyDownloadedPackages, wantCount, wantDays)
		}

		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/packaging/feeds/%s/retentionpolicies?api-version=7.1-preview.1", orgURL, feedID)
		if projectID != "" {
			url = fmt.Sprintf("%s/%s/_apis/packaging/feeds/%s/retentionpolicies?api-version=7.1-preview.1", orgURL, projectID, feedID)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feed-retention-policy", url, policy)
		return nil
	}
}

func hclFeedRetentionPolicyOrgScoped(feedName string, count, days int) string {
	return fmt.Sprintf(`
resource "betterado_feed" "test" {
  name = %[1]q

  features {
    permanent_delete = true
  }
}

resource "betterado_feed_retention_policy" "test" {
  feed_id                                   = betterado_feed.test.id
  count_limit                               = %[2]d
  days_to_keep_recently_downloaded_packages = %[3]d
}
`, feedName, count, days)
}

func hclFeedRetentionPolicyProjectScoped(feedName string, count, days int) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id

  features {
    permanent_delete = true
  }
}

resource "betterado_feed_retention_policy" "test" {
  feed_id                                   = betterado_feed.test.id
  project_id                                = data.betterado_project.test.id
  count_limit                               = %[2]d
  days_to_keep_recently_downloaded_packages = %[3]d
}
`, feedName, count, days, SharedFixtureProjectName)
}

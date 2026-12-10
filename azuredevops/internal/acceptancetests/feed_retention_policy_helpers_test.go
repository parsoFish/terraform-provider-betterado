//go:build all || resource_feed_retention_policy || data_feed_retention_policy

package acceptancetests

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Helpers shared by the resource and data source acceptance tests of
// betterado_feed_retention_policy. Its tag is the union of both test files'
// tags, so either compiles on its own.

// checkFeedRetentionPolicyDestroyed asserts that no betterado_feed_retention_policy
// is still served by the API after destroy. A 404 (the feed is gone) and an
// empty policy both count as gone; any other error fails the check.
func checkFeedRetentionPolicyDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_feed_retention_policy" {
			continue
		}
		feedID := res.Primary.Attributes["feed_id"]
		projectID := res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			policy, err := clients.FeedClient.GetFeedRetentionPolicies(context.Background(), feedapi.GetFeedRetentionPoliciesArgs{
				FeedId:  &feedID,
				Project: feedRetentionPolicyNilIfEmpty(projectID),
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("reading retention policy of feed %s: %v", feedID, err)
			}
			if policy != nil && (policy.CountLimit != nil || policy.DaysToKeepRecentlyDownloadedPackages != nil) {
				return fmt.Errorf("retention policy of feed %s should not exist after destroy", feedID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// feedRetentionPolicyNilIfEmpty returns nil for an empty project (an org-scoped
// feed) and a pointer to s otherwise.
func feedRetentionPolicyNilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

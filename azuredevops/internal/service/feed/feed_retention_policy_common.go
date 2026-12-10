package feed

import (
	"context"
	"errors"
	"fmt"
	"time"

	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// feedRetentionPolicySettleInterval and feedRetentionPolicySettleTimeout bound
	// how long a write waits for the retention policy read to reflect it.
	feedRetentionPolicySettleInterval = time.Second
	feedRetentionPolicySettleTimeout  = 60 * time.Second
)

// errFeedRetentionPolicyFeedNotFound marks a read answered with 404: the feed
// (or its project) does not exist.
var errFeedRetentionPolicyFeedNotFound = errors.New("feed not found")

// feedRetentionPolicyFetch reads the retention policy of a feed. The service
// answers a feed without a policy (never set, or deleted) with 200 and an empty
// body: that is a nil policy and no error. A missing feed (404) is an error
// wrapping errFeedRetentionPolicyFeedNotFound. Any other failure is returned as
// an error and is never read as "gone".
func feedRetentionPolicyFetch(ctx context.Context, c feedapi.Client, feedID, projectID string) (*feedapi.FeedRetentionPolicy, error) {
	got, err := c.GetFeedRetentionPolicies(ctx, feedapi.GetFeedRetentionPoliciesArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, fmt.Errorf("reading feed retention policy for feed %s: %w", feedID, errFeedRetentionPolicyFeedNotFound)
		}
		return nil, fmt.Errorf("reading feed retention policy for feed %s: %w", feedID, err)
	}
	if got == nil || (got.CountLimit == nil && got.DaysToKeepRecentlyDownloadedPackages == nil) {
		return nil, nil
	}
	return got, nil
}

// feedRetentionPolicyComplete reports whether a write response carries both
// values, so state can be built from it without a read.
func feedRetentionPolicyComplete(p *feedapi.FeedRetentionPolicy) bool {
	return p != nil && p.CountLimit != nil && p.DaysToKeepRecentlyDownloadedPackages != nil
}

// feedRetentionPolicySettle polls the read until it reflects the written
// values, the context ends or the timeout passes.
func feedRetentionPolicySettle(ctx context.Context, c feedapi.Client, feedID, projectID string, wantCount, wantDays int, interval, timeout time.Duration) (*feedapi.FeedRetentionPolicy, error) {
	return retry.UntilValue(ctx, retry.Options{
		What: fmt.Sprintf("the retention policy of feed %s to reflect count_limit=%d, days_to_keep_recently_downloaded_packages=%d",
			feedID, wantCount, wantDays),
		Timeout:  timeout,
		Interval: interval,
	}, func(ctx context.Context) (*feedapi.FeedRetentionPolicy, bool, error) {
		got, err := feedRetentionPolicyFetch(ctx, c, feedID, projectID)
		if err != nil {
			return nil, false, err
		}
		return got, feedRetentionPolicyComplete(got) &&
			*got.CountLimit == wantCount && *got.DaysToKeepRecentlyDownloadedPackages == wantDays, nil
	})
}

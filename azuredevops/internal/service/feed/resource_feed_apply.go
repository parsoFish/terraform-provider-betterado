package feed

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

var (
	// feedRestorePollInterval and feedRestoreTimeout bound the wait for a
	// restored feed to stop reading as deleted (the service is eventually
	// consistent). Variables so tests can shorten them.
	feedRestorePollInterval time.Duration // zero: the retry package's default
	feedRestoreTimeout      time.Duration // zero: the retry package's default
)

// patchFeed sends one PATCH and returns the feed the service answered with.
func (r *feedFrameworkResource) patchFeed(feedID string, projectID string, body *feedapi.FeedUpdate) (*feedapi.Feed, error) {
	updated, err := r.client.FeedClient.UpdateFeed(r.client.Ctx, feedapi.UpdateFeedArgs{
		Feed:    body,
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
	})
	if err != nil {
		return nil, err
	}
	if updated == nil || updated.Id == nil {
		return nil, fmt.Errorf("the service returned no feed")
	}
	return updated, nil
}

// applyUpdate takes `current` (the feed as last known) to `plan` and returns
// the resulting model, built from the last write's own response. Enabling a
// feed is sent first and disabling it last, each on its own, because the
// service refuses to combine a disable with other changes.
func (r *feedFrameworkResource) applyUpdate(ctx context.Context, plan, current feedModel) (feedModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	feedID, projectID := current.ID.ValueString(), current.ProjectID.ValueString()

	enabledChanged := feedKnownBool(plan.IsEnabled) && !plan.IsEnabled.Equal(current.IsEnabled)
	enable := enabledChanged && plan.IsEnabled.ValueBool()
	disable := enabledChanged && !plan.IsEnabled.ValueBool()

	var last *feedapi.Feed
	send := func(body *feedapi.FeedUpdate) bool {
		f, err := r.patchFeed(feedID, projectID, body)
		if err != nil {
			diags.AddError("Update error", fmt.Sprintf("updating feed %s: %s", feedID, err))
			return false
		}
		last = f
		return true
	}

	if enable {
		on := true
		if !send(&feedapi.FeedUpdate{IsEnabled: &on}) {
			return current, diags
		}
	}
	body, d := feedUpdateBody(ctx, plan, current)
	diags.Append(d...)
	if diags.HasError() {
		return current, diags
	}
	if body != nil && !send(body) {
		return current, diags
	}
	if disable {
		off := false
		if !send(&feedapi.FeedUpdate{IsEnabled: &off}) {
			return current, diags
		}
	}
	if last == nil {
		// Nothing was written (only the features block changed): read the
		// feed so every computed attribute is known.
		got, err := r.client.FeedClient.GetFeed(r.client.Ctx, feedapi.GetFeedArgs{FeedId: &feedID, Project: nilIfEmpty(projectID)})
		if err != nil || got == nil || got.Id == nil {
			diags.AddError("Read error", fmt.Sprintf("reading feed %s after update: %v", feedID, err))
			return current, diags
		}
		last = got
	}
	final, d := feedFlatten(ctx, plan, last)
	diags.Append(d...)
	return final, diags
}

// applyFollowUp sends what a create body cannot carry: allow_upstream_name_conflict,
// default_view_id and a disabled is_enabled. `current` is the model flattened
// from the create response.
func (r *feedFrameworkResource) applyFollowUp(ctx context.Context, plan, current feedModel) (feedModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	feedID, projectID := current.ID.ValueString(), current.ProjectID.ValueString()

	last := (*feedapi.Feed)(nil)
	body, err := feedUpdateOnlyBody(plan)
	if err != nil {
		diags.AddError("Update error", err.Error())
		return current, diags
	}
	if body != nil {
		f, err := r.patchFeed(feedID, projectID, body)
		if err != nil {
			diags.AddError("Update error", fmt.Sprintf("updating new feed %s: %s", feedID, err))
			return current, diags
		}
		last = f
	}
	if feedKnownBool(plan.IsEnabled) && !plan.IsEnabled.ValueBool() {
		off := false
		f, err := r.patchFeed(feedID, projectID, &feedapi.FeedUpdate{IsEnabled: &off})
		if err != nil {
			diags.AddError("Update error", fmt.Sprintf("disabling new feed %s: %s", feedID, err))
			return current, diags
		}
		last = f
	}
	if last == nil {
		return finalizeCreated(plan, current), diags
	}
	final, d := feedFlatten(ctx, plan, last)
	diags.Append(d...)
	return final, diags
}

// finalizeCreated returns the created model carrying the plan-only values.
func finalizeCreated(plan, current feedModel) feedModel {
	current.AllowUpstreamNameConflict = plan.AllowUpstreamNameConflict
	current.Features = plan.Features
	return current
}

// waitFeedRestored polls until a restored feed no longer reads as deleted.
func (r *feedFrameworkResource) waitFeedRestored(ctx context.Context, name, projectID string) (*feedapi.Feed, error) {
	var lastErr error
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("feed %s to read as restored", name),
		Timeout:  feedRestoreTimeout,
		Interval: feedRestorePollInterval,
	}, func(ctx context.Context) (*feedapi.Feed, bool, error) {
		got, err := r.client.FeedClient.GetFeed(ctx, feedapi.GetFeedArgs{FeedId: &name, Project: nilIfEmpty(projectID)})
		lastErr = err
		return got, err == nil && got != nil && got.Id != nil && got.DeletedDate == nil, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			if lastErr != nil {
				return fmt.Sprintf("feed still not readable after restore: %v", lastErr)
			}
			return fmt.Sprintf("feed still reads as deleted %s after restore", t.Timeout)
		})
	}
	return got, nil
}

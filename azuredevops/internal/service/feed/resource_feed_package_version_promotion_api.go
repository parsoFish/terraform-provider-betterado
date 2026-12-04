package feed

import (
	"context"
	"fmt"
	"strings"
	"time"

	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// The service is eventually consistent after a package version is added to or
// removed from a view, so both write paths poll the read side until it agrees
// with what was written. Variables so a unit test can shorten them.
var (
	feedPromotionPollInterval = 2 * time.Second
	feedPromotionPollTimeout  = 2 * time.Minute
)

// feedPromotionPackagesPageSize is the page size used when listing the packages
// of a feed to find one by name.
const feedPromotionPackagesPageSize = 100

// feedPromotionKey identifies one package version in one feed.
type feedPromotionKey struct {
	projectID   string
	feedID      string
	protocol    string
	packageName string
	version     string
}

// feedPromotionLookup is what the feed API says about one package version.
type feedPromotionLookup struct {
	// found is false when the feed, the package or the version does not exist
	// (or the version is deleted).
	found bool
	views []feedapi.FeedView
}

// view returns the view of the version that matches viewID (the id, preferred)
// or viewName (case-insensitive), or nil.
func (l feedPromotionLookup) view(viewID, viewName string) *feedapi.FeedView {
	for i := range l.views {
		v := l.views[i]
		if viewID != "" && v.Id != nil && strings.EqualFold(v.Id.String(), viewID) {
			return &l.views[i]
		}
	}
	if viewID != "" {
		return nil
	}
	for i := range l.views {
		v := l.views[i]
		if viewName != "" && v.Name != nil && strings.EqualFold(*v.Name, viewName) {
			return &l.views[i]
		}
	}
	return nil
}

// feedPromotionLookupVersion lists the packages of the feed by name and returns
// the views of the requested version. A missing feed (404) is reported as not
// found; every other error is returned.
func feedPromotionLookupVersion(ctx context.Context, fc feedapi.Client, key feedPromotionKey) (feedPromotionLookup, error) {
	top := feedPromotionPackagesPageSize
	for skip := 0; ; skip += top {
		includeAll := true
		packages, err := fc.GetPackages(ctx, feedapi.GetPackagesArgs{
			FeedId:             &key.feedID,
			Project:            nilIfEmpty(key.projectID),
			ProtocolType:       &key.protocol,
			PackageNameQuery:   &key.packageName,
			IncludeAllVersions: &includeAll,
			Top:                &top,
			Skip:               &skip,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return feedPromotionLookup{}, nil
			}
			return feedPromotionLookup{}, fmt.Errorf("listing %s packages of feed %s: %w", key.protocol, key.feedID, err)
		}
		if packages == nil {
			return feedPromotionLookup{}, nil
		}
		for _, p := range *packages {
			if !feedPromotionNameMatches(p, key.packageName) || p.Versions == nil {
				continue
			}
			for _, v := range *p.Versions {
				if !feedPromotionVersionMatches(v, key.version) {
					continue
				}
				if v.IsDeleted != nil && *v.IsDeleted {
					return feedPromotionLookup{}, nil
				}
				result := feedPromotionLookup{found: true}
				if v.Views != nil {
					result.views = append(result.views, *v.Views...)
				}
				return result, nil
			}
			return feedPromotionLookup{}, nil
		}
		if len(*packages) < top {
			return feedPromotionLookup{}, nil
		}
	}
}

func feedPromotionNameMatches(p feedapi.Package, name string) bool {
	return (p.Name != nil && strings.EqualFold(*p.Name, name)) ||
		(p.NormalizedName != nil && strings.EqualFold(*p.NormalizedName, name))
}

func feedPromotionVersionMatches(v feedapi.MinimalPackageVersion, version string) bool {
	return (v.Version != nil && strings.EqualFold(*v.Version, version)) ||
		(v.NormalizedVersion != nil && strings.EqualFold(*v.NormalizedVersion, version))
}

// feedPromotionResolveView finds the view of the feed that is named or has the
// id viewRef, so the write can send an id and a later rename of the view does
// not break the match.
func feedPromotionResolveView(ctx context.Context, fc feedapi.Client, projectID, feedID, viewRef string) (*feedapi.FeedView, error) {
	views, err := fc.GetFeedViews(ctx, feedapi.GetFeedViewsArgs{FeedId: &feedID, Project: nilIfEmpty(projectID)})
	if err != nil {
		return nil, fmt.Errorf("listing views of feed %s: %w", feedID, err)
	}
	var names []string
	if views != nil {
		for i := range *views {
			v := (*views)[i]
			if v.Id != nil && strings.EqualFold(v.Id.String(), viewRef) {
				return &(*views)[i], nil
			}
			if v.Name != nil {
				if strings.EqualFold(*v.Name, viewRef) {
					return &(*views)[i], nil
				}
				names = append(names, *v.Name)
			}
		}
	}
	return nil, fmt.Errorf("feed %s has no view with the id or name %q (views: %s)", feedID, viewRef, strings.Join(names, ", "))
}

// feedPromotionPoll calls check every feedPromotionPollInterval until it
// reports done, returns an error, the context ends or the timeout passes.
func feedPromotionPoll(ctx context.Context, what string, check func() (bool, error)) error {
	deadline := time.NewTimer(feedPromotionPollTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(feedPromotionPollInterval)
	defer ticker.Stop()
	for {
		done, err := check()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w", what, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("timed out after %s waiting for %s", feedPromotionPollTimeout, what)
		case <-ticker.C:
		}
	}
}

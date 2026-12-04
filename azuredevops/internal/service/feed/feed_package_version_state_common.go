package feed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
)

// Shared by betterado_feed_package_version_deprecation and
// betterado_feed_package_version_listing: the identity of one published package
// version, its import id, and the bounded wait for the service to reflect a write.

// The packaging service answers a write before a read reflects it. Variables so
// the unit tests shrink them.
var (
	feedPackageStatePollInterval = time.Second
	feedPackageStatePollTimeout  = 90 * time.Second
)

// feedPackageStatePoll calls check every feedPackageStatePollInterval until it
// reports done, returns an error, the context ends or the timeout passes.
func feedPackageStatePoll(ctx context.Context, what string, check func() (bool, error)) error {
	deadline := time.Now().Add(feedPackageStatePollTimeout)
	for {
		done, err := check()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for %s", feedPackageStatePollTimeout, what)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s: %w", what, ctx.Err())
		case <-time.After(feedPackageStatePollInterval):
		}
	}
}

// feedPackageVersionRefID renders `[<project_id>/]<feed_id>/<package_name>/<package_version>`.
func feedPackageVersionRefID(ref feedpackagestate.VersionRef) string {
	parts := make([]string, 0, 4)
	if ref.Project != "" {
		parts = append(parts, ref.Project)
	}
	return strings.Join(append(parts, ref.FeedID, ref.PackageName, ref.Version), "/")
}

// feedPackageVersionRefParse is the inverse of feedPackageVersionRefID. The
// package name may itself hold a slash (`@scope/name`), so the version is the
// last segment and the project and feed are the leading UUIDs.
func feedPackageVersionRefParse(id string) (feedpackagestate.VersionRef, error) {
	bad := fmt.Errorf("import id %q must be `[<project_id>/]<feed_id>/<package_name>/<package_version>`", id)
	parts := strings.Split(id, "/")
	if len(parts) < 3 {
		return feedpackagestate.VersionRef{}, bad
	}
	ref := feedpackagestate.VersionRef{Version: parts[len(parts)-1]}
	parts = parts[:len(parts)-1]
	if len(parts) >= 3 && uuidRegexp.MatchString(parts[0]) && uuidRegexp.MatchString(parts[1]) {
		ref.Project, parts = parts[0], parts[1:]
	}
	if !uuidRegexp.MatchString(parts[0]) {
		return feedpackagestate.VersionRef{}, bad
	}
	ref.FeedID = parts[0]
	ref.PackageName = strings.Join(parts[1:], "/")
	if ref.PackageName == "" || ref.Version == "" {
		return feedpackagestate.VersionRef{}, bad
	}
	return ref, nil
}

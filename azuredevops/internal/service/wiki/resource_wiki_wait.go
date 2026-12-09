package wiki

import (
	"context"
	"fmt"
	"slices"
	"time"

	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The wiki API acknowledges an update before every replica serves it: a read
// straight after a rename or a version change can return the old values, and
// later reads flip back and forth until the change has propagated. awaitWiki
// polls until two consecutive reads agree with what was sent.
var (
	wikiPollInterval time.Duration // zero: the retry package's default
	wikiPollTimeout  time.Duration // zero: the retry package's default
)

// wikiWant is what a read must show before an update counts as visible. An
// empty field is not checked.
type wikiWant struct {
	name     string
	versions []string
}

func (w wikiWant) satisfiedBy(got *azwiki.WikiV2) bool {
	if got == nil {
		return false
	}
	if w.name != "" && derefString(got.Name) != w.name {
		return false
	}
	if w.versions != nil && !slices.Equal(versionNames(got.Versions), w.versions) {
		return false
	}
	return true
}

// awaitWiki reads the wiki until two consecutive reads satisfy want. On timeout
// it returns the last read together with no error: the caller records what the
// server serves, and Terraform reports any remaining difference from the plan.
// A read error is returned immediately.
func (r *WikiResource) awaitWiki(ctx context.Context, wikiID, projectID string, want wikiWant) (*azwiki.WikiV2, error) {
	args := azwiki.GetWikiArgs{WikiIdentifier: converter.String(wikiID)}
	if projectID != "" {
		args.Project = converter.String(projectID)
	}

	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("wiki %s to show what was sent", wikiID),
		Timeout:  wikiPollTimeout,
		Interval: wikiPollInterval,
		Stable:   2,
	}, func(ctx context.Context) (*azwiki.WikiV2, bool, error) {
		got, err := r.client.WikiClient.GetWiki(ctx, args)
		if err != nil {
			return nil, false, err
		}
		if got == nil {
			return nil, false, fmt.Errorf("the API returned no wiki for %s", wikiID)
		}
		return got, want.satisfiedBy(got), nil
	})
	if retry.IsTimeout(err) && !retry.ContextEnded(err) {
		return got, nil
	}
	if err != nil {
		return nil, err
	}
	return got, nil
}

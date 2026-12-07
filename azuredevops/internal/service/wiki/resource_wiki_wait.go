package wiki

import (
	"context"
	"fmt"
	"slices"
	"time"

	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The wiki API acknowledges an update before every replica serves it: a read
// straight after a rename or a version change can return the old values, and
// later reads flip back and forth until the change has propagated. awaitWiki
// polls until two consecutive reads agree with what was sent.
var (
	wikiPollInterval = 2 * time.Second
	wikiPollTimeout  = 90 * time.Second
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

	deadline := time.Now().Add(wikiPollTimeout)
	matches := 0
	for {
		got, err := r.client.WikiClient.GetWiki(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return nil, fmt.Errorf("the API returned no wiki for %s", wikiID)
		}
		if want.satisfiedBy(got) {
			matches++
			if matches >= 2 {
				return got, nil
			}
		} else {
			matches = 0
		}
		if time.Now().After(deadline) {
			return got, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wikiPollInterval):
		}
	}
}

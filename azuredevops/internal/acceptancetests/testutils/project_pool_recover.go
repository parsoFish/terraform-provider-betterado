package testutils

// The recovery and inspection entry points of the project pool, called by
// TestAccProjectPoolRelease and TestAccProjectPoolStatus (see project_pool.go).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	// ProjectPoolReleaseTagEnvVar names the run tag whose leased projects
	// TestAccProjectPoolRelease returns to the standing range.
	ProjectPoolReleaseTagEnvVar = "AZDO_TEST_PROJECT_POOL_RELEASE_TAG"
	// ProjectPoolStatusEnvVar enables TestAccProjectPoolStatus when it is "1".
	ProjectPoolStatusEnvVar = "AZDO_TEST_PROJECT_POOL_STATUS"
	// poolRecoverTimeout bounds one recovery run.
	poolRecoverTimeout = 30 * time.Minute
)

// ProjectPoolReleaseRequested returns the run tag to release, or "" when the entry
// point is not asked for.
func ProjectPoolReleaseRequested() string { return os.Getenv(ProjectPoolReleaseTagEnvVar) }

// ProjectPoolStatusRequested reports whether the status entry point is asked for.
func ProjectPoolStatusRequested() bool { return os.Getenv(ProjectPoolStatusEnvVar) == "1" }

// poolTaggedNameRE returns the pattern of the leased names of a run tag: the name
// GenerateResourceName gives under it. It is the tagged token of live.sh's list_tagged,
// but anchored: a name that wraps the token is not a fixture name and is not the pool's.
func poolTaggedNameRE(tag string) (*regexp.Regexp, error) {
	if !runTagRE.MatchString(tag) {
		return nil, fmt.Errorf("project pool: the run tag %q is not 1-8 lowercase letters or digits", tag)
	}
	return regexp.Compile(`^` + fixtureNamePrefix + regexp.QuoteMeta(tag) + `-[a-z0-9]{10}$`)
}

// ReleaseTaggedProjects returns every live project whose name carries the run tag's
// token to the standing range by rename, and returns how many it released. It deletes
// nothing.
func ReleaseTaggedProjects(ctx context.Context, logf func(format string, args ...any), tag string) (int, error) {
	c, err := GetDirectClient()
	if err != nil {
		return 0, fmt.Errorf("project pool: building the client: %w", err)
	}
	dir, err := poolLockDir()
	if err != nil {
		return 0, err
	}
	lock, err := newPoolFileLock(dir, c.OrganizationURL)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, poolRecoverTimeout)
	defer cancel()
	return poolReleaseTagged(ctx, &sdkPoolAPI{client: c}, lock, tag, defaultPoolOptions(), logf)
}

// ReleaseProjectToPool returns one leased project to the standing range by rename and
// returns the standing name it now carries. The sweeper uses it, with the pool on, in
// place of a delete. A project whose name is not a fixture's is refused untouched.
func ReleaseProjectToPool(ctx context.Context, c *client.AggregatedClient, id uuid.UUID) (string, error) {
	dir, err := poolLockDir()
	if err != nil {
		return "", err
	}
	lock, err := newPoolFileLock(dir, c.OrganizationURL)
	if err != nil {
		return "", err
	}
	return poolReleaseStanding(ctx, &sdkPoolAPI{client: c}, lock, id, defaultPoolOptions())
}

func poolReleaseTagged(ctx context.Context, api poolAPI, lock *poolFileLock, tag string, opts poolOptions, logf func(format string, args ...any)) (int, error) {
	re, err := poolTaggedNameRE(tag)
	if err != nil {
		return 0, err
	}
	live, err := api.ListLive(ctx)
	if err != nil {
		return 0, fmt.Errorf("project pool: listing live projects: %w", err)
	}
	released := 0
	var failures []error
	for _, p := range live.leased() {
		if !re.MatchString(p.Name) {
			continue
		}
		standingName, err := poolReleaseStanding(ctx, api, lock, p.ID, opts)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", p.Name, err))
			continue
		}
		released++
		logf("released %s as %s", p.Name, standingName)
	}
	logf("released %d project(s) of tag %s to the standing range; %d failed", released, tag, len(failures))
	return released, errors.Join(failures...)
}

// ProjectPoolStatus logs the standing range in counts only.
func ProjectPoolStatus(ctx context.Context, logf func(format string, args ...any)) error {
	size, err := poolSizeFromEnv()
	if err != nil {
		return err
	}
	c, err := GetDirectClient()
	if err != nil {
		return fmt.Errorf("project pool: building the client: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, poolRecoverTimeout)
	defer cancel()
	return poolStatus(ctx, &sdkPoolAPI{client: c}, size, logf)
}

func poolStatus(ctx context.Context, api poolAPI, size int, logf func(format string, args ...any)) error {
	live, err := api.ListLive(ctx)
	if err != nil {
		return fmt.Errorf("project pool: listing live projects: %w", err)
	}
	deleted, err := api.ListDeleted(ctx)
	if err != nil {
		return fmt.Errorf("project pool: listing deleted projects: %w", err)
	}
	softDeleted := len(poolCandidates(deleted, nil))
	logf("project pool: size=%d standing_free=%d leased=%d soft_deleted_fixtures=%d",
		size, len(live.standing()), len(live.leased()), softDeleted)
	return nil
}

package testutils

// The standing range of the project pool (see project_pool.go): names, size and the
// lease and release of one standing project under the cross-process lock.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ProjectPoolSizeEnvVar sets how many standing projects the range holds (1 to
// poolMaxSize); unset, poolDefaultSize. An invalid value is an error, never a default.
const ProjectPoolSizeEnvVar = "AZDO_TEST_PROJECT_POOL_SIZE"

const (
	poolDefaultSize = 24
	poolMaxSize     = 99
	// poolStandingPrefix starts the name of every standing project. It shares nothing
	// with the fixture pattern ("test-acc-...") or the sweeper's "AccTest" prefix.
	poolStandingPrefix = "betterado-acc-pool-"
	// poolMaxIndex is the highest number a standing name can carry (three digits).
	poolMaxIndex = 999
	// poolOrgProjectLimit is Azure DevOps' limit of projects per organisation,
	// soft-deleted ones included. A real create is never attempted at or above it.
	poolOrgProjectLimit = 1000
)

// poolStandingNameRE is the name of a standing project: the prefix and two or three digits.
var poolStandingNameRE = regexp.MustCompile(`^` + regexp.QuoteMeta(poolStandingPrefix) + `[0-9]{2,3}$`)

// IsStandingProjectName reports whether name is that of a standing project of the
// pool's range. The sweeper uses it to keep them.
func IsStandingProjectName(name string) bool {
	return poolStandingNameRE.MatchString(name)
}

// poolStandingName returns the standing name with number n (1 to poolMaxIndex).
func poolStandingName(n int) string {
	return fmt.Sprintf("%s%02d", poolStandingPrefix, n)
}

// isPoolManagedName reports whether the pool may handle a project of this name at all:
// a standing project, or a (leased or soft-deleted) fixture. Nothing else is ever
// renamed, restored or deleted by this code.
func isPoolManagedName(name string) bool {
	return IsStandingProjectName(name) || isPoolFixtureName(name)
}

// poolSizeFromEnv returns the configured size of the standing range.
func poolSizeFromEnv() (int, error) {
	raw := os.Getenv(ProjectPoolSizeEnvVar)
	if raw == "" {
		return poolDefaultSize, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > poolMaxSize {
		return 0, fmt.Errorf("project pool: %s=%q is not a whole number from 1 to %d", ProjectPoolSizeEnvVar, raw, poolMaxSize)
	}
	return n, nil
}

// poolLiveProjects is what the pool needs to know about the organisation's live projects.
type poolLiveProjects struct {
	// Managed holds the live projects whose name is a standing or a fixture name; no
	// other project is ever returned by the API layer.
	Managed []poolProject
	// Total counts every live project of the organisation.
	Total int
}

// standing returns the managed projects with a standing name: the free ones.
func (l poolLiveProjects) standing() []poolProject {
	out := make([]poolProject, 0, len(l.Managed))
	for _, p := range l.Managed {
		if IsStandingProjectName(p.Name) {
			out = append(out, p)
		}
	}
	return out
}

// leased returns the managed projects with a fixture name: the leased ones.
func (l poolLiveProjects) leased() []poolProject {
	out := make([]poolProject, 0, len(l.Managed))
	for _, p := range l.Managed {
		if isPoolFixtureName(p.Name) {
			out = append(out, p)
		}
	}
	return out
}

// errPoolSeed says no standing project is free and the range is below its size: the
// caller seeds the range by restoring a soft-deleted fixture straight into the lease.
var errPoolSeed = errors.New("no standing project is free and the range is below its size")

// errPoolForeignName says a project is not named like anything the pool may touch.
var errPoolForeignName = errors.New("the project is not named like a standing project or a fixture")

type poolClaimOutcome int

const (
	poolClaimed poolClaimOutcome = iota
	poolClaimSeed
	poolClaimFull
)

// poolClaimResult is what one pass over the free standing projects found.
type poolClaimResult struct {
	Project poolProject
	Outcome poolClaimOutcome
	// Standing and Leased count the free standing projects and the leased (fixture-named) ones seen.
	Standing, Leased int
}

// poolLeaseStanding claims a free standing project for name: it renames the project to
// name under the file lock and reads the rename back; a claim another process won is
// retried with the next free project. With none free and the range below opts.Size it
// returns errPoolSeed. With the range full it waits, up to opts.LeaseWait, for a
// release, then fails with an error that names the cause. Projects in exclude (found
// unusable) are never chosen.
func poolLeaseStanding(ctx context.Context, api poolAPI, lock *poolFileLock, name string, exclude map[uuid.UUID]struct{}, opts poolOptions) (poolProject, error) {
	if !isPoolFixtureName(name) {
		return poolProject{}, fmt.Errorf("project pool: %q is not a generated fixture name, so no standing project is renamed to it", name)
	}
	started := time.Now()
	deadline := started.Add(opts.LeaseWait)
	failed := map[uuid.UUID]struct{}{}
	for {
		if err := ctx.Err(); err != nil {
			return poolProject{}, fmt.Errorf("project pool: %w", err)
		}
		res, err := poolTryClaim(ctx, api, lock, name, poolMergeIDs(exclude, failed), failed, opts)
		if err != nil {
			return poolProject{}, err
		}
		switch res.Outcome {
		case poolClaimed:
			return res.Project, nil
		case poolClaimSeed:
			return poolProject{}, errPoolSeed
		case poolClaimFull:
			// wait for a release below
		}
		if !time.Now().Before(deadline) {
			return poolProject{}, fmt.Errorf("project pool: every standing project is leased (%d free, %d leased, size %d) and none was released within %s; "+
				"too many tests at once for %s=%d, or leased projects were left behind by tests that died (TestAccProjectPoolRelease returns them)",
				res.Standing, res.Leased, opts.Size, opts.LeaseWait, ProjectPoolSizeEnvVar, opts.Size)
		}
		if len(failed) > 0 {
			// every free project failed a claim: give the service time before trying them again
			failed = map[uuid.UUID]struct{}{}
		}
		if err := poolSleep(ctx, opts.LeasePoll); err != nil {
			return poolProject{}, fmt.Errorf("project pool: waiting for a release: %w", err)
		}
	}
}

// poolTryClaim makes one pass over the free standing projects under the lock.
func poolTryClaim(ctx context.Context, api poolAPI, lock *poolFileLock, name string, exclude, failed map[uuid.UUID]struct{}, opts poolOptions) (poolClaimResult, error) {
	unlock, err := poolLockFor(ctx, lock, opts)
	if err != nil {
		return poolClaimResult{}, err
	}
	defer unlock()

	live, err := api.ListLive(ctx)
	if err != nil {
		return poolClaimResult{}, fmt.Errorf("project pool: listing live projects: %w", err)
	}
	standing, leased := live.standing(), live.leased()
	open := make([]poolProject, 0, len(standing))
	for _, p := range standing {
		if _, skip := exclude[p.ID]; !skip {
			open = append(open, p)
		}
	}
	tried := map[uuid.UUID]struct{}{}
	for {
		pick, ok := poolPick(open, tried, opts.Intn)
		if !ok {
			break
		}
		tried[pick.ID] = struct{}{}
		claimed, err := poolClaimOne(ctx, api, pick, name, opts)
		if err != nil {
			log.Printf("[pool] %s (%s) not claimed: %v", pick.ID, pick.Name, err)
			failed[pick.ID] = struct{}{}
			continue
		}
		log.Printf("[pool] leased %s (was %s) as %s", claimed.ID, pick.Name, name)
		return poolClaimResult{Project: claimed, Outcome: poolClaimed, Standing: len(standing), Leased: len(leased)}, nil
	}
	res := poolClaimResult{Outcome: poolClaimFull, Standing: len(standing), Leased: len(leased)}
	if len(open) == 0 && len(standing)+len(leased) < opts.Size {
		res.Outcome = poolClaimSeed
	}
	return res, nil
}

// poolClaimOne renames one standing project to name and reads the rename back. The
// project must still carry its standing name (the list can lag); a read-back that shows
// another name means another process won the claim.
func poolClaimOne(ctx context.Context, api poolAPI, pick poolProject, name string, opts poolOptions) (poolProject, error) {
	info, err := api.Get(ctx, pick.ID)
	if err != nil {
		return poolProject{}, fmt.Errorf("reading it before the claim: %w", err)
	}
	if info == nil || info.State != poolWellFormedState || info.Name != pick.Name {
		return poolProject{}, errors.New("it is no longer a free standing project (a stale list)")
	}
	if err := api.RenameProject(ctx, pick.ID, name); err != nil {
		return poolProject{}, fmt.Errorf("renaming: %w", err)
	}
	claimOpts := opts
	claimOpts.RestoreWait = opts.ClaimWait
	if _, err := poolWaitWellFormedAs(ctx, api, pick.ID, name, pick.Name, claimOpts); err != nil {
		return poolProject{}, fmt.Errorf("reading the claim back: %w", err)
	}
	return poolProject{ID: pick.ID, Name: name, Was: pick.Name}, nil
}

// poolLockFor takes the file lock, waiting at most opts.LockWait.
func poolLockFor(ctx context.Context, lock *poolFileLock, opts poolOptions) (func(), error) {
	lockCtx, cancel := context.WithTimeout(ctx, opts.LockWait)
	defer cancel()
	unlock, err := lock.Acquire(lockCtx)
	if err != nil {
		return nil, fmt.Errorf("project pool: no lock within %s: %w", opts.LockWait, err)
	}
	return unlock, nil
}

// poolReleaseStanding returns the project to the range: it renames it to a free
// standing name under the file lock and reads the rename back, then puts the default
// team's name back (best effort). Nothing is deleted. A project that is gone or already
// standing is left as it is; a project with any other name than a fixture name is
// never touched (errPoolForeignName).
func poolReleaseStanding(ctx context.Context, api poolAPI, lock *poolFileLock, id uuid.UUID, opts poolOptions) (string, error) {
	info, err := api.Get(ctx, id)
	if err != nil {
		return "", fmt.Errorf("project pool: reading %s before its release: %w", id, err)
	}
	if info == nil {
		return "", nil
	}
	if IsStandingProjectName(info.Name) {
		return info.Name, nil
	}
	if !isPoolFixtureName(info.Name) {
		return "", fmt.Errorf("project pool: %s: %w (it is left as it is)", id, errPoolForeignName)
	}
	leasedName := info.Name
	standingName, err := poolRenameToFreeStanding(ctx, api, lock, id, leasedName, opts)
	if err != nil {
		return "", err
	}
	// The default team was named after the lease; the next lease finds it by id or by this name.
	if err := poolRenameDefaultTeam(ctx, api, poolProject{ID: id, Name: standingName, Was: leasedName}, info, opts); err != nil {
		log.Printf("[pool] %s released as %s, its default team keeps the name of the lease: %v", id, standingName, err)
	}
	log.Printf("[pool] released %s (was %s) as %s", id, leasedName, standingName)
	return standingName, nil
}

// poolRenameToFreeStanding renames the project to the lowest standing name no project
// carries, retrying while the service refuses (a name another process just took, or
// work still going on in the project) until opts.RenameWait.
func poolRenameToFreeStanding(ctx context.Context, api poolAPI, lock *poolFileLock, id uuid.UUID, leasedName string, opts poolOptions) (string, error) {
	deadline := time.Now().Add(opts.RenameWait)
	var lastErr error
	for {
		standingName, err := poolTryRename(ctx, api, lock, id, leasedName, opts)
		if err == nil {
			return standingName, nil
		}
		lastErr = err
		if !time.Now().Before(deadline) {
			return "", fmt.Errorf("project pool: %s was not returned to the range within %s: %w", id, opts.RenameWait, lastErr)
		}
		if err := poolSleep(ctx, opts.PollInterval); err != nil {
			return "", errors.Join(lastErr, err)
		}
	}
}

func poolTryRename(ctx context.Context, api poolAPI, lock *poolFileLock, id uuid.UUID, leasedName string, opts poolOptions) (string, error) {
	unlock, err := poolLockFor(ctx, lock, opts)
	if err != nil {
		return "", err
	}
	defer unlock()
	live, err := api.ListLive(ctx)
	if err != nil {
		return "", fmt.Errorf("listing live projects: %w", err)
	}
	taken := map[string]struct{}{}
	for _, p := range live.standing() {
		taken[p.Name] = struct{}{}
	}
	standingName := ""
	for n := 1; n <= poolMaxIndex; n++ {
		if _, used := taken[poolStandingName(n)]; !used {
			standingName = poolStandingName(n)
			break
		}
	}
	if standingName == "" {
		return "", fmt.Errorf("all %d standing names are in use", poolMaxIndex)
	}
	if err := api.RenameProject(ctx, id, standingName); err != nil {
		return "", fmt.Errorf("renaming to %s: %w", standingName, err)
	}
	claimOpts := opts
	claimOpts.RestoreWait = opts.ClaimWait
	if _, err := poolWaitWellFormedAs(ctx, api, id, standingName, leasedName, claimOpts); err != nil {
		return "", fmt.Errorf("reading the release of %s back: %w", standingName, err)
	}
	return standingName, nil
}

// poolWaitGroupsRenamed waits until the project's identity groups are named after its new
// name: some group carries "[<name>]\" and none carries "[<was>]\". A fresh project has
// them at once, and a test may look a group up by that name straight after the create.
func poolWaitGroupsRenamed(ctx context.Context, api poolAPI, id uuid.UUID, name, was string, opts poolOptions) error {
	deadline := time.Now().Add(opts.GroupWait)
	var lastErr error
	for {
		names, err := api.GroupNames(ctx, id)
		switch {
		case err != nil:
			lastErr = err
		case poolGroupsCarryName(names, name, was):
			return nil
		default:
			lastErr = errors.New("the groups still carry the old name")
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("the identity groups of project %s do not carry the name %q within %s (last: %v)", id, name, opts.GroupWait, lastErr)
		}
		if err := poolSleep(ctx, opts.PollInterval); err != nil {
			return err
		}
	}
}

// poolGroupsCarryName reports whether some group name starts with "[<name>]\" and none
// starts with "[<was>]\" (case-insensitive, as the service compares them).
func poolGroupsCarryName(groups []string, name, was string) bool {
	newScope, oldScope := strings.ToLower("["+name+"]\\"), strings.ToLower("["+was+"]\\")
	found := false
	for _, group := range groups {
		g := strings.ToLower(group)
		switch {
		case was != "" && strings.HasPrefix(g, oldScope):
			return false
		case strings.HasPrefix(g, newScope):
			found = true
		}
	}
	return found
}

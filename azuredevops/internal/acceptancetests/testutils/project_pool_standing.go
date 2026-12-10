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

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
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
// unusable) are never chosen. The same opts.LeaseWait bounds the wait for the file
// lock: a busy lock is waited for until the lease's own deadline, not given up on.
func poolLeaseStanding(ctx context.Context, api poolAPI, lock *poolFileLock, name string, exclude map[uuid.UUID]struct{}, opts poolOptions) (poolProject, error) {
	if !isPoolFixtureName(name) {
		return poolProject{}, fmt.Errorf("project pool: %q is not a generated fixture name, so no standing project is renamed to it", name)
	}
	deadline := time.Now().Add(opts.LeaseWait)
	failed := map[uuid.UUID]struct{}{}
	var last poolClaimResult
	var lockErr error // set when the file lock stayed busy: it is the answer, however the wait ends
	claimed, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("a standing project to be free for %s", name),
		Timeout:  retry.Bound(opts.LeaseWait), // a zero wait is one real try, not the default
		Interval: opts.LeasePoll,
	}, func(context.Context) (poolProject, bool, error) {
		// The claim runs on the caller's context: its lock wait tells its own deadline
		// from the caller's, which the wait's context would blur.
		res, err := poolTryClaim(ctx, api, lock, name, poolMergeIDs(exclude, failed), failed, deadline, opts)
		if err != nil {
			if errors.Is(err, errPoolLockTimeout) {
				lockErr = err
			}
			return poolProject{}, false, err
		}
		switch res.Outcome {
		case poolClaimed:
			return res.Project, true, nil
		case poolClaimSeed:
			return poolProject{}, false, errPoolSeed
		}
		last = res
		if len(failed) > 0 {
			// every free project failed a claim: give the service time before trying them again
			failed = map[uuid.UUID]struct{}{}
		}
		return poolProject{}, false, nil
	})
	var timedOut *retry.TimeoutError
	switch {
	case err == nil:
		return claimed, nil
	case lockErr != nil:
		return poolProject{}, lockErr
	case errors.Is(err, errPoolSeed):
		return poolProject{}, err
	case errors.As(err, &timedOut) && !timedOut.ByContext:
		return poolProject{}, fmt.Errorf("project pool: every standing project is leased (%d free, %d leased, size %d) and none was released within %s; "+
			"too many tests at once for %s=%d, or leased projects were left behind by tests that died (TestAccProjectPoolRelease returns them)",
			last.Standing, last.Leased, opts.Size, opts.LeaseWait, ProjectPoolSizeEnvVar, opts.Size)
	case ctx.Err() != nil:
		return poolProject{}, fmt.Errorf("project pool: waiting for a release: %w", err)
	}
	return poolProject{}, err
}

// poolTryClaim makes one pass over the free standing projects. The list is read outside
// the lock (it is the long call, and a project it shows stale is caught by the check made
// under the lock); only the claim of one project holds the lock.
func poolTryClaim(ctx context.Context, api poolAPI, lock *poolFileLock, name string, exclude, failed map[uuid.UUID]struct{}, deadline time.Time, opts poolOptions) (poolClaimResult, error) {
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
		claimed, err := poolClaimOne(ctx, api, lock, pick, name, deadline, opts)
		if errors.Is(err, errPoolLockTimeout) {
			return poolClaimResult{}, err
		}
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

// poolClaimOne renames one standing project to name under the file lock and reads the
// rename back. The project must still carry its standing name (the list can lag); a
// read-back that shows another name means another process won the claim. A claim given
// up after the rename was sent, with the project not seen under another name, is undone
// once (poolUndoClaim).
func poolClaimOne(ctx context.Context, api poolAPI, lock *poolFileLock, pick poolProject, name string, deadline time.Time, opts poolOptions) (poolProject, error) {
	unlock, err := poolLockFor(ctx, lock, deadline)
	if err != nil {
		return poolProject{}, err
	}
	defer unlock()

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
	if _, err := poolWaitWellFormedAs(ctx, api, pick.ID, name, pick.Name, poolClaimOptions(opts)); err != nil {
		if !errors.Is(err, errPoolTaken) {
			poolUndoClaim(api, pick, name, opts)
		}
		return poolProject{}, fmt.Errorf("reading the claim back: %w", err)
	}
	return poolProject{ID: pick.ID, Name: name, Was: pick.Name}, nil
}

// poolClaimOptions are the options of the read-back of a rename done under the lock: it
// is bounded by ClaimWait and polled at ClaimPoll, to keep the lock held briefly.
func poolClaimOptions(opts poolOptions) poolOptions {
	opts.RestoreWait = opts.ClaimWait
	opts.PollInterval = opts.ClaimPoll
	return opts
}

// poolUndoClaim makes one bounded attempt to put a project back after a claim was
// abandoned with its rename sent: when the project shows the planned name it is renamed
// back to its standing name. A project seen under any other name is not touched, and a
// failure is logged with the id (TestAccProjectPoolRelease returns it).
func poolUndoClaim(api poolAPI, pick poolProject, name string, opts poolOptions) {
	// No request: the project pool serves a test fixture outside any Terraform operation.
	ctx, cancel := context.WithTimeout(context.Background(), opts.ClaimWait)
	defer cancel()
	info, err := api.Get(ctx, pick.ID)
	switch {
	case err != nil:
		log.Printf("[pool] project %s: the claim as %s was abandoned and the project could not be read to put it back: %v; "+
			"TestAccProjectPoolRelease returns it if it stays under that name", pick.ID, name, err)
	case info == nil || info.Name != name:
		// not seen under the planned name: nothing to put back
	default:
		if err := api.RenameProject(ctx, pick.ID, pick.Name); err != nil {
			log.Printf("[pool] project %s: the claim as %s was abandoned and renaming it back to %s failed: %v; "+
				"TestAccProjectPoolRelease returns it", pick.ID, name, pick.Name, err)
		}
	}
}

// errPoolLockTimeout says the file lock was not free before the deadline.
var errPoolLockTimeout = errors.New("the standing-range lock was not free before the deadline")

// poolLockFor takes the file lock, waiting until deadline.
func poolLockFor(ctx context.Context, lock *poolFileLock, deadline time.Time) (func(), error) {
	lockCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	unlock, err := lock.Acquire(lockCtx)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("project pool: %w: %w", errPoolLockTimeout, err)
		}
		return nil, err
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
// carries. A busy file lock is waited for up to opts.LeaseWait; a rename the service
// refuses (a name another process just took, or work still going on in the project) is
// retried until opts.RenameWait after the first refusal.
func poolRenameToFreeStanding(ctx context.Context, api poolAPI, lock *poolFileLock, id uuid.UUID, leasedName string, opts poolOptions) (string, error) {
	lockDeadline := time.Now().Add(opts.LeaseWait)
	var lockErr error // set when the file lock stayed busy: it is the answer, however the wait ends
	standingName, err := retry.UntilValue(ctx, retry.Options{
		What: fmt.Sprintf("project %s to be returned to the range", id),
		// A rename the service refuses is retried for RenameWait; a busy lock ends the wait at once.
		Timeout:   retry.Bound(opts.RenameWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(err error) bool { return !errors.Is(err, errPoolLockTimeout) },
	}, func(context.Context) (string, bool, error) {
		// On the caller's context, for the same reason as the claim above.
		name, err := poolTryRename(ctx, api, lock, id, leasedName, lockDeadline, opts)
		if errors.Is(err, errPoolLockTimeout) {
			lockErr = err
		}
		return name, err == nil, err
	})
	var timedOut *retry.TimeoutError
	switch {
	case err == nil:
		return standingName, nil
	case lockErr != nil:
		return "", fmt.Errorf("project pool: %s was not returned to the range: %w", id, lockErr)
	case errors.As(err, &timedOut) && !timedOut.ByContext:
		return "", fmt.Errorf("project pool: %s was not returned to the range within %s: %w", id, opts.RenameWait, timedOut.LastError)
	}
	return "", err
}

func poolTryRename(ctx context.Context, api poolAPI, lock *poolFileLock, id uuid.UUID, leasedName string, lockDeadline time.Time, opts poolOptions) (string, error) {
	unlock, err := poolLockFor(ctx, lock, lockDeadline)
	if err != nil {
		return "", err
	}
	defer unlock()
	// listed under the lock: two releases must not pick the same free name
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
	if _, err := poolWaitWellFormedAs(ctx, api, id, standingName, leasedName, poolClaimOptions(opts)); err != nil {
		return "", fmt.Errorf("reading the release of %s back: %w", standingName, err)
	}
	return standingName, nil
}

// poolWaitGroupsRenamed waits until the project's identity groups are named after its new
// name: some group carries "[<name>]\" and none carries "[<was>]\". A fresh project has
// them at once, and a test may look a group up by that name straight after the create.
func poolWaitGroupsRenamed(ctx context.Context, api poolAPI, id uuid.UUID, name, was string, opts poolOptions) error {
	lastErr := errors.New("the groups still carry the old name")
	err := retry.Until(ctx, retry.Options{
		What:      fmt.Sprintf("the identity groups of project %s to carry the name %q", id, name),
		Timeout:   retry.Bound(opts.GroupWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		names, err := api.GroupNames(ctx, id)
		if err != nil {
			lastErr = err
			return false, err
		}
		if poolGroupsCarryName(names, name, was) {
			return true, nil
		}
		lastErr = errors.New("the groups still carry the old name")
		return false, nil
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		return fmt.Errorf("the identity groups of project %s do not carry the name %q within %s (last: %v)", id, name, opts.GroupWait, lastErr)
	}
	return err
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

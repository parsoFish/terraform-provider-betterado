package testutils

// The test-only project pool.
//
// Azure DevOps allows 1000 projects per organisation and counts soft-deleted ones
// for 28 days; they cannot be purged. The live organisation is at that limit and
// holds real work, so a test run must never create or delete a project in it. With
// AZDO_TEST_PROJECT_POOL=1 (which "make testacc" always sets) the provider the
// acceptance tests serve replaces `betterado_project` by a wrapper that leases.
//
// The standing range. Live projects named betterado-acc-pool-01 .. betterado-acc-pool-NN
// (IsStandingProjectName) are created and enlarged by hand, never by this code. The
// sweeper keeps them; their names match neither the fixture pattern nor the sweeper's.
//
// Lease, use, release. Create renames a free standing project to the planned name,
// which must be a generated fixture name (poolFixtureNameRE), and brings it to the plan
// through the real resource's Read and Update. With none free it waits for a release
// (opts.LeaseWait) and then fails naming the cause and how many standing projects exist.
// A leased project that is not what a fresh one would be (another template, a default
// team that cannot be renamed) is given back by rename and the next is tried. Delete
// renames a leased project back to a free standing name and leaves it live. Update
// refuses a project whose name is not a fixture name. Read, ImportState and the schema
// are the real ones.
//
// Nothing here creates, restores or deletes a project, and poolAPI has no method that
// could: a plan the range cannot serve (version control other than Git, a template
// other than Agile, a name that is not a fixture name) fails with an error that says so,
// and Delete of a project whose state does not carry a fixture name fails without a call.
// The tests that need such a plan, or real creation, skip under the pool.
//
// Names. The pool lists the organisation's project names to find its own and filters
// them in memory. A project is fetched by id only when this call leased it or when the
// state of the resource being released carries a fixture name; no other project is
// fetched, changed or named.
//
// Mutual exclusion. Up to about 30 test processes use one organisation at once on
// this machine. Claiming a standing project (check, rename, read-back) and picking a free
// standing name on release happen under a flock on one lock file per organisation,
// held only for that, never across a test. The lock file is always
// os.UserCacheDir()/betterado-acc-pool/standing-<hash of the organisation url>.lock,
// whatever AZDO_TEST_PROJECT_POOL_STATE says, so two runs that differ on that variable
// still exclude each other. A busy lock is waited for until the lease's own deadline
// (opts.LeaseWait, 10 minutes), on lease and on release; the list of live projects is
// read outside the lock on a lease and the project is checked again under it. A claim
// another process won shows in the read-back and the next free project is tried. A claim
// abandoned after its rename was sent (the read-back timed out) is undone once by rename
// back to the standing name; a failure is logged with the project id. Runs from several
// machines at once are not supported: a flock is local, so two machines could claim the
// same project.
//
// Capabilities. A standing project keeps the version control and process template it
// was created with, so the pool serves Git with Agile (or either unset).
//
// Recovery. A test process that dies leaves its leased project live under the generated
// name test-acc-<tag>-xxxxxxxxxx. ReleaseTaggedProjects (TestAccProjectPoolRelease)
// returns every such project of a run tag to the range by rename, and ProjectPoolStatus
// (TestAccProjectPoolStatus) logs the range in counts. The sweeper, with the pool on,
// returns a live fixture-named project to the range the same way instead of deleting it.
//
// With AZDO_TEST_PROJECT_POOL_STATE set, the pool also appends the ids it rejected
// (with the time) to a file there ("rejected"; see project_pool_state.go): for 30
// minutes later processes do not pick a rejected id. Unset, it is neither read nor
// written.
//
// The tests of the project resource itself (and the data source tests that assert
// create-time attributes) prove real creation: they skip, with PoolSkipMessage, when
// the variable is set, and run only with it unset, in an organisation that is not the
// live one.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ProjectPoolEnvVar enables the pool when it is exactly "1".
const ProjectPoolEnvVar = "AZDO_TEST_PROJECT_POOL"

// PoolSkipMessage is the skip message of the tests that need a real project create.
const PoolSkipMessage = "needs a real project create, which the project pool never does"

const (
	poolProjectTypeName   = "betterado_project"
	poolDefaultTeamSuffix = " Team"
	poolWellFormedState   = "wellFormed"
	poolMaxServeAttempts  = 12
	// poolReadBackWait bounds how long a project is polled until the service shows it
	// under the name it was just renamed to.
	poolReadBackWait   = 90 * time.Second
	poolTeamRenameWait = 20 * time.Second
	poolPollInterval   = 2 * time.Second
	// poolProjectRenameWait bounds the retries of the rename that returns a project to
	// the range: the service answers "ongoing work for the team project" while a
	// project is busy.
	poolProjectRenameWait = 60 * time.Second
	// poolLeaseBudget bounds the wait of a lease for a release when every standing
	// project is leased; poolLeasePollInterval is how often it looks again.
	poolLeaseBudget       = 10 * time.Minute
	poolLeasePollInterval = 5 * time.Second
	// poolClaimWait bounds the read-back of a rename done under the file lock and
	// poolClaimPoll is how often it looks: short, to keep the lock held briefly. The wait
	// for the lock itself is bounded by poolLeaseBudget.
	poolClaimWait = 30 * time.Second
	poolClaimPoll = 500 * time.Millisecond
	// poolGroupWait bounds the wait for the identity groups of a renamed project to be
	// renamed too ("[<name>]\Readers"): a test that looks a group up by that name right
	// after the create would not find it.
	poolGroupWait = 3 * time.Minute
)

// poolFixtureNameRE is the pattern of the names GenerateResourceName gives: only a
// project with such a name is ever leased to, or returned to the range by, the wrapper.
// Names that wrap a generated name ("acctest-" + name, name + "-renamed") do not match.
var poolFixtureNameRE = regexp.MustCompile(`^test-acc-([a-z0-9]{1,8}-)?[a-z0-9]{10}$`)

// ProjectPoolEnabled reports whether the pool is switched on.
func ProjectPoolEnabled() bool {
	return os.Getenv(ProjectPoolEnvVar) == "1"
}

// SkipIfProjectPoolEnabled skips a test that needs a real project create when the
// pool is enabled: the pool only leases, and the live organisation is not to get a
// new project.
func SkipIfProjectPoolEnabled(t *testing.T) {
	t.Helper()
	if ProjectPoolEnabled() {
		t.Skip(PoolSkipMessage)
	}
}

// SkipIfProjectPoolCannotServe skips a test whose project is one the pool cannot lease
// (version control other than Git, a template other than Agile, a name that is not a
// generated one) when the pool is enabled. need says what the test needs, so the skip
// says why. Such a test runs with the pool off, in an organisation that is not the live one.
func SkipIfProjectPoolCannotServe(t *testing.T, need string) {
	t.Helper()
	if ProjectPoolEnabled() {
		t.Skipf("the project pool only leases Git/Agile standing projects and creates none; this test needs %s", need)
	}
}

// isPoolFixtureName reports whether a project name is a generated fixture name.
func isPoolFixtureName(name string) bool {
	return poolFixtureNameRE.MatchString(name)
}

// poolProject is a project the pool may hand out.
type poolProject struct {
	ID   uuid.UUID
	Name string
	// Was is the name the project had before it was leased; its default team is still
	// named after it.
	Was string
}

// poolTeam is a team of a project.
type poolTeam struct {
	ID   string
	Name string
}

// poolProjectInfo is what the pool needs to know about a project's current state.
type poolProjectInfo struct {
	Name            string
	State           string
	DefaultTeamID   string
	DefaultTeamName string
}

// poolAPI is the part of the Azure DevOps API the pool uses. The real one is
// sdkPoolAPI; the unit tests use a fake. It has no method that creates, restores or
// deletes a project: the pool cannot do any of the three.
type poolAPI interface {
	// RenameProject renames a wellFormed project.
	RenameProject(ctx context.Context, id uuid.UUID, name string) error
	// Get returns the project, or nil (and no error) when the service says it does
	// not exist.
	Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error)
	// ListTeams returns the teams of the project.
	ListTeams(ctx context.Context, projectID uuid.UUID) ([]poolTeam, error)
	// RenameTeam renames a team of the project.
	RenameTeam(ctx context.Context, projectID uuid.UUID, teamID, name string) error
	// GroupNames returns the display names of the project's identity groups
	// ("[<project name>]\<group>"), which follow a rename of the project with a lag.
	GroupNames(ctx context.Context, projectID uuid.UUID) ([]string, error)
	// ListLive returns the live projects whose name is a standing or a fixture name
	// (never any other project), and the count of all live projects.
	ListLive(ctx context.Context) (poolLiveProjects, error)
}

// poolOptions bound the pool's work; the tests shrink them.
type poolOptions struct {
	// ReadBackWait bounds how long a project is polled until the service shows the name it was renamed to.
	ReadBackWait time.Duration
	TeamWait     time.Duration
	PollInterval time.Duration
	// RenameWait bounds the retries of the rename that returns a project to the range.
	RenameWait time.Duration
	// Size is the size the range is meant to have, for the status line and the error of
	// a lease that finds none free; the range itself is enlarged by hand.
	Size int
	// LeaseWait is how long a lease waits for a release when no standing project is free.
	LeaseWait time.Duration
	// LeasePoll is how often a waiting lease looks again.
	LeasePoll time.Duration
	// ClaimWait bounds the read-back of a claim or a release, which the file lock is held for.
	ClaimWait time.Duration
	// GroupWait bounds the wait for a leased project's identity groups to carry its new name.
	GroupWait time.Duration
	// ClaimPoll is how often the read-back of a rename done under the file lock looks again.
	ClaimPoll time.Duration
	// Intn picks a random index in [0, n).
	Intn func(n int) int
}

func defaultPoolOptions() poolOptions {
	return poolOptions{
		ReadBackWait: poolReadBackWait,
		TeamWait:     poolTeamRenameWait,
		PollInterval: poolPollInterval,
		RenameWait:   poolProjectRenameWait,
		Size:         poolDefaultSize,
		LeaseWait:    poolLeaseBudget,
		LeasePoll:    poolLeasePollInterval,
		ClaimWait:    poolClaimWait,
		ClaimPoll:    poolClaimPoll,
		GroupWait:    poolGroupWait,
		Intn:         rand.IntN, //nolint:gosec // a fixture choice, not a security decision
	}
}

// errPoolTeamUnusable says a leased project's default team could not be found or
// renamed: the service lists it but will not update it ("does not exist"), and waiting
// does not change that. The project is given back and another one is tried.
var errPoolTeamUnusable = errors.New("the default team of the leased project cannot be renamed")

// errPoolTaken says another process renamed the project first and now holds it under
// another name.
var errPoolTaken = errors.New("project was claimed by another process")

// poolRejected holds the projects this process found unusable (another template, a
// default team that cannot be renamed), so parallel tests do not each rediscover them.
var poolRejected = struct {
	sync.Mutex
	ids map[uuid.UUID]struct{}
}{ids: map[uuid.UUID]struct{}{}}

func poolReject(id uuid.UUID) {
	poolRejected.Lock()
	defer poolRejected.Unlock()
	poolRejected.ids[id] = struct{}{}
}

// poolRejectedSnapshot returns a copy of the rejected ids.
func poolRejectedSnapshot() map[uuid.UUID]struct{} {
	poolRejected.Lock()
	defer poolRejected.Unlock()
	out := make(map[uuid.UUID]struct{}, len(poolRejected.ids))
	for id := range poolRejected.ids {
		out[id] = struct{}{}
	}
	return out
}

// poolPick returns a random element of candidates that is not in tried.
func poolPick(candidates []poolProject, tried map[uuid.UUID]struct{}, intn func(int) int) (poolProject, bool) {
	open := make([]poolProject, 0, len(candidates))
	for _, c := range candidates {
		if _, done := tried[c.ID]; !done {
			open = append(open, c)
		}
	}
	if len(open) == 0 {
		return poolProject{}, false
	}
	return open[intn(len(open))], true
}

// poolWaitWellFormedAs polls until the project is wellFormed under name. The service is
// eventually consistent, so the project still answering under the name it had (stale)
// is the rename's lag and is polled on; wellFormed under any other name means another
// process took it.
func poolWaitWellFormedAs(ctx context.Context, api poolAPI, id uuid.UUID, name, stale string, opts poolOptions) (*poolProjectInfo, error) {
	info, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("project %s to be wellFormed as %q", id, name),
		Timeout:   retry.Bound(opts.ReadBackWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(err error) bool { return !errors.Is(err, errPoolTaken) },
	}, func(ctx context.Context) (*poolProjectInfo, bool, error) {
		info, err := api.Get(ctx, id)
		switch {
		case err != nil:
			return nil, false, err
		case info != nil && info.State == poolWellFormedState && info.Name == name:
			return info, true, nil
		case info != nil && info.State == poolWellFormedState && stale != "" && info.Name == stale:
			// the rename is not visible yet
		case info != nil && info.State == poolWellFormedState:
			return nil, false, fmt.Errorf("%w (it is now %q)", errPoolTaken, info.Name)
		}
		return nil, false, nil
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		if timedOut.LastError != nil {
			return nil, fmt.Errorf("not wellFormed as %q within %s: last error: %w", name, opts.ReadBackWait, timedOut.LastError)
		}
		return nil, fmt.Errorf("not wellFormed as %q within %s", name, opts.ReadBackWait)
	}
	return info, err
}

// poolRenameDefaultTeam renames the project's default team to what a fresh project of
// that name has, and waits until the teams list shows it. A renamed project keeps its
// old default team name ("<old project name> Team"); the service
// can be slow to report the default team on the project itself, so the team is found
// by the id the project reports, or else by that old name, in the list of teams.
func poolRenameDefaultTeam(ctx context.Context, api poolAPI, project poolProject, info *poolProjectInfo, opts poolOptions) error {
	want := project.Name + poolDefaultTeamSuffix
	oldName := project.Was + poolDefaultTeamSuffix
	var lastErr error
	teamID := info.DefaultTeamID
	renamed := false
	err := retry.Until(ctx, retry.Options{
		What:      fmt.Sprintf("the default team of project %s to be renamed to %q", project.ID, want),
		Timeout:   retry.Bound(opts.TeamWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		teams, err := api.ListTeams(ctx, project.ID)
		if err != nil {
			lastErr = err
			return false, err // retried: the last error is named if the wait runs out
		}
		for _, team := range teams {
			if team.Name == want && (teamID == "" || team.ID == teamID) {
				return true, nil
			}
		}
		if !renamed {
			for _, team := range teams {
				if (teamID != "" && team.ID == teamID) || (teamID == "" && team.Name == oldName) {
					// The team is listed before it can be updated: "does not exist" for
					// a moment is retried until the deadline like any lag.
					teamID = team.ID
					if err := api.RenameTeam(ctx, project.ID, team.ID, want); err != nil {
						lastErr = fmt.Errorf("renaming: %w", err)
					} else {
						renamed = true
					}
					break
				}
			}
		}
		return false, nil
	})
	var timedOut *retry.TimeoutError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &timedOut) && !timedOut.ByContext:
		return fmt.Errorf("%w: project %s (was %q, project reports team id %q) could not be renamed to %q within %s (last error: %v; teams seen: %s)",
			errPoolTeamUnusable, project.ID, oldName, info.DefaultTeamID, want, opts.TeamWait, lastErr, poolDescribeTeams(ctx, api, project.ID))
	}
	return fmt.Errorf("project pool: %w", err)
}

// poolDescribeTeams lists the team ids and names of a project for an error message.
func poolDescribeTeams(ctx context.Context, api poolAPI, id uuid.UUID) string {
	teams, err := api.ListTeams(ctx, id)
	if err != nil {
		return fmt.Sprintf("listing failed: %v", err)
	}
	parts := make([]string, 0, len(teams))
	for _, team := range teams {
		parts = append(parts, fmt.Sprintf("%s=%q", team.ID, team.Name))
	}
	return fmt.Sprintf("%d [%s]", len(teams), strings.Join(parts, ", "))
}

// poolGetEventually reads a project that was just renamed, retrying while the service
// answers that it does not exist: a rename in flight can make it answer that for a moment.
func poolGetEventually(ctx context.Context, api poolAPI, id uuid.UUID, opts poolOptions) (*poolProjectInfo, error) {
	info, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("leased project %s to be readable", id),
		Timeout:   retry.Bound(opts.ReadBackWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (*poolProjectInfo, bool, error) {
		info, err := api.Get(ctx, id)
		return info, err == nil && info != nil, err
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		return nil, fmt.Errorf("project pool: leased project %s was not readable within %s (last error: %v)", id, opts.ReadBackWait, timedOut.LastError)
	}
	if err != nil {
		return nil, fmt.Errorf("project pool: %w", err)
	}
	return info, nil
}

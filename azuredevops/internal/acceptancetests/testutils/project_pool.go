package testutils

// The test-only project pool.
//
// Azure DevOps allows 1000 projects per organisation and counts soft-deleted ones
// for 28 days; they cannot be purged. A live organisation whose soft-deleted test
// fixtures fill the limit refuses every `betterado_project` create, so any
// acceptance test that declares `resource "betterado_project"` fails before it
// reaches the code under test. A test that deleted and recreated its project every
// run is what filled it. So the pool never deletes: it leases.
//
// The standing range. A fixed range of live projects named betterado-acc-pool-01 ..
// betterado-acc-pool-NN (IsStandingProjectName; NN is AZDO_TEST_PROJECT_POOL_SIZE,
// default 24, at most 99) stays live for good. The sweeper keeps them; their names
// match neither the fixture pattern nor the sweeper's.
//
// Lease, use, release. When AZDO_TEST_PROJECT_POOL=1 is set, the provider the
// acceptance tests serve (GetProviderFactories) replaces the `betterado_project`
// resource by a wrapper. Its Create picks a free standing project, renames it to the
// planned name (project_pool_standing.go) and brings it to the plan through the real
// resource's Read and Update. With none free and the range below its size, it seeds the
// range: a soft-deleted fixture (poolFixtureNameRE) is restored straight into the
// lease, which uses no new project slot (poolAcquire). With the range full it waits for
// a release (opts.LeaseWait) and then fails naming the cause. A real create is the last
// seeding resort, only when nothing soft-deleted is restorable and the organisation is
// below its limit. The wrapper's Delete does not delete: it renames the project back
// to a free standing name and leaves it live. Read, Update, ImportState and the schema
// are the real ones. Without the variable nothing is wrapped.
//
// The one soft-delete left: a project that was freshly restored for a lease and turns
// out unusable (another template, a default team that cannot be renamed) is returned
// to the deleted state, as before (poolSoftDeleteRestored). A project created by the
// real Create for a configuration the pool cannot serve (not Git and Agile) is also
// deleted by the real Delete: it never was a standing project.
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
// back to the standing name, and a restore whose wait failed is put back once; a failure
// is logged with the project id. Runs from several machines at once are not supported: a
// flock is local, so two machines could claim the same project.
//
// Capabilities. A standing project keeps the version control and process template it
// was created with. The pool serves Git with Agile (or either unset) and anything else
// falls through to the real Create with a warning.
//
// Recovery. A test process that dies leaves its leased project live under the generated
// name test-acc-<tag>-xxxxxxxxxx. ReleaseTaggedProjects (TestAccProjectPoolRelease)
// returns every such project of a run tag to the range by rename, and ProjectPoolStatus
// (TestAccProjectPoolStatus) logs the range in counts. The sweeper, with the pool on,
// returns a live fixture-named project to the range the same way instead of deleting it.
//
// A soft-deleted project can be restored without using a new slot (PATCH
// {org}/_apis/projects/{id} with {"state":"wellFormed"}), then renamed (PATCH with
// {"name":...}). The two steps matter: one PATCH with both leaves the project without
// a usable default team in most cases (TestAccProjectPoolProbe, see poolRestoreOne).
//
// With AZDO_TEST_PROJECT_POOL_STATE set, the pool also appends the ids it rejected
// (with the time) and the ids it served to two files there ("rejected", "served"; see
// project_pool_state.go): for 30 minutes later processes do not pick a rejected id.
// Unset, those two files are neither read nor written.
//
// Safety: only projects whose name matches the standing pattern or the fixture pattern
// (the sweeper's own, poolFixtureNameRE) are ever renamed or restored by this code, and
// the live-project listing never hands any other project to it.
//
// The tests of the project resource itself (and the data source tests that assert
// create-time attributes) exist to prove real creation and never use the pool: they
// call GetProviderFactoriesNoPool and skip, with PoolSkipMessage, when the variable
// is set.

import (
	"context"
	"errors"
	"fmt"
	"log"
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
const PoolSkipMessage = "org project cap: needs a free project slot"

const (
	poolProjectTypeName   = "betterado_project"
	poolDefaultTeamSuffix = " Team"
	poolWellFormedState   = "wellFormed"
	poolMaxServeAttempts  = 12
	// poolAcquireBudget bounds how long poolAcquire keeps starting new candidates: a run
	// of candidates that report no default team (another process is restoring at the
	// same time) costs time instead of failing the test.
	poolAcquireBudget  = 5 * time.Minute
	poolRestoreWait    = 90 * time.Second
	poolTeamRenameWait = 20 * time.Second
	poolSoftDeleteWait = 90 * time.Second
	poolPollInterval   = 2 * time.Second
	// poolDefaultTeamWait: a restored project that reports a default team does so
	// within seconds (7 s at most in every trial of the concurrent probe), but most of
	// them do not report one at all under load (37 of 48) and their default team renames
	// fine all the same (35 of 37). The wait is only a pause for the restore to settle:
	// the project is used when it ends, reported or not.
	poolDefaultTeamWait = 20 * time.Second
	// poolProjectRenameWait bounds the retries of the project rename: right after a
	// restore the service answers "does not exist" or "ongoing work for the team
	// project" for a while.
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

// poolFixtureNameRE is the sweeper's own fixture pattern: only a deleted project
// whose name matches it may be restored. Names that wrap a generated name
// ("acctest-" + name, name + "-renamed") do not match and are never touched.
var poolFixtureNameRE = regexp.MustCompile(`^test-acc-([a-z0-9]{1,8}-)?[a-z0-9]{10}$`)

// ProjectPoolEnabled reports whether the pool is switched on.
func ProjectPoolEnabled() bool {
	return os.Getenv(ProjectPoolEnvVar) == "1"
}

// SkipIfProjectPoolEnabled skips a test that needs a real project create when the
// pool is enabled (the organisation has no free project slot then).
func SkipIfProjectPoolEnabled(t *testing.T) {
	t.Helper()
	if ProjectPoolEnabled() {
		t.Skip(PoolSkipMessage)
	}
}

// isPoolFixtureName reports whether a project name may be taken from the pool.
func isPoolFixtureName(name string) bool {
	return poolFixtureNameRE.MatchString(name)
}

// poolProject is a project the pool may hand out.
type poolProject struct {
	ID   uuid.UUID
	Name string
	// LastUpdate is when the service last changed the project (for a deleted one, when
	// it was deleted); zero when the service did not say.
	LastUpdate time.Time
	// Was is the name the project had when it was soft-deleted; set on a project the
	// pool restored. Its default team is still named after it.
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
// sdkPoolAPI; the unit tests use a fake.
type poolAPI interface {
	// ListDeleted returns every soft-deleted project, following the continuation token.
	ListDeleted(ctx context.Context) ([]poolProject, error)
	// Restore asks for the project to be restored as wellFormed under name, in one call.
	// The pool does not use it (see poolRestoreOne); the probe compares it with the
	// two-step restore.
	Restore(ctx context.Context, id uuid.UUID, name string) error
	// RestoreOnly asks for the project to be restored as wellFormed under the name it
	// was deleted with.
	RestoreOnly(ctx context.Context, id uuid.UUID) error
	// RenameProject renames a wellFormed project.
	RenameProject(ctx context.Context, id uuid.UUID, name string) error
	// Get returns the project, or nil (and no error) when the service says it does
	// not exist (a project that was just restored answers that for about a second).
	Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error)
	// ListTeams returns the teams of the project. It is a direct read of the teams,
	// which a restored project serves sooner than it reports its default team in Get.
	ListTeams(ctx context.Context, projectID uuid.UUID) ([]poolTeam, error)
	// RenameTeam renames a team of the project.
	RenameTeam(ctx context.Context, projectID uuid.UUID, teamID, name string) error
	// SoftDelete queues the deletion of the project. Only a project the pool has just
	// restored and cannot use is ever passed to it.
	SoftDelete(ctx context.Context, id uuid.UUID) error
	// GroupNames returns the display names of the project's identity groups
	// ("[<project name>]\<group>"), which follow a rename of the project with a lag.
	GroupNames(ctx context.Context, projectID uuid.UUID) ([]string, error)
	// ListLive returns the live projects whose name is a standing or a fixture name
	// (never any other project), and the count of all live projects.
	ListLive(ctx context.Context) (poolLiveProjects, error)
}

// poolOptions bound the pool's work; the tests shrink them.
type poolOptions struct {
	// Budget is how long poolAcquire may keep starting new candidates; an attempt in
	// flight when it is spent finishes. The first candidate is always tried.
	Budget       time.Duration
	RestoreWait  time.Duration
	TeamWait     time.Duration
	DeleteWait   time.Duration
	PollInterval time.Duration
	// DefaultTeamWait bounds the wait for a restored project to report its default team.
	DefaultTeamWait time.Duration
	// RenameWait bounds the retries of the project rename.
	RenameWait time.Duration
	// Size is the size of the standing range.
	Size int
	// LeaseWait is how long a lease waits for a release when the range is full.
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
	// Preferred holds ids to try before any other candidate (the fixtures served
	// before). It orders the candidates; it never adds one.
	Preferred map[uuid.UUID]struct{}
}

func defaultPoolOptions() poolOptions {
	return poolOptions{
		Budget:          poolAcquireBudget,
		RestoreWait:     poolRestoreWait,
		TeamWait:        poolTeamRenameWait,
		DeleteWait:      poolSoftDeleteWait,
		PollInterval:    poolPollInterval,
		DefaultTeamWait: poolDefaultTeamWait,
		RenameWait:      poolProjectRenameWait,
		Size:            poolDefaultSize,
		LeaseWait:       poolLeaseBudget,
		LeasePoll:       poolLeasePollInterval,
		ClaimWait:       poolClaimWait,
		ClaimPoll:       poolClaimPoll,
		GroupWait:       poolGroupWait,
		Intn:            rand.IntN, //nolint:gosec // a fixture choice, not a security decision
	}
}

// errPoolTeamUnusable says a restored project's default team could not be found or
// renamed: some soft-deleted fixtures come back with a default team the service
// lists but will not update ("does not exist"), and waiting does not change that. The
// project is put back and another one is tried.
var errPoolTeamUnusable = errors.New("the default team of the restored project cannot be renamed")

// errPoolNoCandidate says no soft-deleted project matches the fixture pattern, so
// nothing can be restored.
var errPoolNoCandidate = errors.New("no soft-deleted project matches the fixture pattern")

// errPoolTaken says another process restored the candidate first and now holds it
// under another name.
var errPoolTaken = errors.New("project was restored by another process")

// poolInFlight serialises acquisitions inside one test process: two parallel tests
// never race for the same candidate. Across processes the retry in poolAcquire
// covers the race.
var poolInFlight = struct {
	sync.Mutex
	ids map[uuid.UUID]struct{}
}{ids: map[uuid.UUID]struct{}{}}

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

func poolClaim(id uuid.UUID) bool {
	poolInFlight.Lock()
	defer poolInFlight.Unlock()
	if _, held := poolInFlight.ids[id]; held {
		return false
	}
	poolInFlight.ids[id] = struct{}{}
	return true
}

func poolUnclaim(id uuid.UUID) {
	poolInFlight.Lock()
	defer poolInFlight.Unlock()
	delete(poolInFlight.ids, id)
}

// poolCandidates keeps only the deleted projects that match the fixture pattern and
// are not excluded. It never returns a project with any other name.
func poolCandidates(deleted []poolProject, exclude map[uuid.UUID]struct{}) []poolProject {
	out := make([]poolProject, 0, len(deleted))
	for _, p := range deleted {
		if !isPoolFixtureName(p.Name) {
			continue
		}
		if _, skip := exclude[p.ID]; skip {
			continue
		}
		out = append(out, p)
	}
	return out
}

// poolPick returns a random element of candidates that is not in tried.
func poolPick(candidates []poolProject, tried map[uuid.UUID]struct{}, intn func(int) int) (poolProject, bool) {
	return poolPickPreferred(candidates, tried, nil, intn)
}

// poolPickPreferred returns a random element of the candidates that are in preferred
// and not in tried; only when there is none, a random element of the other untried
// candidates. An id of preferred that is not among the candidates is never returned.
func poolPickPreferred(candidates []poolProject, tried, preferred map[uuid.UUID]struct{}, intn func(int) int) (poolProject, bool) {
	open := make([]poolProject, 0, len(candidates))
	liked := make([]poolProject, 0, len(candidates))
	for _, c := range candidates {
		if _, done := tried[c.ID]; done {
			continue
		}
		open = append(open, c)
		if _, ok := preferred[c.ID]; ok {
			liked = append(liked, c)
		}
	}
	if len(liked) > 0 {
		return liked[intn(len(liked))], true
	}
	if len(open) == 0 {
		return poolProject{}, false
	}
	return open[intn(len(open))], true
}

// poolAcquire restores a random fixture-named deleted project under name and waits
// until the service shows it wellFormed under that name. A failed restore call, or a
// candidate another process took first, moves on to another candidate, up to
// opts.Budget; the error after that says why every attempt failed. Candidates in
// exclude are never chosen; those in opts.Preferred are tried first.
func poolAcquire(ctx context.Context, api poolAPI, name string, exclude map[uuid.UUID]struct{}, opts poolOptions) (poolProject, error) {
	if name == "" {
		return poolProject{}, errors.New("project pool: the planned project name is empty")
	}
	deleted, err := api.ListDeleted(ctx)
	if err != nil {
		return poolProject{}, fmt.Errorf("project pool: listing deleted projects: %w", err)
	}
	candidates := poolCandidates(deleted, exclude)
	if len(candidates) == 0 {
		return poolProject{}, fmt.Errorf("project pool: %w (%d deleted in total)", errPoolNoCandidate, len(deleted))
	}

	tried := map[uuid.UUID]struct{}{}
	var failures []error
	started := time.Now()
	deadline := started.Add(opts.Budget)
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return poolProject{}, fmt.Errorf("project pool: %w", err)
		}
		if attempt > 0 && !time.Now().Before(deadline) {
			break
		}
		pick, ok := poolPickPreferred(candidates, tried, opts.Preferred, opts.Intn)
		if !ok {
			break
		}
		tried[pick.ID] = struct{}{}
		if !poolClaim(pick.ID) {
			failures = append(failures, fmt.Errorf("%s: held by another test in this process", pick.ID))
			continue
		}
		restored, err := poolRestoreOne(ctx, api, pick, name, opts)
		poolUnclaim(pick.ID)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", pick.ID, err))
			continue
		}
		log.Printf("[pool] restored %s (was %s) as %s", restored.ID, pick.Name, name)
		return restored, nil
	}
	return poolProject{}, fmt.Errorf("project pool: no project could be restored as %q after %d attempt(s) in %s (%d candidate(s), budget %s): %w",
		name, len(tried), time.Since(started).Round(time.Second), len(candidates), opts.Budget, errors.Join(failures...))
}

// poolRestoreOne restores one candidate in two steps and brings it to name: restore it
// under the name it was deleted with, wait until it is wellFormed, give it a moment to
// report its default team, then rename the project (retrying while the service says the
// restore is still at work). Restoring and renaming in one call leaves the project
// without a usable default team in about 5 of 8 cases (TestAccProjectPoolProbe: 3 of 8
// renames of the default team succeeded, against 7 of 8 in two steps). A project
// restored here that cannot be brought to name is soft-deleted again; one another
// process took is left alone. Whether the default team can be renamed is decided
// afterwards by poolRenameDefaultTeam, which finds the team by id or by its old name.
func poolRestoreOne(ctx context.Context, api poolAPI, pick poolProject, name string, opts poolOptions) (poolProject, error) {
	if err := api.RestoreOnly(ctx, pick.ID); err != nil {
		return poolProject{}, fmt.Errorf("restore call: %w", err)
	}
	if _, err := poolWaitWellFormed(ctx, api, pick.ID, pick.Name, opts); err != nil {
		if errors.Is(err, errPoolTaken) {
			return poolProject{}, err
		}
		// The restore was sent and the project never showed up wellFormed under its name
		// (or the context ended): it may be live now. One bounded attempt to put it back.
		return poolProject{}, poolPutBack(api, pick.ID, opts, err)
	}
	if err := poolWaitDefaultTeam(ctx, api, pick.ID, opts); err != nil {
		if ctx.Err() != nil {
			return poolProject{}, poolPutBack(api, pick.ID, opts, err)
		}
		log.Printf("[pool] %s: %v; going on without it", pick.ID, err)
	}
	if err := poolRenameProject(ctx, api, pick.ID, name, opts); err != nil {
		return poolProject{}, poolPutBack(api, pick.ID, opts, fmt.Errorf("renaming the project: %w", err))
	}
	if _, err := poolWaitWellFormedAs(ctx, api, pick.ID, name, pick.Name, opts); err != nil {
		if errors.Is(err, errPoolTaken) {
			return poolProject{}, err
		}
		return poolProject{}, poolPutBack(api, pick.ID, opts, err)
	}
	return poolProject{ID: pick.ID, Name: name, Was: pick.Name}, nil
}

// poolRenameProject renames the project, retrying every error for opts.RenameWait: a
// project that was just restored answers "does not exist" (VS800075) or "ongoing work
// for the team project" (VS402392) until the restore has finished.
func poolRenameProject(ctx context.Context, api poolAPI, id uuid.UUID, name string, opts poolOptions) error {
	err := retry.Retry(ctx, retry.Options{
		What:      fmt.Sprintf("project %s to be renamed to %q", id, name),
		Timeout:   retry.Bound(opts.RenameWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) error { return api.RenameProject(ctx, id, name) })
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext && timedOut.LastError != nil {
		return fmt.Errorf("not renamed within %s: last error: %w", opts.RenameWait, timedOut.LastError)
	}
	return err
}

// poolPutBack soft-deletes a project the pool restored and cannot use, and returns
// cause (joined with the failure to put it back, if any).
func poolPutBack(api poolAPI, id uuid.UUID, opts poolOptions, cause error) error {
	// No request: the project pool serves a test fixture outside any Terraform operation.
	ctx, cancel := context.WithTimeout(context.Background(), opts.DeleteWait+opts.PollInterval)
	defer cancel()
	if err := poolSoftDeleteRestored(ctx, api, id, opts); err != nil {
		log.Printf("[pool] project %s was restored by this process and could not be put back: %v; it may be live under its old fixture name "+
			"(TestAccProjectPoolStatus counts leased projects; TestAccProjectPoolRelease returns those of a run tag)", id, err)
		return errors.Join(cause, err)
	}
	return cause
}

// poolWaitDefaultTeam polls until the project reports a default team or
// opts.DefaultTeamWait passes. Not reporting one is not a failure of the project (see
// poolDefaultTeamWait): the error says so, and only a context that ended stops the
// restore.
func poolWaitDefaultTeam(ctx context.Context, api poolAPI, id uuid.UUID, opts poolOptions) error {
	err := retry.Until(ctx, retry.Options{
		What:      fmt.Sprintf("project %s to report a default team", id),
		Timeout:   retry.Bound(opts.DefaultTeamWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		info, err := api.Get(ctx, id)
		if err != nil {
			return false, err
		}
		return info != nil && info.DefaultTeamID != "", nil
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		if timedOut.LastError != nil {
			return fmt.Errorf("project %s reported no default team within %s: last error: %w", id, opts.DefaultTeamWait, timedOut.LastError)
		}
		return fmt.Errorf("project %s reported no default team within %s", id, opts.DefaultTeamWait)
	}
	return err
}

// poolWaitWellFormed polls until the project is wellFormed under name. A project
// that is wellFormed under another name was taken by another process.
func poolWaitWellFormed(ctx context.Context, api poolAPI, id uuid.UUID, name string, opts poolOptions) (*poolProjectInfo, error) {
	return poolWaitWellFormedAs(ctx, api, id, name, "", opts)
}

// poolWaitWellFormedAs is poolWaitWellFormed for a project this process has just
// renamed: it is eventually consistent, so the project still answering under the name
// it had (stale) is the rename's lag and is polled on, not taken by another process.
func poolWaitWellFormedAs(ctx context.Context, api poolAPI, id uuid.UUID, name, stale string, opts poolOptions) (*poolProjectInfo, error) {
	info, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("project %s to be wellFormed as %q", id, name),
		Timeout:   retry.Bound(opts.RestoreWait), // a zero wait is one real try, not the default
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
			return nil, fmt.Errorf("not wellFormed as %q within %s: last error: %w", name, opts.RestoreWait, timedOut.LastError)
		}
		return nil, fmt.Errorf("not wellFormed as %q within %s", name, opts.RestoreWait)
	}
	return info, err
}

// poolRenameDefaultTeam renames the restored project's default team to what a fresh
// project of that name has, and waits until the teams list shows it. A restored
// project keeps its old default team name ("<old project name> Team"); the service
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

// poolSoftDeleteRestored soft-deletes a restored project again, so a failed create does not
// leave it live, and waits until the service stops serving it. Only a project the
// pool restored in this call is ever released.
func poolSoftDeleteRestored(ctx context.Context, api poolAPI, id uuid.UUID, opts poolOptions) error {
	queued := false
	err := retry.Until(ctx, retry.Options{
		What:      fmt.Sprintf("restored project %s to be soft-deleted", id),
		Timeout:   retry.Bound(opts.DeleteWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		if !queued {
			if err := api.SoftDelete(ctx, id); err != nil {
				return false, err
			}
			queued = true
		}
		info, err := api.Get(ctx, id)
		return err == nil && info == nil, err
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		return fmt.Errorf("project pool: could not soft-delete restored project %s within %s (last error: %v)", id, opts.DeleteWait, timedOut.LastError)
	}
	if err != nil {
		return fmt.Errorf("project pool: soft-deleting %s: %w", id, err)
	}
	return nil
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

// poolGetEventually reads a project that was just restored, retrying while the
// service answers that it does not exist: right after a restore the project can
// answer wellFormed once and then "does not exist" again for a moment.
func poolGetEventually(ctx context.Context, api poolAPI, id uuid.UUID, opts poolOptions) (*poolProjectInfo, error) {
	info, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("restored project %s to be readable", id),
		Timeout:   retry.Bound(opts.RestoreWait), // a zero wait is one real try, not the default
		Interval:  opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (*poolProjectInfo, bool, error) {
		info, err := api.Get(ctx, id)
		return info, err == nil && info != nil, err
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		return nil, fmt.Errorf("project pool: restored project %s was not readable within %s (last error: %v)", id, opts.RestoreWait, timedOut.LastError)
	}
	if err != nil {
		return nil, fmt.Errorf("project pool: %w", err)
	}
	return info, nil
}

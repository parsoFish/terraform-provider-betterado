package testutils

// The test-only project pool.
//
// Azure DevOps allows 1000 projects per organisation and counts soft-deleted ones
// for 28 days; they cannot be purged. A live organisation whose soft-deleted test
// fixtures fill the limit refuses every `betterado_project` create, so any
// acceptance test that declares `resource "betterado_project"` fails before it
// reaches the code under test.
//
// A soft-deleted project can be restored and renamed in one call without using a
// new slot (PATCH {org}/_apis/projects/{id} with {"state":"wellFormed","name":...}).
// When AZDO_TEST_PROJECT_POOL=1 is set, the provider the acceptance tests serve
// (GetProviderFactories) replaces the `betterado_project` resource by a wrapper
// whose Create restores such a fixture instead of creating one, then brings it to
// the plan through the real resource's Read and Update. Read, Update, Delete,
// ImportState and the schema are the real ones: Delete soft-deletes, which returns
// the project to the pool. Without the variable nothing is wrapped.
//
// About two restored fixtures in three turn out unusable, and every test process
// would rediscover the same ones. With AZDO_TEST_PROJECT_POOL_STATE set to a
// directory, the pool appends the ids it rejected and the ids it served to two files
// there ("rejected", "served"; see project_pool_state.go): later processes never pick
// a rejected id and try the served ones first. Unset, no file is read or written.
//
// Safety: only soft-deleted projects whose name matches the fixture pattern (the
// sweeper's own, poolFixtureNameRE) are ever restored, renamed or deleted.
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
)

// ProjectPoolEnvVar enables the pool when it is exactly "1".
const ProjectPoolEnvVar = "AZDO_TEST_PROJECT_POOL"

// PoolSkipMessage is the skip message of the tests that need a real project create.
const PoolSkipMessage = "org project cap: needs a free project slot"

const (
	poolProjectTypeName    = "betterado_project"
	poolDefaultTeamSuffix  = " Team"
	poolWellFormedState    = "wellFormed"
	poolMaxRestoreAttempts = 6
	poolMaxServeAttempts   = 12
	poolRestoreWait        = 90 * time.Second
	poolTeamRenameWait     = 20 * time.Second
	poolSoftDeleteWait     = 90 * time.Second
	poolPollInterval       = 2 * time.Second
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
	// Restore asks for the project to be restored as wellFormed under name.
	Restore(ctx context.Context, id uuid.UUID, name string) error
	// Get returns the project, or nil (and no error) when the service says it does
	// not exist (a project that was just restored answers that for about a second).
	Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error)
	// ListTeams returns the teams of the project. It is a direct read of the teams,
	// which a restored project serves sooner than it reports its default team in Get.
	ListTeams(ctx context.Context, projectID uuid.UUID) ([]poolTeam, error)
	// RenameTeam renames a team of the project.
	RenameTeam(ctx context.Context, projectID uuid.UUID, teamID, name string) error
	// SoftDelete queues the deletion of the project.
	SoftDelete(ctx context.Context, id uuid.UUID) error
}

// poolOptions bound the pool's work; the tests shrink them.
type poolOptions struct {
	MaxAttempts  int
	RestoreWait  time.Duration
	TeamWait     time.Duration
	DeleteWait   time.Duration
	PollInterval time.Duration
	// Intn picks a random index in [0, n).
	Intn func(n int) int
	// Preferred holds ids to try before any other candidate (the fixtures served
	// before). It orders the candidates; it never adds one.
	Preferred map[uuid.UUID]struct{}
}

func defaultPoolOptions() poolOptions {
	return poolOptions{
		MaxAttempts:  poolMaxRestoreAttempts,
		RestoreWait:  poolRestoreWait,
		TeamWait:     poolTeamRenameWait,
		DeleteWait:   poolSoftDeleteWait,
		PollInterval: poolPollInterval,
		Intn:         rand.IntN, //nolint:gosec // a fixture choice, not a security decision
	}
}

// errPoolTeamUnusable says a restored project's default team could not be found or
// renamed: some soft-deleted fixtures come back with a default team the service
// lists but will not update ("does not exist"), and waiting does not change that. The
// project is put back and another one is tried.
var errPoolTeamUnusable = errors.New("the default team of the restored project cannot be renamed")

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

// poolSleep waits for d or for ctx to end.
func poolSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// poolAcquire restores a random fixture-named deleted project under name and waits
// until the service shows it wellFormed under that name. A failed restore call, or a
// candidate another process took first, moves on to another candidate, up to
// opts.MaxAttempts; the error after that says why every attempt failed. Candidates in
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
		return poolProject{}, fmt.Errorf("project pool: no soft-deleted project matches the fixture pattern (%d deleted in total)", len(deleted))
	}

	tried := map[uuid.UUID]struct{}{}
	var failures []error
	for attempt := 0; attempt < opts.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return poolProject{}, fmt.Errorf("project pool: %w", err)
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
	return poolProject{}, fmt.Errorf("project pool: no project could be restored as %q after %d attempt(s) (%d candidate(s)): %w",
		name, len(tried), len(candidates), errors.Join(failures...))
}

// poolRestoreOne restores one candidate and waits for it to show under name.
func poolRestoreOne(ctx context.Context, api poolAPI, pick poolProject, name string, opts poolOptions) (poolProject, error) {
	if err := api.Restore(ctx, pick.ID, name); err != nil {
		return poolProject{}, fmt.Errorf("restore call: %w", err)
	}
	if _, err := poolWaitWellFormed(ctx, api, pick.ID, name, opts); err != nil {
		return poolProject{}, err
	}
	return poolProject{ID: pick.ID, Name: name, Was: pick.Name}, nil
}

// poolWaitWellFormed polls until the project is wellFormed under name. A project
// that is wellFormed under another name was taken by another process.
func poolWaitWellFormed(ctx context.Context, api poolAPI, id uuid.UUID, name string, opts poolOptions) (*poolProjectInfo, error) {
	deadline := time.Now().Add(opts.RestoreWait)
	var lastErr error
	for {
		info, err := api.Get(ctx, id)
		switch {
		case err != nil:
			lastErr = err
		case info != nil && info.State == poolWellFormedState && info.Name == name:
			return info, nil
		case info != nil && info.State == poolWellFormedState:
			return nil, fmt.Errorf("%w (it is now %q)", errPoolTaken, info.Name)
		}
		if !time.Now().Before(deadline) {
			if lastErr != nil {
				return nil, fmt.Errorf("not wellFormed as %q within %s: last error: %w", name, opts.RestoreWait, lastErr)
			}
			return nil, fmt.Errorf("not wellFormed as %q within %s", name, opts.RestoreWait)
		}
		if err := poolSleep(ctx, opts.PollInterval); err != nil {
			return nil, err
		}
	}
}

// poolRenameDefaultTeam renames the restored project's default team to what a fresh
// project of that name has, and waits until the teams list shows it. A restored
// project keeps its old default team name ("<old project name> Team"); the service
// can be slow to report the default team on the project itself, so the team is found
// by the id the project reports, or else by that old name, in the list of teams.
func poolRenameDefaultTeam(ctx context.Context, api poolAPI, project poolProject, info *poolProjectInfo, opts poolOptions) error {
	want := project.Name + poolDefaultTeamSuffix
	oldName := project.Was + poolDefaultTeamSuffix
	deadline := time.Now().Add(opts.TeamWait)
	var lastErr error
	teamID := info.DefaultTeamID
	renamed := false
	for {
		teams, err := api.ListTeams(ctx, project.ID)
		if err != nil {
			lastErr = err
		} else {
			for _, team := range teams {
				if team.Name == want && (teamID == "" || team.ID == teamID) {
					return nil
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
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%w: project %s (was %q, project reports team id %q) could not be renamed to %q within %s (last error: %v; teams seen: %s)",
				errPoolTeamUnusable, project.ID, oldName, info.DefaultTeamID, want, opts.TeamWait, lastErr, poolDescribeTeams(ctx, api, project.ID))
		}
		if err := poolSleep(ctx, opts.PollInterval); err != nil {
			return fmt.Errorf("project pool: %w", err)
		}
	}
}

// poolRelease soft-deletes a restored project again, so a failed create does not
// leave it live, and waits until the service stops serving it. Only a project the
// pool restored in this call is ever released.
func poolRelease(ctx context.Context, api poolAPI, id uuid.UUID, opts poolOptions) error {
	deadline := time.Now().Add(opts.DeleteWait)
	var lastErr error
	queued := false
	for {
		if !queued {
			if err := api.SoftDelete(ctx, id); err != nil {
				lastErr = err
			} else {
				queued = true
			}
		}
		if queued {
			info, err := api.Get(ctx, id)
			if err == nil && info == nil {
				return nil
			}
			if err != nil {
				lastErr = err
			}
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("project pool: could not soft-delete restored project %s within %s (last error: %v)", id, opts.DeleteWait, lastErr)
		}
		if err := poolSleep(ctx, opts.PollInterval); err != nil {
			return fmt.Errorf("project pool: soft-deleting %s: %w", id, err)
		}
	}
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
	deadline := time.Now().Add(opts.RestoreWait)
	var lastErr error
	for {
		info, err := api.Get(ctx, id)
		if err == nil && info != nil {
			return info, nil
		}
		if err != nil {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("project pool: restored project %s was not readable within %s (last error: %v)", id, opts.RestoreWait, lastErr)
		}
		if err := poolSleep(ctx, opts.PollInterval); err != nil {
			return nil, fmt.Errorf("project pool: %w", err)
		}
	}
}

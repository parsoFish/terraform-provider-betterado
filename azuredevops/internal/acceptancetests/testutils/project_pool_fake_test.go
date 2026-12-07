package testutils

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// poolFakeAPI is an in-memory poolAPI.
type poolFakeAPI struct {
	mu           sync.Mutex
	deleted      []poolProject
	listErr      error
	restoreErr   map[uuid.UUID]error  // restore calls that fail
	takenBy      map[uuid.UUID]string // a project another process renamed first
	live         map[uuid.UUID]*poolProjectInfo
	teams        map[uuid.UUID][]poolTeam
	brokenTeam   map[uuid.UUID]bool // RenameTeam always answers "does not exist" for these
	renameFails  int                // RenameTeam answers "does not exist" this many times first
	hideDefault  bool               // Get does not report the default team of a restored project
	restoreDelay time.Duration      // every restore call takes this long
	restoreLog   []uuid.UUID
	renames      []string
	softDeleted  []uuid.UUID
	// defaultDelay is the number of Get calls a restored project answers without its
	// default team before it reports it; hideDefault never reports it.
	defaultDelay   int
	hideDefaultFor map[uuid.UUID]bool // projects that never report their default team
	// renameLag is the number of Get calls after RenameProject that still answer with
	// the old name (the service is eventually consistent).
	renameLag        int
	lagOldName       map[uuid.UUID]string
	lagLeft          map[uuid.UUID]int
	getCalls         map[uuid.UUID]int
	projectRenameErr map[uuid.UUID]error
	// projectRenameFails is the number of RenameProject calls that answer with the
	// restore-still-at-work error before one succeeds.
	projectRenameFails int
	calls              []string // every mutating call, in order
	// standing-range behaviour
	// groupStale makes the identity groups of a project carry the given name for the
	// next groupStaleCalls[id] calls of GroupNames, as after a rename.
	groupStale      map[uuid.UUID]string
	groupStaleCalls map[uuid.UUID]int
	groupNamesErr   error
	// restoreSilently: the restore call succeeds but the project never shows up live.
	restoreSilently map[uuid.UUID]bool
	listLiveErr     error
	otherLive       int                  // live projects outside both patterns: counted, never listed
	afterRename     map[uuid.UUID]string // another process renames the project right after ours
	renamedIDs      []uuid.UUID          // every RenameProject call, by project
	renameCallsN    int
	// renameDelay makes every RenameProject call take this long; inFlight and maxInFlight
	// count the calls running at once.
	renameDelay           time.Duration
	inFlight, maxInFlight int32
}

func newPoolFakeAPI(deleted ...poolProject) *poolFakeAPI {
	return &poolFakeAPI{
		deleted:    deleted,
		restoreErr: map[uuid.UUID]error{},
		takenBy:    map[uuid.UUID]string{},
		live:       map[uuid.UUID]*poolProjectInfo{},
		teams:      map[uuid.UUID][]poolTeam{},

		hideDefaultFor:   map[uuid.UUID]bool{},
		lagOldName:       map[uuid.UUID]string{},
		lagLeft:          map[uuid.UUID]int{},
		getCalls:         map[uuid.UUID]int{},
		projectRenameErr: map[uuid.UUID]error{},
		afterRename:      map[uuid.UUID]string{},
		restoreSilently:  map[uuid.UUID]bool{},
		groupStale:       map[uuid.UUID]string{},
		groupStaleCalls:  map[uuid.UUID]int{},
	}
}

// ListLive lists the wellFormed projects with a managed name, as the real API does.
func (f *poolFakeAPI) ListLive(context.Context) (poolLiveProjects, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := poolLiveProjects{Total: f.otherLive}
	for id, info := range f.live {
		if info.State != poolWellFormedState {
			continue
		}
		out.Total++
		if isPoolManagedName(info.Name) {
			out.Managed = append(out.Managed, poolProject{ID: id, Name: info.Name})
		}
	}
	sort.Slice(out.Managed, func(i, j int) bool { return out.Managed[i].Name < out.Managed[j].Name })
	return out, f.listLiveErr
}

// addLive adds a live wellFormed project (a standing one, a leased one or any other).
func (f *poolFakeAPI) addLive(name string) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	teamID := "team-" + id.String()
	f.live[id] = &poolProjectInfo{Name: name, State: poolWellFormedState, DefaultTeamID: teamID, DefaultTeamName: name + " Team"}
	f.teams[id] = []poolTeam{{ID: teamID, Name: name + " Team"}}
	return id
}

// nameOf returns the current name of a live project ("" when it is not live).
func (f *poolFakeAPI) nameOf(id uuid.UUID) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if info, ok := f.live[id]; ok {
		return info.Name
	}
	return ""
}

func (f *poolFakeAPI) callLog() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}

func (f *poolFakeAPI) ListDeleted(context.Context) ([]poolProject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]poolProject(nil), f.deleted...), f.listErr
}

func (f *poolFakeAPI) Restore(_ context.Context, id uuid.UUID, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "restore-named")
	return f.restoreLocked(id, name)
}

// RestoreOnly restores under the name the project was deleted with.
func (f *poolFakeAPI) RestoreOnly(_ context.Context, id uuid.UUID) error {
	time.Sleep(f.restoreDelay)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "restore-only")
	name := "old"
	for _, p := range f.deleted {
		if p.ID == id {
			name = p.Name
		}
	}
	return f.restoreLocked(id, name)
}

func (f *poolFakeAPI) RenameProject(_ context.Context, id uuid.UUID, name string) error {
	if n := atomic.AddInt32(&f.inFlight, 1); n > atomic.LoadInt32(&f.maxInFlight) {
		atomic.StoreInt32(&f.maxInFlight, n)
	}
	time.Sleep(f.renameDelay)
	defer atomic.AddInt32(&f.inFlight, -1)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "rename-project")
	f.renamedIDs = append(f.renamedIDs, id)
	f.renameCallsN++
	if err := f.projectRenameErr[id]; err != nil {
		return err
	}
	for other, info := range f.live {
		if other != id && info.Name == name {
			return errors.New("a project with that name already exists")
		}
	}
	if f.projectRenameFails > 0 {
		f.projectRenameFails--
		return errors.New("VS402392: Project operation may not be performed due to ongoing work for the team project")
	}
	if info, ok := f.live[id]; ok {
		f.lagOldName[id], f.lagLeft[id] = info.Name, f.renameLag
		info.Name = name
		if other := f.afterRename[id]; other != "" {
			info.Name = other
			delete(f.afterRename, id)
		}
	}
	return nil
}

// restoreLocked is the restore, with f.mu held.
func (f *poolFakeAPI) restoreLocked(id uuid.UUID, name string) error {
	f.restoreLog = append(f.restoreLog, id)
	if err := f.restoreErr[id]; err != nil {
		return err
	}
	if other := f.takenBy[id]; other != "" {
		name = other
	}
	oldName := "old"
	for _, p := range f.deleted {
		if p.ID == id {
			oldName = p.Name
		}
	}
	teamID := "team-" + id.String()
	f.teams[id] = []poolTeam{{ID: "other-" + id.String(), Name: "Another Team"}, {ID: teamID, Name: oldName + " Team"}}
	info := &poolProjectInfo{Name: name, State: poolWellFormedState, DefaultTeamID: teamID, DefaultTeamName: oldName + " Team"}
	if f.hideDefault {
		info.DefaultTeamID, info.DefaultTeamName = "", ""
	}
	if f.restoreSilently[id] {
		return nil
	}
	f.live[id] = info
	return nil
}

func (f *poolFakeAPI) Get(_ context.Context, id uuid.UUID) (*poolProjectInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if info, ok := f.live[id]; ok {
		f.getCalls[id]++
		copied := *info
		if f.lagLeft[id] > 0 {
			f.lagLeft[id]--
			copied.Name = f.lagOldName[id]
		}
		if f.getCalls[id] <= f.defaultDelay || f.hideDefaultFor[id] {
			copied.DefaultTeamID, copied.DefaultTeamName = "", ""
		}
		return &copied, nil
	}
	return nil, nil
}

func (f *poolFakeAPI) ListTeams(_ context.Context, id uuid.UUID) ([]poolTeam, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]poolTeam(nil), f.teams[id]...), nil
}

func (f *poolFakeAPI) RenameTeam(_ context.Context, id uuid.UUID, teamID, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "rename-team")
	if f.brokenTeam[id] {
		return errors.New("the team does not exist, or you do not have permission to access it")
	}
	if f.renameFails > 0 {
		f.renameFails--
		return errors.New("the team does not exist, or you do not have permission to access it")
	}
	f.renames = append(f.renames, name)
	for i := range f.teams[id] {
		if f.teams[id][i].ID == teamID {
			f.teams[id][i].Name = name
		}
	}
	return nil
}

func (f *poolFakeAPI) SoftDelete(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "soft-delete")
	f.softDeleted = append(f.softDeleted, id)
	delete(f.live, id)
	return nil
}

func poolTestOptions() poolOptions {
	return poolOptions{
		Budget:       time.Minute,
		RestoreWait:  40 * time.Millisecond,
		TeamWait:     40 * time.Millisecond,
		DeleteWait:   40 * time.Millisecond,
		PollInterval: time.Millisecond,
		Size:         4,
		LeaseWait:    60 * time.Millisecond,
		LeasePoll:    time.Millisecond,
		ClaimWait:    40 * time.Millisecond,
		ClaimPoll:    time.Millisecond,
		GroupWait:    40 * time.Millisecond,
		Intn:         func(int) int { return 0 },
	}
}

func poolTestProject(name string) poolProject {
	return poolProject{ID: uuid.New(), Name: name}
}

// GroupNames reports the project's groups named after its name, or after groupStale[id]
// while groupStaleCalls[id] is positive.
func (f *poolFakeAPI) GroupNames(_ context.Context, id uuid.UUID) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.groupNamesErr != nil {
		return nil, f.groupNamesErr
	}
	info, ok := f.live[id]
	if !ok {
		return nil, nil
	}
	name := info.Name
	if f.groupStaleCalls[id] > 0 {
		f.groupStaleCalls[id]--
		name = f.groupStale[id]
	}
	return []string{"[" + name + "]\\Readers", "[" + name + "]\\Contributors"}, nil
}

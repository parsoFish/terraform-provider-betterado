package testutils

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
)

func poolStateTestRead(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	// the first field of every line: the id (a rejected line carries a time after it)
	var ids []string
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 {
			ids = append(ids, fields[0])
		}
	}
	return ids
}

func poolStateTestWrite(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func poolStateTestIDs(ids ...uuid.UUID) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

func TestPoolState_unsetVariableMeansNoFileAccess(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	t.Setenv(ProjectPoolStateEnvVar, "")

	state := poolStateFromEnv()
	if state != nil {
		t.Fatalf("state with the variable unset = %+v, want none", state)
	}
	// every operation of a missing state is a no-op and reports nothing
	id := uuid.New()
	state.recordRejected(id)
	state.recordServed(id)
	if got := state.rejectedIDs(); len(got) != 0 {
		t.Fatalf("rejected = %v, want none", got)
	}
	if got := state.servedIDs(); len(got) != 0 {
		t.Fatalf("served = %v, want none", got)
	}
	entries, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the working directory gained %d entries, want none", len(entries))
	}
}

func TestPoolState_variableSelectsTheDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	t.Setenv(ProjectPoolStateEnvVar, dir)
	first, second := poolStateFromEnv(), poolStateFromEnv()
	if first == nil || first != second {
		t.Fatalf("poolStateFromEnv = %p then %p, want one shared state per directory", first, second)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("selecting the directory created it (stat err %v): files appear on demand", err)
	}
}

func TestPoolState_rejectedIDsPersistAcrossProcesses(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "state")
	a, b := uuid.New(), uuid.New()

	process1 := newPoolState(dir)
	process1.recordRejected(a)
	process1.recordRejected(b)

	process2 := newPoolState(dir) // a fresh in-memory state over the same directory
	got := process2.rejectedIDs()
	if len(got) != 2 {
		t.Fatalf("second process sees %v, want %v and %v", got, a, b)
	}
	if _, ok := got[a]; !ok {
		t.Fatalf("second process misses %v", a)
	}
	if _, ok := got[b]; !ok {
		t.Fatalf("second process misses %v", b)
	}
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateRejectedFile)); len(lines) != 2 {
		t.Fatalf("rejected file has %v, want one line per id", lines)
	}
	if served := process2.servedIDs(); len(served) != 0 {
		t.Fatalf("served = %v, want none", served)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("state directory mode = %o, want 700", perm)
	}
	fileInfo, err := os.Stat(filepath.Join(dir, poolStateRejectedFile))
	if err != nil {
		t.Fatal(err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Errorf("state file mode = %o, want 600", perm)
	}
}

func TestPoolState_servedIDsPersistAndAreWrittenOncePerProcess(t *testing.T) {
	dir := t.TempDir()
	id := uuid.New()

	process1 := newPoolState(dir)
	process1.recordServed(id)
	process1.recordServed(id)
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateServedFile)); len(lines) != 1 || lines[0] != id.String() {
		t.Fatalf("served file = %v, want the id once", lines)
	}
	if _, ok := newPoolState(dir).servedIDs()[id]; !ok {
		t.Fatal("a second process does not see the served id")
	}
	// another process appends its own line; the shared file keeps both
	newPoolState(dir).recordServed(id)
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateServedFile)); len(lines) != 2 {
		t.Fatalf("served file = %v, want one line per process that served it", lines)
	}
}

func TestPoolState_ignoresLinesThatAreNotUUIDs(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	stamp := fmt.Sprint(now.Unix())
	good := uuid.New()
	poolStateTestWrite(t, filepath.Join(dir, poolStateRejectedFile),
		"", "not a uuid "+stamp, "# comment", "test-acc-abcdefghij "+stamp, good.String()+" "+stamp,
		"  "+uuid.New().String()+" "+stamp+"  extra", good.String()[:35]+" "+stamp, "Fabrikam "+stamp,
		uuid.New().String()+" soon", uuid.New().String()+" -5", uuid.New().String()+" 1.5")
	state := newPoolState(dir)
	state.now = func() time.Time { return now }
	got := state.rejectedIDs()
	if len(got) != 1 {
		t.Fatalf("rejected = %v, want only %v", got, good)
	}
	if _, ok := got[good]; !ok {
		t.Fatalf("rejected = %v, want %v", got, good)
	}

	servedDir := t.TempDir()
	poolStateTestWrite(t, filepath.Join(servedDir, poolStateServedFile), "garbage", good.String(), "")
	if served := newPoolState(servedDir).servedIDs(); len(served) != 1 {
		t.Fatalf("served = %v, want only %v", served, good)
	}
}

func TestPoolState_aRejectedEntryExpiresAndOneWithoutATimeIsIgnored(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	at := func(age time.Duration) string { return fmt.Sprint(now.Add(-age).Unix()) }
	fresh, edge, stale, untimed, future := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	poolStateTestWrite(
		t, filepath.Join(dir, poolStateRejectedFile),
		fresh.String()+" "+at(time.Minute),
		edge.String()+" "+at(poolStateRejectedTTL),
		stale.String()+" "+at(poolStateRejectedTTL+time.Second),
		untimed.String(),
		future.String()+" "+at(-24*time.Hour),
	)
	state := newPoolState(dir)
	state.now = func() time.Time { return now }
	got := state.rejectedIDs()
	if len(got) != 2 {
		t.Fatalf("rejected = %v, want the fresh entry and the one exactly at the limit", got)
	}
	for _, id := range []uuid.UUID{fresh, edge} {
		if _, ok := got[id]; !ok {
			t.Errorf("rejected misses %v", id)
		}
	}
	// the same file read later: the fresh one has expired too
	state.now = func() time.Time { return now.Add(poolStateRejectedTTL) }
	if got := state.rejectedIDs(); len(got) != 0 {
		t.Fatalf("rejected %v after the ttl, want none", got)
	}
}

func TestPoolState_aRejectedLineCarriesTheTime(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	id := uuid.New()
	state := newPoolState(dir)
	state.now = func() time.Time { return now }
	state.recordRejected(id)

	data, err := os.ReadFile(filepath.Join(dir, poolStateRejectedFile))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%s %d\n", id, now.Unix()); string(data) != want {
		t.Fatalf("rejected file = %q, want %q", data, want)
	}
	if _, ok := state.rejectedIDs()[id]; !ok {
		t.Fatal("a line just written must be read back")
	}
	state.recordServed(id)
	if served, err := os.ReadFile(filepath.Join(dir, poolStateServedFile)); err != nil || string(served) != id.String()+"\n" {
		t.Fatalf("served file = %q, %v; want the bare id", served, err)
	}
}

func TestPoolState_anUnusableDirectoryIsTolerated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// the directory would have to live below a regular file: it can never be made
	state := newPoolState(filepath.Join(blocker, "state"))
	id := uuid.New()

	state.recordRejected(id) // must not panic or fail the test
	state.recordServed(id)
	if got := state.rejectedIDs(); len(got) != 0 {
		t.Fatalf("rejected = %v, want none from an unusable directory", got)
	}
	if got := state.servedIDs(); len(got) != 0 {
		t.Fatalf("served = %v, want none from an unusable directory", got)
	}
	if !state.failedOnce() {
		t.Fatal("the failure must be recorded (and logged once), not swallowed")
	}
}

func TestPoolState_anUnreadableFileIsTolerated(t *testing.T) {
	dir := t.TempDir()
	// a directory where the file should be: reading it fails with something other
	// than "does not exist"
	if err := os.MkdirAll(filepath.Join(dir, poolStateRejectedFile), 0o700); err != nil {
		t.Fatal(err)
	}
	state := newPoolState(dir)
	if got := state.rejectedIDs(); len(got) != 0 {
		t.Fatalf("rejected = %v, want none", got)
	}
	if !state.failedOnce() {
		t.Fatal("the read failure must be recorded")
	}
}

func TestPoolPickPreferred(t *testing.T) {
	a, b, c := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb"), poolTestProject("test-acc-cccccccccc")
	candidates := []poolProject{a, b, c}
	first := func(int) int { return 0 }

	if got, ok := poolPickPreferred(candidates, nil, poolStateTestIDs(b.ID, c.ID), first); !ok || got != b {
		t.Fatalf("pick = %v, %v; want the first preferred project %v", got, ok, b)
	}
	tried := poolStateTestIDs(b.ID)
	if got, ok := poolPickPreferred(candidates, tried, poolStateTestIDs(b.ID, c.ID), first); !ok || got != c {
		t.Fatalf("pick with %v tried = %v, %v; want the other preferred project %v", b.Name, got, ok, c)
	}
	tried[c.ID] = struct{}{}
	if got, ok := poolPickPreferred(candidates, tried, poolStateTestIDs(b.ID, c.ID), first); !ok || got != a {
		t.Fatalf("pick with every preferred project tried = %v, %v; want the rest %v", got, ok, a)
	}
	// an id in preferred that is not a candidate adds nothing
	if _, ok := poolPickPreferred(nil, nil, poolStateTestIDs(a.ID), first); ok {
		t.Fatal("a preferred id that is not a candidate must not be picked")
	}
	if got, ok := poolPickPreferred(candidates, nil, nil, first); !ok || got != a {
		t.Fatalf("no preference: pick = %v, %v; want %v", got, ok, a)
	}
}

func TestPoolAcquire_prefersServedProjects(t *testing.T) {
	a, b, c := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb"), poolTestProject("test-acc-cccccccccc")
	api := newPoolFakeAPI(a, b, c)
	opts := poolTestOptions()
	opts.Preferred = poolStateTestIDs(c.ID)

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != c.ID {
		t.Fatalf("acquire = %+v, %v; want the served project %v although Intn picks the first", got, err, c)
	}
}

func TestPoolAcquire_fallsBackToTheRestWhenTheServedOnesFail(t *testing.T) {
	a, b := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(a, b)
	api.restoreErr[b.ID] = os.ErrPermission
	opts := poolTestOptions()
	opts.Preferred = poolStateTestIDs(b.ID)

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != a.ID {
		t.Fatalf("acquire = %+v, %v; want %v after the served project failed", got, err, a)
	}
	if len(api.restoreLog) != 2 || api.restoreLog[0] != b.ID {
		t.Fatalf("restore calls %v, want the served project first, then the other", api.restoreLog)
	}
}

func TestPoolAcquire_excludeWinsOverPreferred(t *testing.T) {
	a, b := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(a, b)
	opts := poolTestOptions()
	opts.Preferred = poolStateTestIDs(b.ID)

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", poolStateTestIDs(b.ID), opts)
	if err != nil || got.ID != a.ID {
		t.Fatalf("acquire = %+v, %v; want %v: a rejected project is never preferred", got, err, a)
	}
}

// The safety rule: a state file can only narrow or order the candidates. A served
// id whose project name is not a fixture name is never restored, renamed or deleted.
func TestPoolAcquire_aServedIDWithANonFixtureNameIsNeverPicked(t *testing.T) {
	realProject, wrapped := poolTestProject("Fabrikam"), poolTestProject("acctest-test-acc-abcdefghij")
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(realProject, wrapped, fixture)
	opts := poolTestOptions()
	opts.Preferred = poolStateTestIDs(realProject.ID, wrapped.ID)

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != fixture.ID {
		t.Fatalf("acquire = %+v, %v; want the fixture project", got, err)
	}
	for _, id := range append(append([]uuid.UUID{}, api.restoreLog...), api.softDeleted...) {
		if id == realProject.ID || id == wrapped.ID {
			t.Fatalf("the pool touched %v, a project that is not a fixture", id)
		}
	}

	// and with nothing else to take, it refuses instead of taking them
	only := newPoolFakeAPI(realProject, wrapped)
	if _, err := poolAcquire(context.Background(), only, "test-acc-new0123456", nil, opts); err == nil {
		t.Fatal("acquire succeeded with only non-fixture projects")
	}
	if len(only.restoreLog) != 0 {
		t.Fatalf("restore was called for %v", only.restoreLog)
	}
}

// The same rule through the wrapper, which reads the state files.
func TestPoolWrapper_aServedIDInTheFileCannotAddACandidate(t *testing.T) {
	realProject, fixture := poolTestProject("Fabrikam"), poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(realProject, fixture)
	dir := t.TempDir()
	poolStateTestWrite(t, filepath.Join(dir, poolStateServedFile), realProject.ID.String())
	wrapper := poolStateTestWrapper(t, api, dir)

	resp := poolStateTestCreate(t, wrapper)
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if len(api.restoreLog) != 1 || api.restoreLog[0] != fixture.ID {
		t.Fatalf("restore calls %v, want only the fixture project", api.restoreLog)
	}
}

func poolStateTestWrapper(t *testing.T, api poolAPI, dir string) *poolProjectResource {
	t.Helper()
	wrapper := poolTestWrapper(t, api)
	wrapper.state = newPoolState(dir)
	wrapper.bring = func(_ context.Context, req resource.CreateRequest, _ uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		return tfsdk.State{Schema: req.Plan.Schema, Raw: poolFreshState(t, "Git", "Agile")}, nil
	}
	return wrapper
}

func poolStateTestCreate(t *testing.T, wrapper *poolProjectResource) *resource.CreateResponse {
	t.Helper()
	plan := poolTestPlan(t, map[string]string{"name": "test-acc-new0123456"})
	resp := poolTestCreateResponse(plan)
	wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func TestPoolWrapper_remembersRejectedAndServedAcrossProcesses(t *testing.T) {
	broken, good, spare := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb"), poolTestProject("test-acc-cccccccccc")
	dir := filepath.Join(t.TempDir(), "state")

	// process 1: the first pick (Intn is 0) has a broken default team
	api1 := newPoolFakeAPI(broken, good, spare)
	api1.brokenTeam = map[uuid.UUID]bool{broken.ID: true}
	if resp := poolStateTestCreate(t, poolStateTestWrapper(t, api1, dir)); resp.Diagnostics.HasError() {
		t.Fatalf("process 1: %v", resp.Diagnostics)
	}
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateRejectedFile)); len(lines) != 1 || lines[0] != broken.ID.String() {
		t.Fatalf("rejected file = %v, want the broken project", lines)
	}
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateServedFile)); len(lines) != 1 || lines[0] != good.ID.String() {
		t.Fatalf("served file = %v, want the served project", lines)
	}

	// process 2: the broken project is never tried again and the served one comes
	// first, though Intn still picks the first candidate
	api2 := newPoolFakeAPI(broken, spare, good)
	api2.brokenTeam = map[uuid.UUID]bool{broken.ID: true}
	if resp := poolStateTestCreate(t, poolStateTestWrapper(t, api2, dir)); resp.Diagnostics.HasError() {
		t.Fatalf("process 2: %v", resp.Diagnostics)
	}
	if len(api2.restoreLog) != 1 || api2.restoreLog[0] != good.ID {
		t.Fatalf("process 2 restore calls %v, want only the served project", api2.restoreLog)
	}
	if len(api2.softDeleted) != 0 {
		t.Fatalf("process 2 put back %v, want nothing", api2.softDeleted)
	}
}

func TestPoolWrapper_aServedProjectLaterRejectedStopsBeingPreferred(t *testing.T) {
	flaky, other := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	dir := t.TempDir()
	poolStateTestWrite(t, filepath.Join(dir, poolStateServedFile), other.ID.String())

	api := newPoolFakeAPI(flaky, other)
	api.brokenTeam = map[uuid.UUID]bool{other.ID: true} // served before, unusable now
	if resp := poolStateTestCreate(t, poolStateTestWrapper(t, api, dir)); resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if api.restoreLog[0] != other.ID {
		t.Fatalf("restore calls %v, want the served project tried first", api.restoreLog)
	}
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateRejectedFile)); len(lines) != 1 || lines[0] != other.ID.String() {
		t.Fatalf("rejected file = %v, want the formerly served project", lines)
	}

	// the rejected file wins: the next process leaves it alone although it is still in served
	next := newPoolFakeAPI(flaky, other)
	next.brokenTeam = map[uuid.UUID]bool{other.ID: true}
	if resp := poolStateTestCreate(t, poolStateTestWrapper(t, next, dir)); resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	for _, id := range next.restoreLog {
		if id == other.ID {
			t.Fatalf("restore calls %v include the rejected project", next.restoreLog)
		}
	}
}

func TestPoolWrapper_worksWithoutAStateDirectory(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	wrapper := poolStateTestWrapper(t, api, "")
	wrapper.state = nil
	if resp := poolStateTestCreate(t, wrapper); resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if len(api.restoreLog) != 1 || api.restoreLog[0] != fixture.ID {
		t.Fatalf("restore calls %v, want the fixture project", api.restoreLog)
	}
}

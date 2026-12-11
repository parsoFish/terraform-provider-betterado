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
	if got := state.rejectedIDs(); len(got) != 0 {
		t.Fatalf("rejected = %v, want none", got)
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
	if got := state.rejectedIDs(); len(got) != 0 {
		t.Fatalf("rejected = %v, want none from an unusable directory", got)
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

func TestPoolWrapper_remembersRejectedAcrossProcesses(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")

	// process 1: the first pick (Intn is 0) has a broken default team
	api1 := newPoolFakeAPI()
	ids1 := poolStandingTestRange(api1, 2)
	api1.brokenTeam = map[uuid.UUID]bool{ids1[0]: true}
	if resp := poolStateTestCreate(t, poolStateTestWrapper(t, api1, dir)); resp.Diagnostics.HasError() {
		t.Fatalf("process 1: %v", resp.Diagnostics)
	}
	if lines := poolStateTestRead(t, filepath.Join(dir, poolStateRejectedFile)); len(lines) != 1 || lines[0] != ids1[0].String() {
		t.Fatalf("rejected file = %v, want the broken project", lines)
	}

	// process 2 knows the broken project only from the file: it is never claimed again,
	// though Intn still picks the first free project
	api2 := newPoolFakeAPI()
	ids2 := poolStandingTestRange(api2, 2)
	rejected := poolStateTestWrapper(t, api2, dir)
	rejected.state.recordRejected(ids2[0])
	api2.brokenTeam = map[uuid.UUID]bool{ids2[0]: true}
	if resp := poolStateTestCreate(t, rejected); resp.Diagnostics.HasError() {
		t.Fatalf("process 2: %v", resp.Diagnostics)
	}
	if api2.nameOf(ids2[0]) != poolStandingName(1) || api2.nameOf(ids2[1]) != "test-acc-new0123456" {
		t.Fatalf("process 2: projects are %q and %q, want the rejected one untouched and the other leased", api2.nameOf(ids2[0]), api2.nameOf(ids2[1]))
	}
}

func TestPoolWrapper_worksWithoutAStateDirectory(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	wrapper := poolStateTestWrapper(t, api, "")
	wrapper.state = nil
	if resp := poolStateTestCreate(t, wrapper); resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if api.nameOf(ids[0]) != "test-acc-new0123456" {
		t.Fatalf("the standing project is %q, want it leased", api.nameOf(ids[0]))
	}
}

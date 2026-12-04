package testutils

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func poolConcurrentFixtures(n int) []poolProject {
	out := make([]poolProject, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, poolTestProject(fmt.Sprintf("test-acc-%010d", i)))
	}
	return out
}

// poolConcurrentConfig is a probe config whose name generator and logger are safe to
// call from several goroutines.
func poolConcurrentConfig(logf func(string, ...any)) poolProbeConfig {
	cfg := poolProbeTestConfig(logf)
	var n atomic.Int64
	cfg.NewName = func() string { return fmt.Sprintf("test-acc-probe-new%07d", n.Add(1)) }
	var mu sync.Mutex
	inner := logf
	cfg.Logf = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		inner(format, args...)
	}
	return cfg
}

// poolSpanAPI measures how many trials are inside the restore span (from the restore
// call until the project reports its default team) and inside the whole trial (from the
// restore call until the soft-delete) at the same moment.
type poolSpanAPI struct {
	*poolFakeAPI
	mu                     sync.Mutex
	restoring, whole       map[uuid.UUID]struct{}
	maxRestoring, maxWhole int
	restoreDelay, getDelay time.Duration
}

func newPoolSpanAPI(f *poolFakeAPI) *poolSpanAPI {
	return &poolSpanAPI{
		poolFakeAPI: f, restoring: map[uuid.UUID]struct{}{}, whole: map[uuid.UUID]struct{}{},
		restoreDelay: 3 * time.Millisecond, getDelay: time.Millisecond,
	}
}

func (a *poolSpanAPI) RestoreOnly(ctx context.Context, id uuid.UUID) error {
	a.mu.Lock()
	a.restoring[id], a.whole[id] = struct{}{}, struct{}{}
	a.maxRestoring = max(a.maxRestoring, len(a.restoring))
	a.maxWhole = max(a.maxWhole, len(a.whole))
	a.mu.Unlock()
	time.Sleep(a.restoreDelay)
	return a.poolFakeAPI.RestoreOnly(ctx, id)
}

func (a *poolSpanAPI) Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error) {
	time.Sleep(a.getDelay)
	info, err := a.poolFakeAPI.Get(ctx, id)
	if err == nil && info != nil && info.DefaultTeamID != "" {
		a.mu.Lock()
		delete(a.restoring, id)
		a.mu.Unlock()
	}
	return info, err
}

func (a *poolSpanAPI) SoftDelete(ctx context.Context, id uuid.UUID) error {
	err := a.poolFakeAPI.SoftDelete(ctx, id)
	a.mu.Lock()
	delete(a.restoring, id)
	delete(a.whole, id)
	a.mu.Unlock()
	return err
}

func poolConcurrentRun(t *testing.T, api poolAPI, conditions []string, workers, trials int) ([]PoolProbeConcurrentSummary, []string) {
	t.Helper()
	var lines []string
	cfg := poolConcurrentConfig(func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	summary, err := poolProbeConcurrentRun(context.Background(), api, cfg, conditions, workers, trials, time.Minute)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	return summary, lines
}

func TestPoolProbeConcurrent_conditionBSerialisesTheRestoreSpanOnly(t *testing.T) {
	api := newPoolSpanAPI(newPoolFakeAPI(poolConcurrentFixtures(12)...))
	summary, _ := poolConcurrentRun(t, api, []string{poolProbeCondRestore}, 4, 3)
	if api.maxRestoring != 1 {
		t.Errorf("trials in the restore span at once = %d, want 1 (mutex from the restore call to the default team)", api.maxRestoring)
	}
	if api.maxWhole < 2 {
		t.Errorf("trials in flight at once = %d, want the rename and soft-delete to overlap (the mutex is released before the rename)", api.maxWhole)
	}
	if summary[0].Trials != 12 || summary[0].Reported != 12 || summary[0].RenameOK != 12 {
		t.Errorf("row = %+v, want 12 trials all reported and renamed", summary[0])
	}
}

func TestPoolProbeConcurrent_conditionCSerialisesTheWholeTrial(t *testing.T) {
	api := newPoolSpanAPI(newPoolFakeAPI(poolConcurrentFixtures(8)...))
	api.restoreDelay = 150 * time.Millisecond // long enough for a wait to show in the log's tenths of a second
	summary, lines := poolConcurrentRun(t, api, []string{poolProbeCondWhole}, 4, 2)
	if api.maxWhole != 1 {
		t.Errorf("trials in flight at once = %d, want 1 (the soft-delete is inside the mutex)", api.maxWhole)
	}
	if summary[0].Trials != 8 {
		t.Errorf("row = %+v, want 8 trials", summary[0])
	}
	waited := false
	for _, line := range lines {
		if strings.HasPrefix(line, "probe trial") && strings.Contains(line, "condition=c") && !strings.Contains(line, "lock_wait=0.0s") {
			waited = true
		}
	}
	if !waited {
		t.Error("no trial of condition c recorded a wait for the mutex")
	}
}

func TestPoolProbeConcurrent_conditionAHasNoMutex(t *testing.T) {
	api := newPoolSpanAPI(newPoolFakeAPI(poolConcurrentFixtures(8)...))
	api.restoreDelay = 20 * time.Millisecond
	_, lines := poolConcurrentRun(t, api, []string{poolProbeCondNone}, 4, 2)
	if api.maxWhole < 2 {
		t.Errorf("trials in flight at once = %d, want them to overlap with no coordination", api.maxWhole)
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "probe trial") && !strings.Contains(line, "lock_wait=0.0s") {
			t.Errorf("a trial without a mutex waited for it: %s", line)
		}
	}
}

func TestPoolProbeConcurrent_everyRestoredProjectIsSoftDeletedAgainAndNoOtherProjectIsTouched(t *testing.T) {
	fixtures := poolConcurrentFixtures(9)
	others := []poolProject{poolTestProject("Fabrikam"), poolTestProject("Contoso Web"), poolTestProject("AdventureWorks")}
	api := newPoolFakeAPI(append(append([]poolProject{}, fixtures...), others...)...)
	// failures of every kind: a restore that fails, a default team that never shows, a team that cannot be renamed
	api.restoreErr[fixtures[0].ID] = errors.New("restore refused")
	api.hideDefaultFor[fixtures[1].ID] = true
	api.brokenTeam = map[uuid.UUID]bool{fixtures[2].ID: true}
	api.projectRenameErr[fixtures[3].ID] = errors.New("rename refused")

	summary, lines := poolConcurrentRun(t, api, poolProbeConditions, 3, 3)

	if len(api.live) != 0 {
		t.Fatalf("projects left live: %v", api.live)
	}
	for _, id := range api.restoreLog {
		for _, other := range others {
			if id == other.ID {
				t.Fatalf("restored %s, a project that is not a fixture", other.Name)
			}
		}
	}
	for _, line := range lines {
		for _, other := range others {
			if strings.Contains(line, other.Name) {
				t.Errorf("a real project appears in the log: %s", line)
			}
		}
	}
	total := 0
	for _, row := range summary {
		total += row.Trials
	}
	if total != 9 {
		t.Errorf("trials = %d, want 9: one per fixture, the run stops when none is left", total)
	}
}

func TestPoolProbeConcurrent_aBrokenTrialReleasesTheMutex(t *testing.T) {
	fixtures := poolConcurrentFixtures(2)
	api := newPoolFakeAPI(fixtures...)
	api.restoreErr[fixtures[0].ID] = errors.New("restore refused")
	cfg := poolConcurrentConfig(t.Logf)
	for _, condition := range []string{poolProbeCondRestore, poolProbeCondWhole} {
		lock := newPoolLock("")
		out := poolProbeConcurrentTrial(context.Background(), api, cfg, lock, condition, 1, fixtures[0])
		if !strings.Contains(out.SetupErr, "restore refused") {
			t.Errorf("condition %s setup error = %q, want the restore error", condition, out.SetupErr)
		}
		if len(lock.sem) != 0 {
			t.Errorf("condition %s: the mutex is still held after a failed trial", condition)
		}
	}
}

func TestPoolProbeConcurrent_waitingForTheMutexRespectsTheContext(t *testing.T) {
	fixture := poolConcurrentFixtures(1)[0]
	api := newPoolFakeAPI(fixture)
	cfg := poolConcurrentConfig(t.Logf)
	lock := newPoolLock("")
	release, err := lock.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	out := poolProbeConcurrentTrial(ctx, api, cfg, lock, poolProbeCondWhole, 1, fixture)

	if !strings.Contains(out.SetupErr, "pool lock") {
		t.Errorf("setup error = %q, want the wait for the lock reported", out.SetupErr)
	}
	if api.callLog() != "" {
		t.Errorf("calls = %q, want nothing restored by a trial that never got the mutex", api.callLog())
	}
}

func TestPoolProbeConcurrent_refusesAProjectThatIsNotAFixture(t *testing.T) {
	for _, name := range []string{"Fabrikam", "Contoso Web", "AdventureWorks", "acctest-test-acc-abcdefghij"} {
		project := poolTestProject(name)
		api := newPoolFakeAPI(project)
		out := poolProbeConcurrentTrial(context.Background(), api, poolConcurrentConfig(t.Logf), newPoolLock(""), poolProbeCondNone, 1, project)
		if out.SetupErr == "" || api.callLog() != "" {
			t.Errorf("%s: outcome %+v, calls %q; want a refusal and no call at all", name, out, api.callLog())
		}
	}
}

func TestPoolProbeConcurrent_needsFixturesAndStopsAtTheBudget(t *testing.T) {
	cfg := poolConcurrentConfig(t.Logf)
	if _, err := poolProbeConcurrentRun(context.Background(), newPoolFakeAPI(poolTestProject("Fabrikam")), cfg, poolProbeConditions, 1, 1, time.Minute); err == nil {
		t.Fatal("a run with no fixture-named deleted project must fail")
	}
	api := newPoolFakeAPI(poolConcurrentFixtures(4)...)
	summary, err := poolProbeConcurrentRun(context.Background(), api, cfg, poolProbeConditions, 2, 2, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range summary {
		if row.Trials != 0 {
			t.Errorf("row %+v ran trials after the budget", row)
		}
	}
	if len(api.restoreLog) != 0 {
		t.Errorf("restores %v after the budget", api.restoreLog)
	}
}

func TestPoolProbeConcurrent_everyFixtureIsUsedOnce(t *testing.T) {
	api := newPoolFakeAPI(poolConcurrentFixtures(12)...)
	poolConcurrentRun(t, api, poolProbeConditions, 2, 2)
	seen := map[uuid.UUID]int{}
	for _, id := range api.restoreLog {
		seen[id]++
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("fixture %s restored %d times, want once across all conditions", id, n)
		}
	}
	if len(seen) != 12 {
		t.Errorf("restored %d fixtures, want 12", len(seen))
	}
}

func TestPoolProbeConcurrentSummarise(t *testing.T) {
	s := func(sec float64) time.Duration { return time.Duration(sec * float64(time.Second)) }
	outcomes := []poolConcurrentOutcome{
		{DefaultAfter: s(2), RenameOK: true},
		{DefaultAfter: s(20), RenameOK: true},
		{DefaultAfter: s(45)},
		{DefaultAfter: s(6), RenameOK: true},
		{DefaultAfter: -1},
	}
	row := poolProbeConcurrentSummarise("a", outcomes)
	want := PoolProbeConcurrentSummary{Condition: "a", Trials: 5, Reported: 4, Quick: 3, RenameOK: 3, Median: s(13), Max: s(45)}
	if row != want {
		t.Fatalf("row = %+v, want %+v", row, want)
	}
	odd := poolProbeConcurrentSummarise("b", outcomes[:3])
	if odd.Median != s(20) || odd.Max != s(45) {
		t.Errorf("odd row = %+v, want median 20s and max 45s", odd)
	}
	none := poolProbeConcurrentSummarise("c", []poolConcurrentOutcome{{DefaultAfter: -1}})
	if none.Median != -1 || none.Max != -1 || none.Reported != 0 {
		t.Errorf("row with no report = %+v, want median and max n/a", none)
	}
	if poolProbeSeconds(none.Median) != "n/a" || poolProbeSeconds(s(13)) != "13.0" {
		t.Errorf("seconds = %q, %q", poolProbeSeconds(none.Median), poolProbeSeconds(s(13)))
	}
}

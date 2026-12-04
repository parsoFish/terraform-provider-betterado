package testutils

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// poolProbeFake is a poolFakeAPI that also serves the probe's calls and logs every
// mutating call in order.
type poolProbeFake struct {
	*poolFakeAPI
	logMu          sync.Mutex
	calls          []string
	projectRenames map[uuid.UUID]error
}

func newPoolProbeFake(deleted ...poolProject) *poolProbeFake {
	return &poolProbeFake{poolFakeAPI: newPoolFakeAPI(deleted...), projectRenames: map[uuid.UUID]error{}}
}

func (f *poolProbeFake) record(call string) {
	f.logMu.Lock()
	defer f.logMu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *poolProbeFake) callLog() string {
	f.logMu.Lock()
	defer f.logMu.Unlock()
	return strings.Join(f.calls, ",")
}

func (f *poolProbeFake) deletedName(id uuid.UUID) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.deleted {
		if p.ID == id {
			return p.Name
		}
	}
	return "unknown"
}

func (f *poolProbeFake) Restore(ctx context.Context, id uuid.UUID, name string) error {
	f.record("restore-named")
	return f.poolFakeAPI.Restore(ctx, id, name)
}

func (f *poolProbeFake) RestoreOnly(ctx context.Context, id uuid.UUID) error {
	f.record("restore-only")
	return f.poolFakeAPI.Restore(ctx, id, f.deletedName(id))
}

func (f *poolProbeFake) RenameProject(_ context.Context, id uuid.UUID, name string) error {
	f.record("rename-project")
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.projectRenames[id]; err != nil {
		return err
	}
	if info, ok := f.live[id]; ok {
		info.Name = name
	}
	return nil
}

func (f *poolProbeFake) RenameTeam(ctx context.Context, id uuid.UUID, teamID, name string) error {
	f.record("rename-team")
	return f.poolFakeAPI.RenameTeam(ctx, id, teamID, name)
}

func (f *poolProbeFake) SoftDelete(ctx context.Context, id uuid.UUID) error {
	f.record("soft-delete")
	return f.poolFakeAPI.SoftDelete(ctx, id)
}

func poolProbeTestConfig(logf func(string, ...any)) poolProbeConfig {
	n := 0
	return poolProbeConfig{
		Opts:        poolTestOptions(),
		DefaultWait: 40 * time.Millisecond,
		NewName:     func() string { n++; return fmt.Sprintf("test-acc-probe-new%07d", n) },
		Now:         time.Now,
		Logf:        logf,
	}
}

func TestPoolProbeTrial_strategiesOrderTheirCalls(t *testing.T) {
	cases := []struct {
		strategy string
		calls    string
	}{
		{poolProbeStrategyA, "restore-named,rename-team,soft-delete"},
		{poolProbeStrategyB, "restore-only,rename-project,rename-team,soft-delete"},
		{poolProbeStrategyC, "restore-only,rename-team,rename-project,soft-delete"},
	}
	for _, c := range cases {
		fixture := poolTestProject("test-acc-aaaaaaaaaa")
		fixture.LastUpdate = time.Now().Add(-2 * time.Hour)
		api := newPoolProbeFake(fixture)

		out := poolProbeTrial(context.Background(), api, poolProbeTestConfig(t.Logf), c.strategy, fixture)

		if got := api.callLog(); got != c.calls {
			t.Errorf("strategy %s calls = %s, want %s", c.strategy, got, c.calls)
		}
		if !out.RenameOK || out.RenameErr != "" || out.SetupErr != "" || out.ReleaseErr != "" {
			t.Errorf("strategy %s outcome = %+v, want a clean success", c.strategy, out)
		}
		if out.Since < time.Hour || out.DefaultAfter < 0 || !out.OldTeamListed {
			t.Errorf("strategy %s outcome = %+v, want the time since deletion, the default team and the old team recorded", c.strategy, out)
		}
		if len(api.live) != 0 {
			t.Errorf("strategy %s left a project live: %v", c.strategy, api.live)
		}
	}
}

func TestPoolProbeTrial_recordsTheExactErrorAndStillSoftDeletes(t *testing.T) {
	for _, strategy := range []string{poolProbeStrategyA, poolProbeStrategyB, poolProbeStrategyC} {
		fixture := poolTestProject("test-acc-aaaaaaaaaa")
		api := newPoolProbeFake(fixture)
		api.brokenTeam = map[uuid.UUID]bool{fixture.ID: true}

		out := poolProbeTrial(context.Background(), api, poolProbeTestConfig(t.Logf), strategy, fixture)

		if out.RenameOK {
			t.Errorf("strategy %s reported a rename that cannot happen", strategy)
		}
		if !strings.Contains(out.RenameErr, "the team does not exist") {
			t.Errorf("strategy %s error = %q, want the service's text", strategy, out.RenameErr)
		}
		if !strings.HasSuffix(api.callLog(), "soft-delete") || len(api.live) != 0 {
			t.Errorf("strategy %s: calls %s, live %v; want the project soft-deleted", strategy, api.callLog(), api.live)
		}
	}
}

func TestPoolProbeTrial_recordsAProjectRenameFailureAndAMissingDefaultTeam(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolProbeFake(fixture)
	api.hideDefault = true
	api.projectRenames[fixture.ID] = errors.New("rename refused")

	out := poolProbeTrial(context.Background(), api, poolProbeTestConfig(t.Logf), poolProbeStrategyB, fixture)

	if out.DefaultAfter >= 0 {
		t.Errorf("default team reported after %s although Get never reported it", out.DefaultAfter)
	}
	if !strings.Contains(out.SetupErr, "rename refused") {
		t.Errorf("setup error = %q, want the project rename error", out.SetupErr)
	}
	if len(api.live) != 0 {
		t.Errorf("project still live: %v", api.live)
	}
}

func TestPoolProbeTrial_aRestoreThatFailsLeavesNothingToRelease(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolProbeFake(fixture)
	api.restoreErr[fixture.ID] = errors.New("restore refused")

	out := poolProbeTrial(context.Background(), api, poolProbeTestConfig(t.Logf), poolProbeStrategyA, fixture)

	if !strings.Contains(out.SetupErr, "restore refused") {
		t.Errorf("setup error = %q, want the restore error", out.SetupErr)
	}
	if len(api.softDeleted) != 0 {
		t.Errorf("soft-deleted %v although the project was never restored", api.softDeleted)
	}
}

// The safety rule: the probe never restores, renames or deletes a project whose name
// is not a fixture name, whatever it is handed.
func TestPoolProbeTrial_refusesAProjectThatIsNotAFixture(t *testing.T) {
	for _, name := range []string{"Ohana", "DPLife", "PublicProjects", "betterado-standing-demo", "acctest-test-acc-abcdefghij"} {
		project := poolTestProject(name)
		api := newPoolProbeFake(project)
		out := poolProbeTrial(context.Background(), api, poolProbeTestConfig(t.Logf), poolProbeStrategyA, project)
		if out.SetupErr == "" || api.callLog() != "" {
			t.Errorf("%s: outcome %+v, calls %q; want a refusal and no call at all", name, out, api.callLog())
		}
	}
}

func TestPoolProbeRun_interleavesStrategiesAndCountsSuccesses(t *testing.T) {
	var deleted []poolProject
	for i := 0; i < 6; i++ {
		deleted = append(deleted, poolTestProject(fmt.Sprintf("test-acc-fixture%03d", i)[:19]))
	}
	deleted = append(deleted, poolTestProject("Ohana"), poolTestProject("DPLife"), poolTestProject("PublicProjects"))
	api := newPoolProbeFake(deleted...)
	api.brokenTeam = map[uuid.UUID]bool{}
	cfg := poolProbeTestConfig(func(string, ...any) {})
	var order []string
	cfg.Logf = func(format string, args ...any) { order = append(order, fmt.Sprintf(format, args...)) }

	summary, err := poolProbeRun(context.Background(), api, cfg, 2, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary) != 3 {
		t.Fatalf("summary = %+v, want one row per strategy", summary)
	}
	for i, strategy := range []string{poolProbeStrategyA, poolProbeStrategyB, poolProbeStrategyC} {
		if summary[i].Strategy != strategy || summary[i].Trials != 2 || summary[i].RenameOK != 2 {
			t.Errorf("row %d = %+v, want %s with 2 trials and 2 successes", i, summary[i], strategy)
		}
	}
	var strategies []string
	for _, line := range order {
		if strings.HasPrefix(line, "probe trial") {
			strategies = append(strategies, strings.Fields(line)[3])
		}
	}
	if got := strings.Join(strategies, " "); got != "strategy=A strategy=B strategy=C strategy=A strategy=B strategy=C" {
		t.Errorf("trial order = %s, want interleaved", got)
	}
	for _, line := range order {
		if strings.Contains(line, "Ohana") || strings.Contains(line, "DPLife") {
			t.Errorf("a real project appears in the log: %s", line)
		}
	}
	for _, id := range api.restoreLog {
		for _, p := range deleted[6:] {
			if id == p.ID {
				t.Fatalf("restored %v, a project that is not a fixture", p.Name)
			}
		}
	}
	if len(api.live) != 0 {
		t.Fatalf("projects left live: %v", api.live)
	}
}

func TestPoolProbeRun_stopsStartingTrialsAfterTheBudget(t *testing.T) {
	api := newPoolProbeFake(poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb"))
	summary, err := poolProbeRun(context.Background(), api, poolProbeTestConfig(t.Logf), 4, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, row := range summary {
		total += row.Trials
	}
	if total != 0 || len(api.restoreLog) != 0 {
		t.Fatalf("ran %d trials (restores %v) after the budget", total, api.restoreLog)
	}
}

func TestPoolProbeRun_needsFixtures(t *testing.T) {
	api := newPoolProbeFake(poolTestProject("Ohana"))
	if _, err := poolProbeRun(context.Background(), api, poolProbeTestConfig(t.Logf), 1, time.Minute); err == nil {
		t.Fatal("a run with no fixture-named deleted project must fail")
	}
}

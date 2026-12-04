package testutils

// The concurrent mode of the project pool probe: several workers run the pool's
// two-step restore at the same time, under three coordination conditions, to find which
// operations must not overlap. Same safety as the probe in project_pool_probe.go: only a
// soft-deleted project whose name matches poolFixtureNameRE is ever restored, renamed or
// deleted, and every project a trial restored is soft-deleted again before the trial
// ends, also on failure.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ProjectPoolProbeModeEnvVar selects the probe mode; poolProbeModeConcurrent is the
// concurrent one, anything else (or unset) the sequential probe.
const (
	ProjectPoolProbeModeEnvVar     = "AZDO_TEST_PROJECT_POOL_PROBE_MODE"
	ProjectPoolProbeModeConcurrent = "concurrent"
)

// The coordination conditions.
const (
	// poolProbeCondNone is today's behaviour: nothing is serialised.
	poolProbeCondNone = "a"
	// poolProbeCondRestore holds a mutex from the restore call until the default team
	// is reported (or given up), and releases it before the project rename.
	poolProbeCondRestore = "b"
	// poolProbeCondWhole holds a mutex over the whole trial: restore, default-team
	// wait, project rename, team rename and the final soft-delete.
	poolProbeCondWhole = "c"

	poolProbeConcurrentWorkers = 4
	poolProbeConcurrentTrials  = 4
	// poolProbeQuickReport is the wait the pool allowed for the default team.
	poolProbeQuickReport = 20 * time.Second
)

var poolProbeConditions = []string{poolProbeCondNone, poolProbeCondRestore, poolProbeCondWhole}

// PoolProbeConcurrentSummary is one row of the table at the end of a concurrent probe.
type PoolProbeConcurrentSummary struct {
	Condition string
	Trials    int
	Reported  int
	Quick     int
	RenameOK  int
	// Median and Max are the seconds to report the default team over the trials that
	// did; -1 when none did.
	Median time.Duration
	Max    time.Duration
}

// poolConcurrentOutcome is what one concurrent trial observed.
type poolConcurrentOutcome struct {
	Condition string
	Worker    int
	ID        uuid.UUID
	// WellFormedAfter is the time from the restore call until the project was wellFormed
	// under its old name; -1 when it was not.
	WellFormedAfter time.Duration
	// DefaultAfter is the time from wellFormed until Get reported a default team; -1 when
	// it did not within the wait.
	DefaultAfter     time.Duration
	RenameOK         bool
	RenameAfter      time.Duration
	RenameErr        string
	LockWait         time.Duration
	Total            time.Duration
	ProjectRenameErr string
	SetupErr         string
	ReleaseErr       string
}

// poolProbePicker hands out each fixture at most once across all workers and conditions.
type poolProbePicker struct {
	mu         sync.Mutex
	candidates []poolProject
	tried      map[uuid.UUID]struct{}
	intn       func(int) int
}

func (p *poolProbePicker) next() (poolProject, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pick, ok := poolPick(p.candidates, p.tried, p.intn)
	if ok {
		p.tried[pick.ID] = struct{}{}
	}
	return pick, ok
}

// RunProjectPoolConcurrentProbe runs poolProbeConcurrentWorkers workers of
// poolProbeConcurrentTrials trials each, once per condition, against the live
// organisation (credentials from the environment), and logs every trial and a table
// through logf. No new trial starts after budget.
func RunProjectPoolConcurrentProbe(ctx context.Context, logf func(format string, args ...any), budget time.Duration) ([]PoolProbeConcurrentSummary, error) {
	c, err := GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("project pool probe: building the client: %w", err)
	}
	opts := defaultPoolOptions()
	opts.TeamWait = poolProbeTeamWait
	cfg := poolProbeConfig{Opts: opts, DefaultWait: poolProbeDefaultWait, NewName: GenerateResourceName, Now: time.Now, Logf: logf}
	return poolProbeConcurrentRun(ctx, &sdkPoolAPI{client: c}, cfg, poolProbeConditions, poolProbeConcurrentWorkers, poolProbeConcurrentTrials, budget)
}

func poolProbeConcurrentRun(ctx context.Context, api poolAPI, cfg poolProbeConfig, conditions []string, workers, trials int, budget time.Duration) ([]PoolProbeConcurrentSummary, error) {
	deleted, err := api.ListDeleted(ctx)
	if err != nil {
		return nil, fmt.Errorf("project pool probe: listing deleted projects: %w", err)
	}
	candidates := poolCandidates(deleted, nil)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("project pool probe: no soft-deleted project matches the fixture pattern (%d deleted in total)", len(deleted))
	}
	picker := &poolProbePicker{candidates: candidates, tried: map[uuid.UUID]struct{}{}, intn: cfg.Opts.Intn}
	deadline := cfg.Now().Add(budget)

	var summary []PoolProbeConcurrentSummary
	var releaseErrs []error
	for _, condition := range conditions {
		if err := ctx.Err(); err != nil {
			return summary, errors.Join(append(releaseErrs, fmt.Errorf("project pool probe: %w", err))...)
		}
		outcomes := poolProbeConcurrentCondition(ctx, api, cfg, condition, picker, workers, trials, deadline)
		for _, o := range outcomes {
			if o.ReleaseErr != "" {
				releaseErrs = append(releaseErrs, fmt.Errorf("project %s was restored and could not be soft-deleted again: %s", o.ID, o.ReleaseErr))
			}
		}
		summary = append(summary, poolProbeConcurrentSummarise(condition, outcomes))
	}
	cfg.Logf("probe table: condition trials default_team_reported reported_within_%.0fs team_renames_ok median_s_to_report max_s_to_report", poolProbeQuickReport.Seconds())
	for _, row := range summary {
		cfg.Logf("probe table: %s %d %d %d %d %s %s", row.Condition, row.Trials, row.Reported, row.Quick, row.RenameOK,
			poolProbeSeconds(row.Median), poolProbeSeconds(row.Max))
	}
	return summary, errors.Join(releaseErrs...)
}

func poolProbeSeconds(d time.Duration) string {
	if d < 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1f", d.Seconds())
}

// poolProbeConcurrentCondition runs workers x trials trials of one condition at the same time.
func poolProbeConcurrentCondition(ctx context.Context, api poolAPI, cfg poolProbeConfig, condition string, picker *poolProbePicker, workers, trials int, deadline time.Time) []poolConcurrentOutcome {
	lock := newPoolLock("")
	var mu sync.Mutex
	var outcomes []poolConcurrentOutcome
	var wg sync.WaitGroup
	for w := 1; w <= workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < trials; i++ {
				if ctx.Err() != nil {
					return
				}
				if !cfg.Now().Before(deadline) {
					cfg.Logf("probe condition %s worker %d stopped after %d of %d trials: the time budget is spent", condition, worker, i, trials)
					return
				}
				pick, ok := picker.next()
				if !ok {
					cfg.Logf("probe condition %s worker %d stopped after %d of %d trials: no fixture left to try", condition, worker, i, trials)
					return
				}
				out := poolProbeConcurrentTrial(ctx, api, cfg, lock, condition, worker, pick)
				cfg.Logf("probe trial %s", poolProbeConcurrentDescribe(out))
				mu.Lock()
				outcomes = append(outcomes, out)
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()
	return outcomes
}

// poolProbeConcurrentSummarise builds the table row of one condition.
func poolProbeConcurrentSummarise(condition string, outcomes []poolConcurrentOutcome) PoolProbeConcurrentSummary {
	row := PoolProbeConcurrentSummary{Condition: condition, Trials: len(outcomes), Median: -1, Max: -1}
	var reported []time.Duration
	for _, o := range outcomes {
		if o.RenameOK {
			row.RenameOK++
		}
		if o.DefaultAfter < 0 {
			continue
		}
		row.Reported++
		if o.DefaultAfter <= poolProbeQuickReport {
			row.Quick++
		}
		reported = append(reported, o.DefaultAfter)
	}
	if len(reported) == 0 {
		return row
	}
	sort.Slice(reported, func(i, j int) bool { return reported[i] < reported[j] })
	row.Max = reported[len(reported)-1]
	mid := len(reported) / 2
	if len(reported)%2 == 1 {
		row.Median = reported[mid]
	} else {
		row.Median = (reported[mid-1] + reported[mid]) / 2
	}
	return row
}

// poolProbeConcurrentDescribe renders an outcome as one log line.
func poolProbeConcurrentDescribe(o poolConcurrentOutcome) string {
	wellFormed := "no"
	if o.WellFormedAfter >= 0 {
		wellFormed = fmt.Sprintf("%.1fs", o.WellFormedAfter.Seconds())
	}
	reported := "no"
	if o.DefaultAfter >= 0 {
		reported = fmt.Sprintf("yes@%.1fs", o.DefaultAfter.Seconds())
	}
	rename := fmt.Sprintf("OK@%.1fs", o.RenameAfter.Seconds())
	if !o.RenameOK {
		rename = fmt.Sprintf("FAIL err=%q", o.RenameErr)
	}
	line := fmt.Sprintf("condition=%s worker=%d id=%s wellformed_after=%s default_team_reported=%s team_rename=%s lock_wait=%.1fs total=%.1fs",
		o.Condition, o.Worker, o.ID, wellFormed, reported, rename, o.LockWait.Seconds(), o.Total.Seconds())
	for _, extra := range []struct{ key, value string }{
		{"project_rename_err", o.ProjectRenameErr}, {"setup_err", o.SetupErr}, {"release_err", o.ReleaseErr},
	} {
		if extra.value != "" {
			line += fmt.Sprintf(" %s=%q", extra.key, extra.value)
		}
	}
	return line
}

// poolProbeConcurrentTrial runs the pool's two-step restore for pick under condition and
// soft-deletes the project again. It never returns an error: what went wrong is in the
// outcome.
func poolProbeConcurrentTrial(ctx context.Context, api poolAPI, cfg poolProbeConfig, lock *poolLock, condition string, worker int, pick poolProject) (out poolConcurrentOutcome) {
	start := cfg.Now()
	out = poolConcurrentOutcome{Condition: condition, Worker: worker, ID: pick.ID, WellFormedAfter: -1, DefaultAfter: -1}
	// The safety rule, enforced here again whatever the caller passes in.
	if !isPoolFixtureName(pick.Name) {
		out.SetupErr = fmt.Sprintf("refused: %q is not a fixture name", pick.Name)
		return out
	}

	unlock := func() {}
	if condition != poolProbeCondNone {
		release, err := lock.Acquire(ctx)
		out.LockWait = cfg.Now().Sub(start)
		if err != nil {
			out.SetupErr = err.Error()
			out.Total = cfg.Now().Sub(start)
			return out
		}
		unlock = release
	}

	restored := false
	defer func() {
		// The soft-delete happens before the unlock, so condition c covers it.
		if err := poolProbeRelease(api, pick.ID, restored, cfg.Opts); err != nil {
			out.ReleaseErr = err.Error()
		}
		unlock()
		out.Total = cfg.Now().Sub(start)
	}()

	newName := cfg.NewName()
	var err error
	restoreAt := cfg.Now()
	restored, err = poolProbeRestore(ctx, api, pick.ID, func() error { return api.RestoreOnly(ctx, pick.ID) })
	if err == nil {
		_, err = poolWaitWellFormed(ctx, api, pick.ID, pick.Name, cfg.Opts)
		if err == nil {
			out.WellFormedAfter = cfg.Now().Sub(restoreAt)
		}
	}
	if err == nil {
		var probe poolProbeOutcome
		probe.DefaultAfter = -1
		err = poolProbeWaitDefaultTeam(ctx, api, cfg, &probe, pick.ID)
		out.DefaultAfter = probe.DefaultAfter
	}
	if condition == poolProbeCondRestore {
		unlock()
	}
	if err == nil {
		err = poolProbeRenameProject(ctx, api, cfg, pick.ID, pick.Name, newName)
		if err != nil {
			out.ProjectRenameErr = err.Error()
		}
	}
	if err == nil {
		// A default team not reported while waiting stays "no" in the outcome even if the
		// team rename sees one later: the pool would have given the project up by then.
		probe := poolProbeOutcome{DefaultAfter: out.DefaultAfter}
		poolProbeRenameTeam(ctx, api, cfg, &probe, pick, newName, cfg.Now())
		out.RenameOK, out.RenameAfter, out.RenameErr = probe.RenameOK, probe.RenameAfter, probe.RenameErr
	} else if out.ProjectRenameErr == "" {
		out.SetupErr = err.Error()
	}
	return out
}

package testutils

// A diagnostic for the project pool: why can the default team of some restored
// fixtures not be renamed, and does another restore sequence avoid it? Test-only and
// opt-in (ProjectPoolProbeEnvVar); the acceptance test TestAccProjectPoolProbe runs it.
//
// Each trial takes one soft-deleted fixture, restores it by one strategy, tries to
// rename the default team to "<new name> Team", records what happened and
// soft-deletes the project again. Only a project whose name matches
// poolFixtureNameRE is ever restored, renamed or deleted, and every project a trial
// restored is soft-deleted before the trial ends, also on failure.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ProjectPoolProbeEnvVar enables TestAccProjectPoolProbe when set to a non-empty value.
const ProjectPoolProbeEnvVar = "AZDO_TEST_PROJECT_POOL_PROBE"

// The strategies: how a fixture is restored before its default team is renamed.
const (
	// poolProbeStrategyA is the pool's own: one PATCH, wellFormed and the new name.
	poolProbeStrategyA = "A"
	// poolProbeStrategyB restores first, renames the project once it is wellFormed and
	// shows a default team, then renames the team.
	poolProbeStrategyB = "B"
	// poolProbeStrategyC restores, renames the team while the project still has its
	// old name, then renames the project.
	poolProbeStrategyC = "C"

	poolProbeTeamWait    = 30 * time.Second
	poolProbeDefaultWait = 60 * time.Second
)

// poolProbeStrategies is the order the trials interleave them in.
var poolProbeStrategies = []string{poolProbeStrategyA, poolProbeStrategyB, poolProbeStrategyC}

// poolProbeConfig bounds and observes a probe; the tests shrink the waits.
type poolProbeConfig struct {
	Opts poolOptions
	// DefaultWait bounds the wait for the project to report a default team (B, C).
	DefaultWait time.Duration
	// NewName returns a fresh fixture name.
	NewName func() string
	Now     func() time.Time
	Logf    func(format string, args ...any)
}

// PoolProbeSummary is one row of the table at the end of a probe.
type PoolProbeSummary struct {
	Strategy string
	Trials   int
	RenameOK int
}

// poolProbeOutcome is what one trial observed.
type poolProbeOutcome struct {
	Strategy string
	ID       uuid.UUID
	// Since is the time since the fixture's last update (its deletion); -1 when the
	// deleted list gave no time.
	Since time.Duration
	// DefaultAfter is how long after the project was wellFormed Get reported a
	// default team; -1 when it never did within the wait.
	DefaultAfter  time.Duration
	OldTeamListed bool
	RenameOK      bool
	RenameAfter   time.Duration
	// RenameErr is the last error of the team rename; FirstRenameErr the first, when it differs.
	RenameErr        string
	FirstRenameErr   string
	ProjectRenameErr string
	SetupErr         string
	ReleaseErr       string
	Total            time.Duration
}

// RunProjectPoolProbe runs perStrategy trials of each strategy, interleaved and one
// after another, against the live organisation (credentials from the environment),
// and logs every trial and a table through logf. No new trial starts after budget.
func RunProjectPoolProbe(ctx context.Context, logf func(format string, args ...any), perStrategy int, budget time.Duration) ([]PoolProbeSummary, error) {
	c, err := GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("project pool probe: building the client: %w", err)
	}
	opts := defaultPoolOptions()
	opts.TeamWait = poolProbeTeamWait
	cfg := poolProbeConfig{Opts: opts, DefaultWait: poolProbeDefaultWait, NewName: GenerateResourceName, Now: time.Now, Logf: logf}
	return poolProbeRun(ctx, &sdkPoolAPI{client: c}, cfg, perStrategy, budget)
}

func poolProbeRun(ctx context.Context, api poolAPI, cfg poolProbeConfig, perStrategy int, budget time.Duration) ([]PoolProbeSummary, error) {
	deleted, err := api.ListDeleted(ctx)
	if err != nil {
		return nil, fmt.Errorf("project pool probe: listing deleted projects: %w", err)
	}
	candidates := poolCandidates(deleted, nil)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("project pool probe: no soft-deleted project matches the fixture pattern (%d deleted in total)", len(deleted))
	}

	summary := make([]PoolProbeSummary, len(poolProbeStrategies))
	for i, strategy := range poolProbeStrategies {
		summary[i].Strategy = strategy
	}
	deadline := cfg.Now().Add(budget)
	tried := map[uuid.UUID]struct{}{}
	var releaseErrs []error
	total := perStrategy * len(poolProbeStrategies)
	for i := 0; i < total; i++ {
		if err := ctx.Err(); err != nil {
			return summary, fmt.Errorf("project pool probe: %w", err)
		}
		if !cfg.Now().Before(deadline) {
			cfg.Logf("probe stopped after %d of %d trials: the time budget %s is spent", i, total, budget)
			break
		}
		pick, ok := poolPick(candidates, tried, cfg.Opts.Intn)
		if !ok {
			cfg.Logf("probe stopped after %d of %d trials: no fixture left to try", i, total)
			break
		}
		tried[pick.ID] = struct{}{}
		row := &summary[i%len(poolProbeStrategies)]
		out := poolProbeTrial(ctx, api, cfg, row.Strategy, pick)
		row.Trials++
		if out.RenameOK {
			row.RenameOK++
		}
		cfg.Logf("probe trial %d/%d %s", i+1, total, poolProbeDescribe(out))
		if out.ReleaseErr != "" {
			releaseErrs = append(releaseErrs, fmt.Errorf("project %s was restored and could not be soft-deleted again: %s", out.ID, out.ReleaseErr))
		}
	}
	cfg.Logf("probe table: strategy trials team_rename_ok")
	for _, row := range summary {
		cfg.Logf("probe table: %s %d %d", row.Strategy, row.Trials, row.RenameOK)
	}
	return summary, errors.Join(releaseErrs...)
}

// poolProbeDescribe renders an outcome as one log line.
func poolProbeDescribe(o poolProbeOutcome) string {
	since := "n/a"
	if o.Since >= 0 {
		since = fmt.Sprintf("%.0fs", o.Since.Seconds())
	}
	reported := "no"
	if o.DefaultAfter >= 0 {
		reported = fmt.Sprintf("yes@%.1fs", o.DefaultAfter.Seconds())
	}
	rename := fmt.Sprintf("OK@%.1fs", o.RenameAfter.Seconds())
	if !o.RenameOK {
		rename = fmt.Sprintf("FAIL err=%q", o.RenameErr)
		if o.FirstRenameErr != "" && o.FirstRenameErr != o.RenameErr {
			rename += fmt.Sprintf(" first_err=%q", o.FirstRenameErr)
		}
	}
	line := fmt.Sprintf("strategy=%s id=%s since_deletion=%s default_team_reported=%s old_team_listed=%t team_rename=%s total=%.1fs",
		o.Strategy, o.ID, since, reported, o.OldTeamListed, rename, o.Total.Seconds())
	for _, extra := range []struct{ key, value string }{
		{"project_rename_err", o.ProjectRenameErr}, {"setup_err", o.SetupErr}, {"release_err", o.ReleaseErr},
	} {
		if extra.value != "" {
			line += fmt.Sprintf(" %s=%q", extra.key, extra.value)
		}
	}
	return line
}

// poolProbeTrial restores pick by strategy, tries the team rename and soft-deletes the
// project again. It never returns an error: what went wrong is in the outcome.
func poolProbeTrial(ctx context.Context, api poolAPI, cfg poolProbeConfig, strategy string, pick poolProject) (out poolProbeOutcome) {
	start := cfg.Now()
	out = poolProbeOutcome{Strategy: strategy, ID: pick.ID, Since: -1, DefaultAfter: -1}
	if !pick.LastUpdate.IsZero() {
		out.Since = start.Sub(pick.LastUpdate)
	}
	// The safety rule, enforced here again whatever the caller passes in.
	if !isPoolFixtureName(pick.Name) {
		out.SetupErr = fmt.Sprintf("refused: %q is not a fixture name", pick.Name)
		return out
	}

	restored := false
	defer func() {
		out.Total = cfg.Now().Sub(start)
		if err := poolProbeRelease(api, pick.ID, restored, cfg.Opts); err != nil {
			out.ReleaseErr = err.Error()
		}
	}()

	newName := cfg.NewName()
	var err error
	switch strategy {
	case poolProbeStrategyA:
		restored, err = poolProbeRestore(ctx, api, pick.ID, func() error { return api.Restore(ctx, pick.ID, newName) })
		if err == nil {
			_, err = poolWaitWellFormed(ctx, api, pick.ID, newName, cfg.Opts)
		}
		if err == nil {
			poolProbeRenameTeam(ctx, api, cfg, &out, pick, newName, cfg.Now())
		}
	case poolProbeStrategyB, poolProbeStrategyC:
		restored, err = poolProbeRestore(ctx, api, pick.ID, func() error { return api.RestoreOnly(ctx, pick.ID) })
		if err == nil {
			_, err = poolWaitWellFormed(ctx, api, pick.ID, pick.Name, cfg.Opts)
		}
		if err == nil {
			err = poolProbeWaitDefaultTeam(ctx, api, cfg, &out, pick.ID)
		}
		if err == nil && strategy == poolProbeStrategyB {
			err = poolProbeRenameProject(ctx, api, cfg, pick.ID, pick.Name, newName)
			if err == nil {
				poolProbeRenameTeam(ctx, api, cfg, &out, pick, newName, cfg.Now())
			}
		}
		if err == nil && strategy == poolProbeStrategyC {
			poolProbeRenameTeam(ctx, api, cfg, &out, pick, newName, cfg.Now())
			if renameErr := poolProbeRenameProject(ctx, api, cfg, pick.ID, pick.Name, newName); renameErr != nil {
				out.ProjectRenameErr = renameErr.Error()
			}
		}
	default:
		err = fmt.Errorf("unknown strategy %q", strategy)
	}
	if err != nil {
		out.SetupErr = err.Error()
	}
	return out
}

// poolProbeRestore runs one restore call and reports whether the project may have
// been restored (so it must be soft-deleted again).
func poolProbeRestore(ctx context.Context, api poolAPI, id uuid.UUID, call func() error) (bool, error) {
	if err := call(); err != nil {
		// The call failed: it may still have taken effect.
		info, getErr := api.Get(ctx, id)
		return getErr != nil || info != nil, fmt.Errorf("restore call: %w", err)
	}
	return true, nil
}

// poolProbeRenameProject renames the project and waits until it is wellFormed under
// the new name.
func poolProbeRenameProject(ctx context.Context, api poolAPI, cfg poolProbeConfig, id uuid.UUID, oldName, name string) error {
	if err := api.RenameProject(ctx, id, name); err != nil {
		return fmt.Errorf("renaming the project: %w", err)
	}
	if _, err := poolWaitWellFormedAs(ctx, api, id, name, oldName, cfg.Opts); err != nil {
		return fmt.Errorf("after renaming the project: %w", err)
	}
	return nil
}

// poolProbeWaitDefaultTeam polls Get until it reports a default team, or DefaultWait
// passes (not an error: whether it ever does is what the probe records).
func poolProbeWaitDefaultTeam(ctx context.Context, api poolAPI, cfg poolProbeConfig, out *poolProbeOutcome, id uuid.UUID) error {
	begin := cfg.Now()
	err := retry.Until(ctx, retry.Options{
		What:      fmt.Sprintf("project %s to report a default team", id),
		Timeout:   retry.Bound(cfg.DefaultWait), // a zero wait is one real try, not the default
		Interval:  cfg.Opts.PollInterval,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (bool, error) {
		info, err := api.Get(ctx, id)
		if err != nil || info == nil || info.DefaultTeamID == "" {
			return false, err
		}
		out.DefaultAfter = cfg.Now().Sub(begin)
		return true, nil
	})
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) && !timedOut.ByContext {
		return nil // not reporting one is what the probe records
	}
	return err
}

// poolProbeRenameTeam renames the default team of a project that has the name it
// had when it was soft-deleted (pick.Name) or newName, like poolRenameDefaultTeam
// does, but records what it sees: whether Get reports a default team and when, whether
// the team list shows "<old name> Team", and the error texts. It stops after
// Opts.TeamWait.
func poolProbeRenameTeam(ctx context.Context, api poolAPI, cfg poolProbeConfig, out *poolProbeOutcome, pick poolProject, newName string, begin time.Time) {
	want := newName + poolDefaultTeamSuffix
	oldTeam := pick.Name + poolDefaultTeamSuffix
	teamID := ""
	renamed, attempted := false, false
	var lastErr, firstErr error
	note := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
		lastErr = err
	}
	// The probe records what it sees until Opts.TeamWait has passed since begin.
	waitErr := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("the default team of project %s to be renamed to %q", pick.ID, want),
		Timeout:  retry.Bound(cfg.Opts.TeamWait - cfg.Now().Sub(begin)),
		Interval: cfg.Opts.PollInterval,
	}, func(ctx context.Context) (bool, error) {
		if info, err := api.Get(ctx, pick.ID); err == nil && info != nil && info.DefaultTeamID != "" {
			teamID = info.DefaultTeamID
			if out.DefaultAfter < 0 {
				out.DefaultAfter = cfg.Now().Sub(begin)
			}
		}
		teams, err := api.ListTeams(ctx, pick.ID)
		if err != nil {
			note(fmt.Errorf("listing teams: %w", err))
		} else {
			for _, team := range teams {
				if team.Name == oldTeam {
					out.OldTeamListed = true
				}
				if team.Name == want && (teamID == "" || team.ID == teamID) {
					out.RenameOK, out.RenameAfter = true, cfg.Now().Sub(begin)
					return true, nil
				}
			}
			if !renamed {
				for _, team := range teams {
					if (teamID != "" && team.ID == teamID) || (teamID == "" && team.Name == oldTeam) {
						teamID, attempted = team.ID, true
						if err := api.RenameTeam(ctx, pick.ID, team.ID, want); err != nil {
							note(err)
						} else {
							renamed = true
						}
						break
					}
				}
			}
		}
		return false, nil
	})
	if waitErr == nil {
		return // renamed, and the team list shows it
	}
	if ctx.Err() != nil {
		note(waitErr)
	}
	switch {
	case lastErr != nil:
		out.RenameErr = lastErr.Error()
		if firstErr != lastErr {
			out.FirstRenameErr = firstErr.Error()
		}
	case !attempted:
		out.RenameErr = fmt.Sprintf("no team to rename: neither a default team id nor %q in the team list", oldTeam)
	default:
		out.RenameErr = fmt.Sprintf("renamed, but the team list never showed %q", want)
	}
}

// poolProbeRelease soft-deletes the project again when a trial restored it, using its
// own context so that a cancelled test still cleans up. A project that was never
// restored is left alone.
func poolProbeRelease(api poolAPI, id uuid.UUID, restored bool, opts poolOptions) error {
	if !restored {
		return nil
	}
	// No request: the project pool serves a test fixture outside any Terraform operation.
	ctx, cancel := context.WithTimeout(context.Background(), opts.DeleteWait+opts.PollInterval)
	defer cancel()
	if err := poolSoftDeleteRestored(ctx, api, id, opts); err != nil {
		return errors.New(strings.TrimSpace(err.Error()))
	}
	return nil
}

package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// teamMembersStableReads is how many membership reads in a row must show a
// write before it is trusted. Membership reads are served by replicas that
// answer a few seconds apart; three agreeing reads were still followed by a
// stale one in the acceptance runs.
const teamMembersStableReads = 6

// defaultTeamMembersConverge is the wait the resource uses after a write.
var defaultTeamMembersConverge = teamConvergeConfig{
	timeout:     teamConvergeTimeout,
	interval:    teamConvergeInterval,
	stableReads: teamMembersStableReads,
}

// teamMembersReader returns the subject descriptors the service reports as
// members of the team right now.
type teamMembersReader func(ctx context.Context) ([]string, error)

// teamMembersVisible returns the members state holds for the team. In
// "overwrite" mode the service is authoritative: every member it reports is
// managed. In "add" mode only the members the configuration manages (the ones
// already in state) are reported, so a member added outside Terraform is left
// alone and a managed member removed outside Terraform is missing from the
// result and plans a diff. The result is never nil, so it becomes an empty set
// and not a null one.
func teamMembersVisible(reported, managed []string, overwrite bool) []string {
	managedSet := make(map[string]bool, len(managed))
	for _, m := range managed {
		managedSet[m] = true
	}
	visible := make([]string, 0, len(reported))
	seen := make(map[string]bool, len(reported))
	for _, m := range reported {
		if seen[m] || !(overwrite || managedSet[m]) {
			continue
		}
		seen[m] = true
		visible = append(visible, m)
	}
	sort.Strings(visible)
	return visible
}

// teamMembersMissing returns what the service has not yet shown of a write:
// the wanted members it does not report and, in "overwrite" mode, the reported
// members that are not wanted.
func teamMembersMissing(reported, want []string, overwrite bool) []string {
	reportedSet := make(map[string]bool, len(reported))
	for _, m := range reported {
		reportedSet[m] = true
	}
	wantSet := make(map[string]bool, len(want))
	var differing []string
	for _, m := range want {
		wantSet[m] = true
		if !reportedSet[m] {
			differing = append(differing, "missing "+m)
		}
	}
	if overwrite {
		for _, m := range reported {
			if !wantSet[m] {
				differing = append(differing, "unexpected "+m)
			}
		}
	}
	sort.Strings(differing)
	return differing
}

// settleTeamMembersAfterWrite waits until cfg.stableReads reads in a row show
// the membership that was written. Membership reads lag a successful write, and
// state is taken from the write (the plan), never from a read issued straight
// after it; without the wait the next refresh would plan a diff for members the
// service has not caught up on. It fails when the service has not shown the
// write within cfg.timeout, or when ctx ends first.
func settleTeamMembersAfterWrite(ctx context.Context, read teamMembersReader, want []string, overwrite bool, cfg teamConvergeConfig) error {
	needStable := max(cfg.stableReads, 1)
	deadline := time.Now().Add(cfg.timeout)
	stable := 0
	for {
		reported, err := read(ctx)
		if err != nil {
			return fmt.Errorf("reading team members after the write: %w", err)
		}
		differing := teamMembersMissing(reported, want, overwrite)
		if len(differing) == 0 {
			stable++
		} else {
			stable = 0
		}
		if stable >= needStable {
			return nil
		}
		if !time.Now().Add(cfg.interval).Before(deadline) {
			return fmt.Errorf("after waiting %s the service still shows the team's members different from what was written (%s); apply again once it has caught up",
				cfg.timeout, strings.Join(differing, ", "))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the team's members to show what was written: %w", ctx.Err())
		case <-time.After(cfg.interval):
		}
	}
}

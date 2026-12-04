package core

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	// teamConvergeTimeout bounds how long a write waits for the service's reads
	// to show it. Team, membership and permission reads are served from caches
	// that can lag a successful write by several seconds.
	teamConvergeTimeout = 60 * time.Second
	// teamConvergeInterval is the pause between those reads.
	teamConvergeInterval = 2 * time.Second
	// teamConvergeStableReads is how many reads in a row must show the write.
	// Reads served by different replicas can flip between the old and the new
	// value for a short while, so one matching read is not proof.
	teamConvergeStableReads = 3
)

// teamMatchesWant reports whether what the service returned shows every value
// the caller wrote. An attribute the caller left unknown or null is not compared.
func teamMatchesWant(got, want teamModel) bool {
	if !stringMatches(got.Name, want.Name) || !stringMatches(got.Description, want.Description) {
		return false
	}
	return setMatches(got.Administrators, want.Administrators) && setMatches(got.Members, want.Members)
}

func stringMatches(got, want types.String) bool {
	if want.IsNull() || want.IsUnknown() {
		return true
	}
	return got.Equal(want)
}

func setMatches(got, want types.Set) bool {
	if want.IsNull() || want.IsUnknown() {
		return true
	}
	return got.Equal(want)
}

// readTeamConverged reads the team into model and, while the service still
// shows something other than what was just written (want), reads again until
// teamConvergeStableReads reads in a row show it or teamConvergeTimeout passes.
// When the service never converges the last read is kept: the caller's state
// then differs from the plan and Terraform reports it.
func (r *TeamResource) readTeamConverged(ctx context.Context, model *teamModel, want teamModel) error {
	deadline := time.Now().Add(teamConvergeTimeout)
	stable := 0
	for {
		latest := *model
		if err := r.readTeamIntoModel(ctx, &latest); err != nil {
			return err
		}
		*model = latest
		if teamMatchesWant(latest, want) {
			stable++
		} else {
			stable = 0
		}
		if stable >= teamConvergeStableReads || !time.Now().Add(teamConvergeInterval).Before(deadline) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the team to show what was written: %w", ctx.Err())
		case <-time.After(teamConvergeInterval):
		}
	}
}

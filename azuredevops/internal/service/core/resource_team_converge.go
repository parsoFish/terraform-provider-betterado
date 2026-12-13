package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// teamConvergeTimeout bounds how long a write waits for the service's reads
	// to show it. Team, membership and permission reads are served from caches
	// that can lag a successful write by several seconds.
	teamConvergeTimeout = 60 * time.Second
	// teamConvergeInterval is the pause between those reads.
	teamConvergeInterval = 2 * time.Second
	// teamConvergeStableReads is how many reads in a row must show the write.
	// Reads are served by replicas that answer a few seconds apart and can flip
	// between the old and the new value; three agreeing reads were still
	// followed by a stale one in the acceptance runs.
	teamConvergeStableReads = 6
)

// teamConvergeConfig is the bound of a team write's wait: the same as every other settle.
type teamConvergeConfig = writeSettleConfig

// defaultTeamConverge is the configuration the resource uses.
var defaultTeamConverge = teamConvergeConfig{
	timeout:     teamConvergeTimeout,
	interval:    teamConvergeInterval,
	stableReads: teamConvergeStableReads,
}

// teamReader reads the team into the model.
type teamReader func(ctx context.Context, model *teamModel) error

// teamWritten is what a write itself said it stored: the name and description
// from the service's response to the create or update call. A read straight
// after a write can still return the previous values, so state takes these two
// attributes from here and never from a read. The read is still waited on (see
// settleTeamAfterWrite) so that whatever reads the team next sees the write.
type teamWritten struct {
	Name        types.String
	Description types.String
}

// teamWrittenFromResponse returns the name and description the service reported
// for a create or update. sentName and sentDescription say which of them the
// call carried. A field the call did not carry, or one the response omits, keeps
// the planned value; an omitted description that the plan leaves unknown is the
// empty string, as the read reports it.
func teamWrittenFromResponse(resp *adocore.WebApiTeam, sentName, sentDescription bool, plan teamModel) teamWritten {
	written := teamWritten{Name: plan.Name, Description: plan.Description}
	if resp != nil && sentName && resp.Name != nil {
		written.Name = types.StringValue(*resp.Name)
	}
	if sentDescription {
		switch {
		case resp != nil && resp.Description != nil:
			written.Description = types.StringValue(*resp.Description)
		case plan.Description.IsNull() || plan.Description.IsUnknown():
			written.Description = types.StringValue("")
		}
	}
	return written
}

// teamMismatches names the attributes in which what the service returned
// differs from what the caller wrote. An attribute the caller left unknown or
// null is not compared.
func teamMismatches(got, want teamModel) []string {
	var differing []string
	if !stringMatches(got.Name, want.Name) {
		differing = append(differing, "name")
	}
	if !stringMatches(got.Description, want.Description) {
		differing = append(differing, "description")
	}
	if !setMatches(got.Administrators, want.Administrators) {
		differing = append(differing, "administrators")
	}
	if !setMatches(got.Members, want.Members) {
		differing = append(differing, "members")
	}
	return differing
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

// settleTeamAfterWrite builds the state of a team after a write. The name and
// description come from the write's own response (written). The administrators
// and members have no such response, so they come from the read. The team is
// read until cfg.stableReads reads in a row show everything that was written
// (want), so that the service's lagging reads have caught up before the apply
// returns; the read supplies every other attribute. It fails when the service
// has not shown the write within cfg.timeout or when ctx ends first; the model
// then holds the last read and the caller must not store it.
func settleTeamAfterWrite(ctx context.Context, model *teamModel, written teamWritten, want teamModel, read teamReader, cfg teamConvergeConfig) error {
	// With nothing left to compare one read is enough to fill the other attributes.
	needStable := cfg.stableReads
	if !teamHasWant(want) {
		needStable = 1
	}

	o := cfg.options("the team to show what was written")
	o.Stable = needStable
	err := retry.UntilDiff(ctx, o, func(ctx context.Context) (string, error) {
		latest := *model
		var differing []string
		if err := read(ctx, &latest); errors.Is(err, errTeamNotListed) {
			// The list has not shown the team yet: keep waiting.
			differing = []string{"the team's presence in the list"}
		} else if err != nil {
			return "", err
		} else {
			*model = latest
			differing = teamMismatches(latest, want)
		}
		if len(differing) == 0 {
			return "", nil
		}
		return describeTeamAttributes(differing), nil
	})
	if err != nil {
		return retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("after waiting %s the service still shows %s different from what was written; apply again once it has caught up",
				cfg.timeout, timeout.LastState)
		})
	}

	if !written.Name.IsNull() && !written.Name.IsUnknown() {
		model.Name = written.Name
	}
	if !written.Description.IsNull() && !written.Description.IsUnknown() {
		model.Description = written.Description
	}
	return nil
}

// teamHasWant reports whether want names any value to wait for.
func teamHasWant(want teamModel) bool {
	known := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }
	return known(want.Name) || known(want.Description) || known(want.Administrators) || known(want.Members)
}

func describeTeamAttributes(names []string) string {
	if len(names) == 0 {
		return "the team's attributes"
	}
	return strings.Join(names, " and ")
}

// settleTeam is settleTeamAfterWrite with the resource's reader and timings.
func (r *TeamResource) settleTeam(ctx context.Context, model *teamModel, written teamWritten, want teamModel) error {
	return settleTeamAfterWrite(ctx, model, written, want, r.readTeamIntoModel, defaultTeamConverge)
}

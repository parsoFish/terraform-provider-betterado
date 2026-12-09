package work

import (
	"context"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// teamMemberCapacityPriorKey is the private-state key that holds the capacity the
// member had when the resource adopted it.
const teamMemberCapacityPriorKey = "prior_capacity"

// teamMemberCapacityPrior is the capacity a member held in an iteration: Present is
// false when the service had none set for the member.
type teamMemberCapacityPrior struct {
	Present    bool               `json:"present"`
	Activities []azwork.Activity  `json:"activities"`
	DaysOff    []azwork.DateRange `json:"daysOff"`
}

// teamMemberCapacityPriorOf records what the service returned for a member. A nil
// capacity (a deleted capacity can be answered with an empty body) is no capacity.
func teamMemberCapacityPriorOf(got *azwork.TeamMemberCapacityIdentityRef) teamMemberCapacityPrior {
	if got == nil || got.TeamMember == nil || got.TeamMember.Id == nil {
		return teamMemberCapacityPrior{Activities: []azwork.Activity{}, DaysOff: []azwork.DateRange{}}
	}
	prior := teamMemberCapacityPrior{Present: true, Activities: []azwork.Activity{}, DaysOff: []azwork.DateRange{}}
	if got.Activities != nil {
		prior.Activities = append(prior.Activities, *got.Activities...)
	}
	if got.DaysOff != nil {
		prior.DaysOff = append(prior.DaysOff, *got.DaysOff...)
	}
	return prior
}

// teamMemberCapacityPriorPatch is the write that puts a recorded capacity back: the
// recorded values, or the empty capacity when the member had none.
func teamMemberCapacityPriorPatch(prior teamMemberCapacityPrior) *azwork.CapacityPatch {
	if !prior.Present {
		return teamMemberCapacityEmptyPatch()
	}
	activities := append([]azwork.Activity{}, prior.Activities...)
	if len(activities) == 0 {
		activities = teamMemberCapacityNoActivities()
	}
	daysOff := append([]azwork.DateRange{}, prior.DaysOff...)
	return &azwork.CapacityPatch{Activities: &activities, DaysOff: &daysOff}
}

// teamMemberCapacityPriorHolds reports whether a read capacity shows what was recorded.
// A member recorded as having none shows it with no capacity set or an empty one.
func teamMemberCapacityPriorHolds(want, got teamMemberCapacityPrior) bool {
	wanted := teamMemberCapacityWantedOf(teamMemberCapacityPriorPatch(want))
	if !want.Present {
		wanted = teamMemberCapacityWanted{activities: map[string]float64{}}
	}
	if !got.Present {
		return len(wanted.activities) == 0 && len(wanted.daysOff) == 0
	}
	id := "member"
	activities, daysOff := got.Activities, got.DaysOff
	return teamMemberCapacitySatisfied(wanted, &azwork.TeamMemberCapacityIdentityRef{
		TeamMember: &webapi.IdentityRef{Id: &id}, Activities: &activities, DaysOff: &daysOff,
	})
}

// restorePlan says how to put a member's recorded capacity back.
func (r *TeamMemberCapacityResource) restorePlan(key teamMemberCapacityKey, what string) adoption.Plan[teamMemberCapacityPrior] {
	return adoption.Plan[teamMemberCapacityPrior]{
		What: what,
		Key:  teamMemberCapacityPriorKey,
		Put: func(ctx context.Context, want teamMemberCapacityPrior) error {
			_, err := r.client.WorkClient.UpdateCapacityWithIdentityRef(ctx, key.updateArgs(teamMemberCapacityPriorPatch(want)))
			return err
		},
		Get: func(ctx context.Context) (teamMemberCapacityPrior, error) {
			got, err := r.client.WorkClient.GetCapacityWithIdentityRef(ctx, key.getArgs())
			if err != nil {
				if utils.ResponseWasNotFound(err) || !teamMemberCapacityNotSet(err) {
					return teamMemberCapacityPrior{}, err
				}
				return teamMemberCapacityPriorOf(nil), nil
			}
			return teamMemberCapacityPriorOf(got), nil
		},
		Matches:  teamMemberCapacityPriorHolds,
		Gone:     utils.ResponseWasNotFound,
		Timeout:  teamMemberCapacityPollTimeout,
		Interval: teamMemberCapacityPollInterval,
	}
}

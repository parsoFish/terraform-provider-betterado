package work

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// teamIterationCapacityPriorKey is the private-state key that holds the capacity the
// iteration's members had when the resource adopted it.
const teamIterationCapacityPriorKey = "prior_capacity"

// teamIterationCapacityPriorMember is one member's capacity as the service returned it.
type teamIterationCapacityPriorMember struct {
	ID         string             `json:"id"`
	Activities []azwork.Activity  `json:"activities"`
	DaysOff    []azwork.DateRange `json:"daysOff"`
}

// teamIterationCapacityPriorOf records the members that hold capacity, in id order.
// The service lists every member of the team: the ones that hold none are not
// recorded, and a restore resets them (that is what holding none means).
func teamIterationCapacityPriorOf(current *azwork.TeamCapacity) []teamIterationCapacityPriorMember {
	out := []teamIterationCapacityPriorMember{}
	if current == nil || current.TeamMembers == nil {
		return out
	}
	for _, c := range *current.TeamMembers {
		if c.TeamMember == nil || c.TeamMember.Id == nil || teamIterationCapacityValuesOf(c).empty() {
			continue
		}
		member := teamIterationCapacityPriorMember{ID: *c.TeamMember.Id, Activities: []azwork.Activity{}, DaysOff: []azwork.DateRange{}}
		if c.Activities != nil {
			member.Activities = append(member.Activities, *c.Activities...)
		}
		if c.DaysOff != nil {
			member.DaysOff = append(member.DaysOff, *c.DaysOff...)
		}
		out = append(out, member)
	}
	sort.Slice(out, func(i, j int) bool {
		return teamIterationCapacityMemberID(out[i].ID) < teamIterationCapacityMemberID(out[j].ID)
	})
	return out
}

// teamIterationCapacityPriorRefs turns recorded members into the capacities a replace takes.
func teamIterationCapacityPriorRefs(prior []teamIterationCapacityPriorMember) []azwork.TeamMemberCapacityIdentityRef {
	out := make([]azwork.TeamMemberCapacityIdentityRef, 0, len(prior))
	for _, m := range prior {
		id := m.ID
		activities := append([]azwork.Activity{}, m.Activities...)
		if len(activities) == 0 {
			activities = teamIterationCapacityNoActivities()
		}
		daysOff := append([]azwork.DateRange{}, m.DaysOff...)
		out = append(out, azwork.TeamMemberCapacityIdentityRef{
			TeamMember: &webapi.IdentityRef{Id: &id},
			Activities: &activities,
			DaysOff:    &daysOff,
		})
	}
	return out
}

// teamIterationCapacityRestoreWrite is the replace that puts the recorded capacity
// back: the recorded members, and every other member the service lists reset to none.
func teamIterationCapacityRestoreWrite(current *azwork.TeamCapacity, prior []teamIterationCapacityPriorMember) []azwork.TeamMemberCapacityIdentityRef {
	recorded := teamIterationCapacityPriorRefs(prior)
	have := map[string]bool{}
	for _, c := range recorded {
		have[teamIterationCapacityMemberID(*c.TeamMember.Id)] = true
	}
	for _, c := range teamIterationCapacityResetAll(current) {
		if !have[teamIterationCapacityMemberID(*c.TeamMember.Id)] {
			recorded = append(recorded, c)
		}
	}
	return recorded
}

// teamIterationCapacityRestorePlan says how to put an iteration's recorded capacity back.
func (r *TeamIterationCapacityResource) restorePlan(key teamIterationCapacityKey, what string) adoption.Plan[[]teamIterationCapacityPriorMember] {
	return adoption.Plan[[]teamIterationCapacityPriorMember]{
		What: what,
		Key:  teamIterationCapacityPriorKey,
		Put: func(ctx context.Context, want []teamIterationCapacityPriorMember) error {
			current, err := r.client.WorkClient.GetCapacitiesWithIdentityRefAndTotals(ctx, key.getArgs())
			if err != nil {
				return err
			}
			_, err = r.client.WorkClient.ReplaceCapacitiesWithIdentityRef(ctx, key.replaceArgs(teamIterationCapacityRestoreWrite(current, want)))
			return err
		},
		Get: func(ctx context.Context) ([]teamIterationCapacityPriorMember, error) {
			// The route can answer a freshly written iteration with a 400 for a moment: read again
			// until it answers, and if it never does return that error. An empty answer is not
			// made up for it: "no capacity" is a read the service served, and matches an empty record.
			got, err := retry.UntilValue(ctx, retry.Options{
				What:      "the capacities to answer",
				Timeout:   teamIterationCapacityPollTimeout,
				Interval:  teamIterationCapacityPollInterval,
				Retryable: func(err error) bool { return utils.ResponseWasStatusCode(err, http.StatusBadRequest) },
			}, func(ctx context.Context) ([]teamIterationCapacityPriorMember, bool, error) {
				got, err := r.client.WorkClient.GetCapacitiesWithIdentityRefAndTotals(ctx, key.getArgs())
				if err != nil {
					return nil, false, err
				}
				return teamIterationCapacityPriorOf(got), true, nil
			})
			// If it never answers, the service's own error is the one to report.
			var timeout *retry.TimeoutError
			if errors.As(err, &timeout) && timeout.LastError != nil && !errors.Is(timeout.LastError, context.DeadlineExceeded) {
				return nil, timeout.LastError
			}
			return got, err
		},
		Matches: func(want, got []teamIterationCapacityPriorMember) bool {
			refs := teamIterationCapacityPriorRefs(got)
			return teamIterationCapacitySatisfied(teamIterationCapacityPriorRefs(want), &azwork.TeamCapacity{TeamMembers: &refs})
		},
		Gone:     teamIterationCapacityGone,
		Timeout:  teamIterationCapacityPollTimeout,
		Interval: teamIterationCapacityPollInterval,
	}
}

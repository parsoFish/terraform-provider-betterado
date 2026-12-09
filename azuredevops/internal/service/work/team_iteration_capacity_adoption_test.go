//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const teamIterationCapacityAdoptionCarol = "77777777-7777-7777-7777-777777777777"

// teamIterationCapacityAdoptionFake serves one iteration. A replace stores the listed
// members and empties the ones it does not list, as the service does. failReplace
// refuses the n-th replace (counted from 1).
type teamIterationCapacityAdoptionService struct {
	live     []azwork.TeamMemberCapacityIdentityRef
	replaces int
	// readErr, when set, answers every read once it returns a non-nil error.
	readErr func() error
}

func teamIterationCapacityAdoptionFake(work *azdosdkmocks.MockWorkClient, initial []azwork.TeamMemberCapacityIdentityRef, failReplace func(n int) error) *teamIterationCapacityAdoptionService {
	svc := &teamIterationCapacityAdoptionService{live: initial}
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, azwork.GetCapacitiesWithIdentityRefAndTotalsArgs) (*azwork.TeamCapacity, error) {
			if svc.readErr != nil {
				if err := svc.readErr(); err != nil {
					return nil, err
				}
			}
			members := append([]azwork.TeamMemberCapacityIdentityRef(nil), svc.live...)
			return teamIterationCapacityTestAPI(0, 0, members...), nil
		},
	).AnyTimes()
	work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.ReplaceCapacitiesWithIdentityRefArgs) (*[]azwork.TeamMemberCapacityIdentityRef, error) {
			svc.replaces++
			if failReplace != nil {
				if err := failReplace(svc.replaces); err != nil {
					return nil, err
				}
			}
			next := map[string]azwork.TeamMemberCapacityIdentityRef{}
			for _, c := range svc.live {
				next[*c.TeamMember.Id] = teamIterationCapacityTestAPIMember(*c.TeamMember.Id, nil)
			}
			for _, c := range *args.Capacities {
				next[*c.TeamMember.Id] = c
			}
			svc.live = svc.live[:0:0]
			for _, c := range next {
				svc.live = append(svc.live, c)
			}
			return args.Capacities, nil
		},
	).AnyTimes()
	return svc
}

func (s *teamIterationCapacityAdoptionService) member(id string) azwork.TeamMemberCapacityIdentityRef {
	for _, c := range s.live {
		if strings.EqualFold(*c.TeamMember.Id, id) {
			return c
		}
	}
	return azwork.TeamMemberCapacityIdentityRef{}
}

func (s *teamIterationCapacityAdoptionService) activities(id string) map[string]float32 {
	out := map[string]float32{}
	if a := s.member(id).Activities; a != nil {
		for _, act := range *a {
			if act.Name != nil && *act.Name != "" {
				out[*act.Name] = *act.CapacityPerDay
			}
		}
	}
	return out
}

func teamIterationCapacityAdoptionInitial() []azwork.TeamMemberCapacityIdentityRef {
	return []azwork.TeamMemberCapacityIdentityRef{
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Development": 3}),
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil),
	}
}

func teamIterationCapacityAdoptionCreate(t *testing.T, r *TeamIterationCapacityResource) *resource.CreateResponse {
	t.Helper()
	resp, typ := teamIterationCapacityTestSchema(t)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamIterationCapacityTestRaw(t, teamIterationCapacityTestPlanModel(
		t,
		teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Testing": 5}},
		teamIterationCapacityTestMember{id: teamIterationCapacityTestBob},
	))}
	cresp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	teamAdoptionTestPrivate(t, cresp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, cresp)
	return cresp
}

func teamIterationCapacityAdoptionDelete(t *testing.T, r *TeamIterationCapacityResource, created *resource.CreateResponse) *resource.DeleteResponse {
	t.Helper()
	state := teamIterationCapacityTestState(t, teamIterationCapacityTestMember{id: teamIterationCapacityTestAlice, activities: map[string]float64{"Testing": 5}})
	req := resource.DeleteRequest{State: state}
	teamAdoptionTestPrivate(t, &req)
	if created != nil {
		teamAdoptionTestSharePrivate(t, created, &req)
	}
	dresp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), req, dresp)
	return dresp
}

func TestTeamIterationCapacityResource_Delete_RestoresTheRecordedCapacityAndReadsItBack(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	svc := teamIterationCapacityAdoptionFake(work, teamIterationCapacityAdoptionInitial(), nil)

	created := teamIterationCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	assert.Equal(t, map[string]float32{"Testing": 5}, svc.activities(teamIterationCapacityTestAlice), "the write replaced Alice's capacity")

	// A member who gained capacity outside Terraform in the meantime is not in the record: reset.
	svc.live = append(svc.live, teamIterationCapacityTestAPIMember(teamIterationCapacityAdoptionCarol, map[string]float32{"Design": 2}))

	deleted := teamIterationCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	assert.Equal(t, map[string]float32{"Development": 3}, svc.activities(teamIterationCapacityTestAlice), "Alice has the capacity she had before")
	assert.Empty(t, svc.activities(teamIterationCapacityTestBob))
	assert.Empty(t, svc.activities(teamIterationCapacityAdoptionCarol), "capacity the record does not hold is reset")
}

// The service never shows the write (the reads fail): the resource stays in state with
// its record, so destroying it still restores the prior capacity.
func TestTeamIterationCapacityResource_Create_KeepsStateAndRecordWhenReadBackFails(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	gomock.InOrder(
		work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(
			teamIterationCapacityTestAPI(3, 0, teamIterationCapacityAdoptionInitial()...), nil,
		),
		work.EXPECT().ReplaceCapacitiesWithIdentityRef(gomock.Any(), gomock.Any()).Return(&[]azwork.TeamMemberCapacityIdentityRef{}, nil),
		work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable")),
	)
	created := teamIterationCapacityAdoptionCreate(t, r)
	require.True(t, created.Diagnostics.HasError())
	require.False(t, created.State.Raw.IsNull(), "the state must be kept so Terraform tracks the resource")
	assert.True(t, created.State.Raw.IsFullyKnown())

	svc := teamIterationCapacityAdoptionFake(work, []azwork.TeamMemberCapacityIdentityRef{
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, map[string]float32{"Testing": 5}),
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil),
	}, nil)
	deleted := teamIterationCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	assert.Equal(t, map[string]float32{"Development": 3}, svc.activities(teamIterationCapacityTestAlice))
}

func TestTeamIterationCapacityResource_Create_ReportsAnIterationThatDoesNotExist(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	work.EXPECT().GetCapacitiesWithIdentityRefAndTotals(gomock.Any(), gomock.Any()).Return(nil, teamIterationCapacityTestNotFound())
	created := teamIterationCapacityAdoptionCreate(t, r)
	require.True(t, created.Diagnostics.HasError())
	assert.Contains(t, created.Diagnostics.Errors()[0].Summary(), "Iteration not found")
	assert.True(t, created.State.Raw.IsNull())
}

func TestTeamIterationCapacityResource_Delete_ReportsTheServiceRefusingTheRecordedCapacity(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	teamIterationCapacityAdoptionFake(work, teamIterationCapacityAdoptionInitial(), func(n int) error {
		if n == 2 {
			return errors.New("VS403: member is not part of the team")
		}
		return nil
	})
	created := teamIterationCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	deleted := teamIterationCapacityAdoptionDelete(t, r, created)
	require.True(t, deleted.Diagnostics.HasError())
	assert.Contains(t, deleted.Diagnostics.Errors()[0].Detail(), "VS403: member is not part of the team")
}

func TestTeamIterationCapacityResource_Delete_ImportedResourceLeavesTheCapacities(t *testing.T) {
	r, _ := teamIterationCapacityTestNewResource(t) // no expectation: any call fails the test
	deleted := teamIterationCapacityAdoptionDelete(t, r, nil)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

func TestTeamIterationCapacityResource_Delete_AGoneIterationIsDone(t *testing.T) {
	r, work := teamIterationCapacityTestNewResource(t)
	teamIterationCapacityAdoptionFake(work, teamIterationCapacityAdoptionInitial(), func(n int) error {
		if n == 2 {
			return teamIterationCapacityTestNotFound()
		}
		return nil
	})
	created := teamIterationCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	deleted := teamIterationCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

// An iteration that held no capacity has an empty record, which an empty read matches: a read-back
// that keeps failing must therefore be an error, not an empty answer.
func TestTeamIterationCapacityResource_Delete_AReadBackThatKeepsFailingIsAnErrorEvenForAnEmptyRecord(t *testing.T) {
	oldTimeout, oldInterval := teamIterationCapacityPollTimeout, teamIterationCapacityPollInterval
	t.Cleanup(func() { teamIterationCapacityPollTimeout, teamIterationCapacityPollInterval = oldTimeout, oldInterval })
	teamIterationCapacityPollTimeout = 50 * time.Millisecond
	teamIterationCapacityPollInterval = time.Millisecond
	r, work := teamIterationCapacityTestNewResource(t)
	svc := teamIterationCapacityAdoptionFake(work, []azwork.TeamMemberCapacityIdentityRef{
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestAlice, nil),
		teamIterationCapacityTestAPIMember(teamIterationCapacityTestBob, nil),
	}, nil)
	created := teamIterationCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	svc.readErr = func() error {
		if svc.replaces >= 2 { // after the restore write
			return azuredevops.WrappedError{StatusCode: converter.Int(http.StatusBadRequest), Message: converter.String("the iteration is not ready")}
		}
		return nil
	}
	deleted := teamIterationCapacityAdoptionDelete(t, r, created)
	require.True(t, deleted.Diagnostics.HasError(), "a read-back that never succeeded confirms nothing")
	assert.Contains(t, deleted.Diagnostics.Errors()[0].Detail(), "the iteration is not ready")
}

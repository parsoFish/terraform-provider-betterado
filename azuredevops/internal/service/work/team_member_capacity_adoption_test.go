//go:build all || work

package work

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// teamMemberCapacityAdoptionService serves one member's capacity: nil means none is set.
// A write stores the patch; failUpdate refuses the n-th write (counted from 1).
type teamMemberCapacityAdoptionService struct {
	live    *azwork.TeamMemberCapacityIdentityRef
	updates int
}

func teamMemberCapacityAdoptionFake(work *azdosdkmocks.MockWorkClient, initial *azwork.TeamMemberCapacityIdentityRef, failUpdate func(n int) error) *teamMemberCapacityAdoptionService {
	svc := &teamMemberCapacityAdoptionService{live: initial}
	work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, azwork.GetCapacityWithIdentityRefArgs) (*azwork.TeamMemberCapacityIdentityRef, error) {
			if svc.live == nil {
				return nil, teamMemberCapacityTestNotSet()
			}
			return svc.live, nil
		},
	).AnyTimes()
	work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateCapacityWithIdentityRefArgs) (*azwork.TeamMemberCapacityIdentityRef, error) {
			svc.updates++
			if failUpdate != nil {
				if err := failUpdate(svc.updates); err != nil {
					return nil, err
				}
			}
			ref := teamMemberCapacityTestAPI(nil)
			ref.Activities, ref.DaysOff = args.Patch.Activities, args.Patch.DaysOff
			svc.live = ref
			return ref, nil
		},
	).AnyTimes()
	return svc
}

func (s *teamMemberCapacityAdoptionService) activities() map[string]float32 {
	out := map[string]float32{}
	if s.live != nil && s.live.Activities != nil {
		for _, a := range *s.live.Activities {
			if a.Name != nil && *a.Name != "" {
				out[*a.Name] = *a.CapacityPerDay
			}
		}
	}
	return out
}

func teamMemberCapacityAdoptionCreate(t *testing.T, r *TeamMemberCapacityResource) *resource.CreateResponse {
	t.Helper()
	resp, typ := teamMemberCapacityTestSchema(t)
	plan := tfsdk.Plan{Schema: resp.Schema, Raw: teamMemberCapacityTestRaw(t, teamMemberCapacityTestPlanModel(
		teamMemberCapacityTestActivities(t, map[string]float64{"Testing": 5}), teamMemberCapacityTestDaysOff(t),
	))}
	cresp := &resource.CreateResponse{State: tfsdk.State{Schema: resp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	teamAdoptionTestPrivate(t, cresp)
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, cresp)
	return cresp
}

func teamMemberCapacityAdoptionDelete(t *testing.T, r *TeamMemberCapacityResource, created *resource.CreateResponse) *resource.DeleteResponse {
	t.Helper()
	req := resource.DeleteRequest{State: teamMemberCapacityTestState(t)}
	teamAdoptionTestPrivate(t, &req)
	if created != nil {
		teamAdoptionTestSharePrivate(t, created, &req)
	}
	dresp := &resource.DeleteResponse{}
	r.Delete(context.Background(), req, dresp)
	return dresp
}

func TestTeamMemberCapacityResource_Delete_RestoresTheRecordedCapacityAndReadsItBack(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	svc := teamMemberCapacityAdoptionFake(work, teamMemberCapacityTestAPI(map[string]float32{"Development": 3}), nil)

	created := teamMemberCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	assert.Equal(t, map[string]float32{"Testing": 5}, svc.activities())

	deleted := teamMemberCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	assert.Equal(t, map[string]float32{"Development": 3}, svc.activities(), "the member has the capacity they had before")
}

// A member who had no capacity set is reset to the empty capacity: the service has no
// way to unset one.
func TestTeamMemberCapacityResource_Delete_ResetsAMemberWhoHadNone(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	svc := teamMemberCapacityAdoptionFake(work, nil, nil)

	created := teamMemberCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	assert.Equal(t, map[string]float32{"Testing": 5}, svc.activities())

	deleted := teamMemberCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	assert.Empty(t, svc.activities())
	require.NotNil(t, svc.live.Activities)
	teamMemberCapacityTestAssertNoActivities(t, *svc.live.Activities)
}

// The service never shows the write: the resource stays in state with its record, so
// destroying it still restores the prior capacity.
func TestTeamMemberCapacityResource_Create_KeepsStateAndRecordWhenReadBackFails(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	gomock.InOrder(
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(teamMemberCapacityTestAPI(map[string]float32{"Development": 3}), nil),
		work.EXPECT().UpdateCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(teamMemberCapacityTestAPI(map[string]float32{"Development": 3}), nil),
		work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable")),
	)
	created := teamMemberCapacityAdoptionCreate(t, r)
	require.True(t, created.Diagnostics.HasError())
	require.False(t, created.State.Raw.IsNull(), "the state must be kept so Terraform tracks the resource")
	assert.True(t, created.State.Raw.IsFullyKnown())

	svc := teamMemberCapacityAdoptionFake(work, teamMemberCapacityTestAPI(map[string]float32{"Testing": 5}), nil)
	deleted := teamMemberCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	assert.Equal(t, map[string]float32{"Development": 3}, svc.activities())
}

func TestTeamMemberCapacityResource_Create_ReportsAnIterationThatDoesNotExist(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	work.EXPECT().GetCapacityWithIdentityRef(gomock.Any(), gomock.Any()).Return(nil,
		teamMemberCapacityTestWrapped(http.StatusNotFound, "not found", ""))
	created := teamMemberCapacityAdoptionCreate(t, r)
	require.True(t, created.Diagnostics.HasError())
	assert.Contains(t, created.Diagnostics.Errors()[0].Summary(), "Iteration not found")
	assert.True(t, created.State.Raw.IsNull())
}

func TestTeamMemberCapacityResource_Delete_ReportsTheServiceRefusingTheRecordedCapacity(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	teamMemberCapacityAdoptionFake(work, teamMemberCapacityTestAPI(map[string]float32{"Development": 3}), func(n int) error {
		if n == 2 {
			return teamMemberCapacityTestWrapped(http.StatusForbidden, "VS403: the member left the team", "")
		}
		return nil
	})
	created := teamMemberCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	deleted := teamMemberCapacityAdoptionDelete(t, r, created)
	require.True(t, deleted.Diagnostics.HasError())
	assert.Contains(t, deleted.Diagnostics.Errors()[0].Detail(), "VS403: the member left the team")
}

func TestTeamMemberCapacityResource_Delete_ImportedResourceLeavesTheCapacity(t *testing.T) {
	r, _ := teamMemberCapacityTestNewResource(t) // no expectation: any call fails the test
	deleted := teamMemberCapacityAdoptionDelete(t, r, nil)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

func TestTeamMemberCapacityResource_Delete_AGoneIterationIsDone(t *testing.T) {
	r, work := teamMemberCapacityTestNewResource(t)
	teamMemberCapacityAdoptionFake(work, nil, func(n int) error {
		if n == 2 {
			return teamMemberCapacityTestWrapped(http.StatusNotFound, "not found", "")
		}
		return nil
	})
	created := teamMemberCapacityAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	deleted := teamMemberCapacityAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

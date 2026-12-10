//go:build all || graph

package graph

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// sequencedGroup serves the groups in order and then the last one forever. It
// counts the reads so a test can prove the loop kept reading.
type sequencedGroup struct {
	seq   []*graph.GraphGroup
	reads int
}

func (s *sequencedGroup) next() *graph.GraphGroup {
	i := s.reads
	s.reads++
	if i >= len(s.seq) {
		i = len(s.seq) - 1
	}
	return s.seq[i]
}

func repeatGroup(g *graph.GraphGroup, n int) []*graph.GraphGroup {
	out := make([]*graph.GraphGroup, n)
	for i := range out {
		out[i] = g
	}
	return out
}

func runUpdateCtx(ctx context.Context, t *testing.T, r *GroupResource, plan, state groupResourceModel) *resource.UpdateResponse {
	t.Helper()
	s := groupSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: groupRaw(t, state)}}
	r.Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: groupRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: groupRaw(t, state)},
	}, resp)
	return resp
}

func renamePlan() (groupResourceModel, groupResourceModel) {
	state := existingState()
	plan := updatePlanFrom(state)
	plan.DisplayName = types.StringValue("renamed")
	return plan, state
}

func expectCreateByName(mock *azdosdkmocks.MockGraphClient, created *graph.GraphGroup) {
	mock.EXPECT().CreateGroupVsts(gomock.Any(), gomock.Any()).Return(created, nil)
}

func TestGroupResource_Update_StaleReadThenFreshHoldsTheWrittenName(t *testing.T) {
	r, mock := newGroupResource(t)
	plan, state := renamePlan()
	src := &sequencedGroup{seq: append(repeatGroup(apiGroup("g", "d"), 3), apiGroup("renamed", "d"))}
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(apiGroup("renamed", "d"), nil)
	expectReadFunc(mock, src.next, nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed", got.DisplayName.ValueString(), "state holds the written name, not the stale read")
	assert.Equal(t, 3+groupConvergeStable, src.reads, "three stale reads, then the stable run")
}

func TestGroupResource_Update_AlternatingReadsNeedAnUnbrokenRun(t *testing.T) {
	r, mock := newGroupResource(t)
	plan, state := renamePlan()
	oldG, newG := apiGroup("g", "d"), apiGroup("renamed", "d")
	// new, old, new, old, new, then new for good: the service lagging behind a write.
	src := &sequencedGroup{seq: []*graph.GraphGroup{newG, oldG, newG, oldG, newG, newG}}
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(newG, nil)
	expectReadFunc(mock, src.next, nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed", got.DisplayName.ValueString())
	// The last stale read is the fourth; five matching reads must follow it.
	assert.GreaterOrEqual(t, src.reads, 4+groupConvergeStable)
}

func TestGroupResource_Update_StaleDescriptionConverges(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	plan := updatePlanFrom(state)
	plan.Description = types.StringValue("changed")
	src := &sequencedGroup{seq: append(repeatGroup(apiGroup("g", "d"), 2), apiGroup("g", "changed"))}
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(apiGroup("g", "changed"), nil)
	expectReadFunc(mock, src.next, nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "changed", got.Description.ValueString())
}

func TestGroupResource_Create_StaleReadThenFreshHoldsTheWrittenValues(t *testing.T) {
	r, mock := newGroupResource(t)
	plan := createPlan()
	plan.DisplayName = types.StringValue("created")
	plan.Description = types.StringValue("fresh")
	src := &sequencedGroup{seq: append(repeatGroup(apiGroup("", ""), 2), apiGroup("created", "fresh"))}
	expectCreateByName(mock, apiGroup("created", "fresh"))
	expectReadFunc(mock, src.next, nil, nil)

	resp := runCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "created", got.DisplayName.ValueString())
	assert.Equal(t, "fresh", got.Description.ValueString())
}

func TestGroupResource_Update_NeverConvergingTimesOutWithAClearError(t *testing.T) {
	r, mock := newGroupResource(t)
	groupConvergeTimeout = 50 * time.Millisecond
	plan, state := renamePlan()
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(apiGroup("renamed", "d"), nil)
	expectRead(mock, apiGroup("g", "d"), nil, nil)

	resp := runUpdate(t, r, plan, state)
	require.True(t, resp.Diagnostics.HasError())
	errs := resp.Diagnostics.Errors()
	require.Len(t, errs, 1)
	assert.Equal(t, "Group write did not converge", errs[0].Summary())
	assert.Contains(t, errs[0].Detail(), testGroupDescriptor)
	assert.Contains(t, errs[0].Detail(), "display_name")
	assert.Contains(t, errs[0].Detail(), "50ms")
}

func TestGroupResource_Create_NeverConvergingKeepsTheGroupInStateAndErrors(t *testing.T) {
	r, mock := newGroupResource(t)
	groupConvergeTimeout = 50 * time.Millisecond
	plan := createPlan()
	plan.DisplayName = types.StringValue("created")
	expectCreateByName(mock, apiGroup("created", "d"))
	expectRead(mock, apiGroup("stale", "d"), nil, nil)

	resp := runCreate(t, r, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Group write did not converge", resp.Diagnostics.Errors()[0].Summary())
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testGroupDescriptor, got.Descriptor.ValueString(), "the created group is kept so it is not orphaned")
}

func TestGroupResource_Update_CancelledContextStopsWaiting(t *testing.T) {
	r, mock := newGroupResource(t)
	groupConvergeInterval, groupConvergeTimeout = time.Hour, time.Hour
	plan, state := renamePlan()
	mock.EXPECT().UpdateGroup(gomock.Any(), gomock.Any()).Return(apiGroup("renamed", "d"), nil)
	expectRead(mock, apiGroup("g", "d"), nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan *resource.UpdateResponse, 1)
	go func() { done <- runUpdateCtx(ctx, t, r, plan, state) }()
	select {
	case resp := <-done:
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Group write was cancelled before it converged", resp.Diagnostics.Errors()[0].Summary())
	case <-time.After(10 * time.Second):
		t.Fatal("a cancelled apply must not wait for the convergence timeout")
	}
}

func groupMatchesPlan(plan, got groupResourceModel, descriptionCleared bool) bool {
	return groupMismatch(plan, got, descriptionCleared) == ""
}

// TestGroupResource_Update_RemovedParentStillListedIsWaitedOut holds that a removed parent is waited
// out: the service answered the removal, then listed the parent for a few more reads, and the apply
// returned only once it stopped, so a read of the parents right after the apply cannot find it.
func TestGroupResource_Update_RemovedParentStillListedIsWaitedOut(t *testing.T) {
	r, mock := newGroupResource(t)
	state := existingState()
	state.MemberOf = strSet(testParent1)
	plan := updatePlanFrom(state)
	plan.MemberOf = strSet(testParent2)

	mock.EXPECT().AddMembership(gomock.Any(), gomock.Any()).Return(&graph.GraphMembership{}, nil)
	mock.EXPECT().RemoveMembership(gomock.Any(), gomock.Any()).Return(nil)
	mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(apiGroup("g", "d"), nil).AnyTimes()
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
	upReads := 0
	mock.EXPECT().ListMemberships(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListMembershipsArgs) (*[]graph.GraphMembership, error) {
			out := []graph.GraphMembership{}
			if *args.Direction == graph.GraphTraversalDirectionValues.Up {
				upReads++
				out = append(out, graph.GraphMembership{ContainerDescriptor: &[]string{testParent2}[0]})
				if upReads <= 3 {
					out = append(out, graph.GraphMembership{ContainerDescriptor: &[]string{testParent1}[0]})
				}
			}
			return &out, nil
		},
	).AnyTimes()

	resp := runUpdate(t, r, plan, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.GreaterOrEqual(t, upReads, 3+groupConvergeStable, "three reads still list the removed parent, then the stable run")
	var got groupResourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.MemberOf.Equal(strSet(testParent2)))
}

// TestGroupResource_Update_RemovedParentNeverGoneTimesOutWithAClearError holds that a parent that is
// still listed when the wait ends is an error naming the group and the parent, not a silent success.
func TestGroupResource_Update_RemovedParentNeverGoneTimesOutWithAClearError(t *testing.T) {
	r, mock := newGroupResource(t)
	groupConvergeTimeout = 50 * time.Millisecond
	state := existingState()
	state.MemberOf = strSet(testParent1)
	plan := updatePlanFrom(state)
	plan.MemberOf = types.SetNull(types.StringType)

	mock.EXPECT().RemoveMembership(gomock.Any(), gomock.Any()).Return(nil)
	expectRead(mock, apiGroup("g", "d"), nil, []string{testParent1})

	resp := runUpdate(t, r, plan, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), testParent1)
}

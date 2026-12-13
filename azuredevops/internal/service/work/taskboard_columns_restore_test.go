//go:build all || work

package work

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// taskboardColumnsTestService is the service: the taskboard columns of one
// team, replaced whole by a PUT.
type taskboardColumnsTestService struct {
	mu     sync.Mutex
	live   []azwork.TaskboardColumn
	before []azwork.TaskboardColumn
	stale  bool
	putErr error
	puts   int
}

func (s *taskboardColumnsTestService) read() *azwork.TaskboardColumns {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.live
	if s.stale && s.before != nil {
		src = s.before
	}
	cols := append([]azwork.TaskboardColumn(nil), src...)
	custom := true
	return &azwork.TaskboardColumns{Columns: &cols, IsCustomized: &custom}
}

func (s *taskboardColumnsTestService) put(in []azwork.UpdateTaskboardColumn) (*azwork.TaskboardColumns, error) {
	s.mu.Lock()
	if s.putErr != nil {
		defer s.mu.Unlock()
		return nil, s.putErr
	}
	known := map[uuid.UUID]bool{}
	for _, c := range s.live {
		if c.Id != nil {
			known[*c.Id] = true
		}
	}
	for _, c := range in {
		// The service refuses the id of a column it no longer has: a column it
		// does not know is sent without an id.
		if c.Id != nil && !known[*c.Id] {
			defer s.mu.Unlock()
			return nil, taskboardColumnsTestWrapped(400, "Specified column with id '0' does not exist, if this is a new column do not pass the id.")
		}
	}
	s.puts++
	s.before = append([]azwork.TaskboardColumn(nil), s.live...)
	s.live = nil
	for i, c := range in {
		id := uuid.New()
		if c.Id != nil {
			id = *c.Id
		}
		order := i
		if c.Order != nil {
			order = *c.Order
		}
		col := azwork.TaskboardColumn{Id: &id, Name: c.Name, Order: &order}
		mappings := []azwork.ITaskboardColumnMapping{}
		if c.Mappings != nil {
			for _, m := range *c.Mappings {
				mappings = append(mappings, azwork.ITaskboardColumnMapping{WorkItemType: m.WorkItemType, State: m.State})
			}
		}
		col.Mappings = &mappings
		s.live = append(s.live, col)
	}
	s.mu.Unlock()
	return s.read(), nil
}

func (s *taskboardColumnsTestService) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, c := range s.live {
		out = append(out, *c.Name)
	}
	return out
}

func taskboardColumnsTestWire(t *testing.T, svc *taskboardColumnsTestService) *workAdoptionHarness {
	t.Helper()
	r, work := taskboardColumnsTestNewResource(t)
	taskboardColumnsPollTimeout = 50 * time.Millisecond
	work.EXPECT().GetColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, azwork.GetColumnsArgs) (*azwork.TaskboardColumns, error) { return svc.read(), nil },
	).AnyTimes()
	work.EXPECT().UpdateColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateColumnsArgs) (*azwork.TaskboardColumns, error) {
			return svc.put(*args.UpdateColumns)
		},
	).AnyTimes()
	return newWorkAdoptionHarness(t, "betterado_taskboard_columns", r.client, func() resource.Resource { return r })
}

func taskboardColumnsTestLive() []azwork.TaskboardColumn {
	return []azwork.TaskboardColumn{
		taskboardColumnsTestAPIColumn(taskboardColumnsTestToDo, "New", 0, taskboardColumnsTestTaskNew),
		taskboardColumnsTestAPIColumn(taskboardColumnsTestDone, "Finished", 1, taskboardColumnsTestTaskClosed),
	}
}

func TestTaskboardColumnsResource_Delete_PutsTheRecordedColumnsBackAndReadsThemBack(t *testing.T) {
	svc := &taskboardColumnsTestService{live: taskboardColumnsTestLive()}
	h := taskboardColumnsTestWire(t, svc)

	state, private, diags := h.create(context.Background(), taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...).Raw)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, []string{"To Do", "Done"}, svc.names())

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"New", "Finished"}, svc.names(), "the columns the taskboard had are back, not the process defaults")
	// The write replaced the recorded columns, so their ids are gone: the service
	// makes new ones, and a restore that sent the old ids would be refused.
	assert.Equal(t, 2, svc.puts, "one write for the create, one for the restore")
}

func TestTaskboardColumnsResource_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	svc := &taskboardColumnsTestService{live: taskboardColumnsTestLive()}
	h := taskboardColumnsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.putErr = taskboardColumnsTestWrapped(400, "Taskbacklog work item type 'Task' states are not mapped")
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.True(t, diags.HasError())
	text := diags[0].Summary() + diags[0].Detail()
	assert.Contains(t, text, "states are not mapped")
	assert.Contains(t, text, "taskboard columns of team")
	assert.Contains(t, text, "Finished", "the error names the columns that could not be restored")
}

func TestTaskboardColumnsResource_Delete_ImportedResourceLeavesTheColumns(t *testing.T) {
	svc := &taskboardColumnsTestService{live: taskboardColumnsTestLive()}
	h := taskboardColumnsTestWire(t, svc)

	diags := h.destroy(context.Background(), taskboardColumnsTestState(t).Raw, nil)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Zero(t, svc.puts, "an imported resource has no record: nothing is written")
	assert.Equal(t, []string{"New", "Finished"}, svc.names())
}

func TestTaskboardColumnsResource_Delete_TeamGoneIsNotAnError(t *testing.T) {
	svc := &taskboardColumnsTestService{live: taskboardColumnsTestLive()}
	h := taskboardColumnsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.putErr = taskboardColumnsTestWrapped(404, "team not found")
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestTaskboardColumnsResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	svc := &taskboardColumnsTestService{live: taskboardColumnsTestLive(), stale: true}
	h := taskboardColumnsTestWire(t, svc)

	state, private, diags := h.create(context.Background(), taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...).Raw)
	require.True(t, diags.HasError(), "the settle must fail")
	require.False(t, state.IsNull(), "the state is saved before the settle error is returned")
	require.NotEmpty(t, private, "the record of the prior columns is kept")

	svc.mu.Lock()
	svc.stale = false
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"New", "Finished"}, svc.names())
}

func TestTaskboardColumnsResource_Create_WriteRefusedKeepsNothing(t *testing.T) {
	svc := &taskboardColumnsTestService{live: taskboardColumnsTestLive(), putErr: errors.New("TF400: refused")}
	h := taskboardColumnsTestWire(t, svc)
	state, _, diags := h.create(context.Background(), taskboardColumnsTestPlan(t, taskboardColumnsTestTwoColumns()...).Raw)
	require.True(t, diags.HasError())
	assert.True(t, state.IsNull(), "a write the service refused changed nothing: nothing is tracked")
}

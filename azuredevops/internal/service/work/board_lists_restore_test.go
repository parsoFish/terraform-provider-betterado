//go:build all || work

package work

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// boardRowsTestService is the service: the swimlanes of one board, replaced
// whole by a PUT.
type boardRowsTestService struct {
	mu     sync.Mutex
	live   []azwork.BoardRow
	before []azwork.BoardRow
	stale  bool // reads keep showing the lanes the board had before the last write
	putErr error
	puts   int
}

func (s *boardRowsTestService) read() *[]azwork.BoardRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.live
	if s.stale && s.before != nil {
		src = s.before
	}
	out := append([]azwork.BoardRow(nil), src...)
	return &out
}

func (s *boardRowsTestService) put(in []azwork.BoardRow) (*[]azwork.BoardRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.putErr != nil {
		return nil, s.putErr
	}
	held := map[uuid.UUID]bool{}
	for _, r := range s.live {
		if r.Id != nil {
			held[*r.Id] = true
		}
	}
	for _, r := range in {
		// The service refuses the id of a lane it no longer holds.
		if r.Id != nil && !held[*r.Id] {
			return nil, errors.New("TF400: the swimlane with id " + r.Id.String() + " does not exist, if this is a new lane do not pass the id")
		}
	}
	s.puts++
	s.before = append([]azwork.BoardRow(nil), s.live...)
	s.live = nil
	for _, row := range in {
		if row.Id == nil {
			id := uuid.New()
			row.Id = &id
		}
		s.live = append(s.live, row)
	}
	out := append([]azwork.BoardRow(nil), s.live...)
	if s.stale {
		out = append([]azwork.BoardRow(nil), s.before...)
	}
	return &out, nil
}

func (s *boardRowsTestService) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, r := range s.live {
		out = append(out, boardRowsDerefString(r.Name))
	}
	return out
}

func boardRowsTestWire(t *testing.T, svc *boardRowsTestService) (*BoardRowsResource, *workAdoptionHarness) {
	t.Helper()
	boardRowsTestSettleFast(t)
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardRows(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, azwork.GetBoardRowsArgs) (*[]azwork.BoardRow, error) { return svc.read(), nil },
	).AnyTimes()
	mock.EXPECT().UpdateBoardRows(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateBoardRowsArgs) (*[]azwork.BoardRow, error) {
			return svc.put(*args.BoardRows)
		},
	).AnyTimes()
	r := boardRowsTestResource(mock)
	return r, newWorkAdoptionHarness(t, "betterado_board_rows", r.client, func() resource.Resource { return r })
}

func boardRowsTestLive() []azwork.BoardRow {
	return []azwork.BoardRow{boardRowsTestRow(uuid.UUID{}, "", ""), boardRowsTestRow(uuid.MustParse(boardRowsTestLaneA), "Old lane", "#00ff00")}
}

func TestBoardRowsResource_Delete_PutsTheRecordedLanesBackAndReadsThemBack(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive()}
	_, h := boardRowsTestWire(t, svc)

	state, private, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, []string{"", "Expedite"}, svc.names())

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"", "Old lane"}, svc.names(), "the lanes the board had are back, not just the default lane")
	assert.Equal(t, uuid.UUID{}, *svc.live[0].Id, "the default lane keeps its identity")
	assert.Equal(t, 2, svc.puts, "one write for the create, one for the restore; a lane the board no longer holds is re-created without its old id")
}

func TestBoardRowsResource_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive()}
	_, h := boardRowsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.putErr = errors.New("TF401: the lane Old lane cannot be restored")
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.True(t, diags.HasError())
	text := diags[0].Summary() + diags[0].Detail()
	assert.Contains(t, text, "TF401: the lane Old lane cannot be restored")
	assert.Contains(t, text, "swimlanes of board")
}

func TestBoardRowsResource_Delete_ReadBackThatNeverShowsTheLanesIsAnError(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive()}
	_, h := boardRowsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.stale = true
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.True(t, diags.HasError(), "a restore the service does not show must not pass silently")
	assert.Contains(t, diags[0].Detail(), "could not be put back")
}

func TestBoardRowsResource_Delete_ImportedResourceLeavesTheLanes(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive()}
	_, h := boardRowsTestWire(t, svc)
	stateModel := boardRowsTestModel(boardRowsTestPrior())
	stateModel.ID = types.StringValue(boardRowsID(boardRowsTestProject, boardRowsTestTeam, boardRowsTestBoard))

	diags := h.destroy(context.Background(), boardRowsTestState(t, stateModel).Raw, nil)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Zero(t, svc.puts, "an imported resource has no record: nothing is written")
	assert.Equal(t, []string{"", "Old lane"}, svc.names())
}

func TestBoardRowsResource_Delete_BoardGoneIsNotAnError(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive()}
	_, h := boardRowsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.putErr = boardRowsTestNotFound()
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
}

// The write is accepted but the reads never show it: Create fails, yet the
// resource is tracked and the record of the prior lanes survives.
func TestBoardRowsResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive(), stale: true}
	_, h := boardRowsTestWire(t, svc)

	state, private, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.True(t, diags.HasError(), "the settle must fail")
	require.False(t, state.IsNull(), "the state is saved before the settle error is returned")
	require.NotEmpty(t, private, "the record of the prior lanes is kept")

	svc.mu.Lock()
	svc.stale = false
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"", "Old lane"}, svc.names())
}

func TestBoardRowsResource_Create_WriteRefusedKeepsNothing(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive(), putErr: errors.New("TF401: refused")}
	_, h := boardRowsTestWire(t, svc)
	state, _, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.True(t, diags.HasError())
	assert.True(t, state.IsNull(), "a write the service refused changed nothing: nothing is tracked")
}

// boardColumnsTestService is the service: the columns of one board, replaced
// whole by a PUT.
type boardColumnsTestService struct {
	mu     sync.Mutex
	live   []azwork.BoardColumn
	before []azwork.BoardColumn
	stale  bool
	putErr error
	puts   int
}

func (s *boardColumnsTestService) read() *[]azwork.BoardColumn {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.live
	if s.stale && s.before != nil {
		src = s.before
	}
	out := append([]azwork.BoardColumn(nil), src...)
	return &out
}

func (s *boardColumnsTestService) put(in []azwork.BoardColumn) (*[]azwork.BoardColumn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.putErr != nil {
		return nil, s.putErr
	}
	held := map[uuid.UUID]bool{}
	for _, c := range s.live {
		if c.Id != nil {
			held[*c.Id] = true
		}
	}
	for _, c := range in {
		// The service refuses the id of a column it no longer holds.
		if c.Id != nil && !held[*c.Id] {
			return nil, errors.New("TF400: the column with id " + c.Id.String() + " does not exist, if this is a new column do not pass the id")
		}
	}
	s.puts++
	s.before = append([]azwork.BoardColumn(nil), s.live...)
	s.live = nil
	for _, col := range in {
		if col.Id == nil {
			id := uuid.New()
			col.Id = &id
		}
		s.live = append(s.live, col)
	}
	out := append([]azwork.BoardColumn(nil), s.live...)
	if s.stale {
		out = append([]azwork.BoardColumn(nil), s.before...)
	}
	return &out, nil
}

func (s *boardColumnsTestService) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, c := range s.live {
		out = append(out, boardColumnsDerefString(c.Name))
	}
	return out
}

func boardColumnsTestWire(t *testing.T, svc *boardColumnsTestService) (*BoardColumnsResource, *workAdoptionHarness) {
	t.Helper()
	boardColumnsTestSettleFast(t)
	mock := azdosdkmocks.NewMockWorkClient(gomock.NewController(t))
	mock.EXPECT().GetBoardColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, azwork.GetBoardColumnsArgs) (*[]azwork.BoardColumn, error) {
			return svc.read(), nil
		},
	).AnyTimes()
	mock.EXPECT().UpdateBoardColumns(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args azwork.UpdateBoardColumnsArgs) (*[]azwork.BoardColumn, error) {
			return svc.put(*args.BoardColumns)
		},
	).AnyTimes()
	r := boardColumnsTestResource(mock)
	return r, newWorkAdoptionHarness(t, "betterado_board_columns", r.client, func() resource.Resource { return r })
}

func TestBoardColumnsResource_Delete_PutsTheRecordedColumnsBackAndReadsThemBack(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Active", "Closed")}
	_, h := boardColumnsTestWire(t, svc)

	state, private, diags := h.create(context.Background(), boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))).Raw)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, []string{"Backlog", "Done"}, svc.names())

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"New", "Active", "Closed"}, svc.names(), "the columns the board had are back")
}

func TestBoardColumnsResource_Delete_NamesWhatCouldNotBeRestored(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Active", "Closed")}
	_, h := boardColumnsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.putErr = errors.New("TF400: column Done still holds work items")
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.True(t, diags.HasError())
	text := diags[0].Summary() + diags[0].Detail()
	assert.Contains(t, text, "TF400: column Done still holds work items", "the API's message is returned")
	assert.Contains(t, text, `"New"`, "the error names the columns that could not be restored")
	assert.Contains(t, text, "columns of board")
}

func TestBoardColumnsResource_Delete_ImportedResourceLeavesTheColumns(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Closed")}
	_, h := boardColumnsTestWire(t, svc)
	m := boardColumnsTestModel(boardColumnsTestPlanned(t))

	diags := h.destroy(context.Background(), boardColumnsTestState(t, m).Raw, nil)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Zero(t, svc.puts, "an imported resource has no record: nothing is written")
	assert.Equal(t, []string{"New", "Closed"}, svc.names())
}

func TestBoardColumnsResource_Delete_BoardGoneIsNotAnError(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Closed")}
	_, h := boardColumnsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	svc.mu.Lock()
	svc.putErr = boardColumnsTestNotFound()
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestBoardColumnsResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Active", "Closed"), stale: true}
	_, h := boardColumnsTestWire(t, svc)

	state, private, diags := h.create(context.Background(), boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))).Raw)
	require.True(t, diags.HasError(), "the settle must fail")
	require.False(t, state.IsNull(), "the state is saved before the settle error is returned")
	require.NotEmpty(t, private, "the record of the prior columns is kept")

	svc.mu.Lock()
	svc.stale = false
	svc.mu.Unlock()
	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"New", "Active", "Closed"}, svc.names())
}

func TestBoardColumnsResource_Create_WriteRefusedKeepsNothing(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Closed"), putErr: errors.New("TF400: refused")}
	_, h := boardColumnsTestWire(t, svc)
	state, _, diags := h.create(context.Background(), boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))).Raw)
	require.True(t, diags.HasError())
	assert.True(t, state.IsNull(), "a write the service refused changed nothing: nothing is tracked")
}

// A lane the configuration removed in a later step is gone from the board, and so
// is its id: the restore must re-create it without the old id.
func TestBoardRowsResource_Delete_ReCreatesALaneWhoseIDTheBoardNoLongerHolds(t *testing.T) {
	svc := &boardRowsTestService{live: boardRowsTestLive()}
	_, h := boardRowsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardRowsTestPlan(t, boardRowsTestModel(boardRowsTestPlanned())).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	// A later write replaced the lanes with new ones (the service makes new ids).
	svc.mu.Lock()
	fresh := uuid.New()
	svc.live = []azwork.BoardRow{boardRowsTestRow(uuid.UUID{}, "", ""), boardRowsTestRow(fresh, "Other", "#0000ff")}
	svc.mu.Unlock()

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"", "Old lane"}, svc.names(), "the recorded lane is back")
	assert.NotEqual(t, boardRowsTestLaneA, svc.live[1].Id.String(), "it was re-created with a new id")
}

func TestBoardColumnsResource_Delete_ReCreatesAColumnWhoseIDTheBoardNoLongerHolds(t *testing.T) {
	svc := &boardColumnsTestService{live: *boardColumnsTestWritten("New", "Active", "Closed")}
	_, h := boardColumnsTestWire(t, svc)
	state, private, diags := h.create(context.Background(), boardColumnsTestPlan(t, boardColumnsTestModel(boardColumnsTestPlanned(t))).Raw)
	require.False(t, diags.HasError(), "%v", diags)

	// A later write removed a column the board had before: its id is gone.
	svc.mu.Lock()
	svc.live = svc.live[:1]
	svc.mu.Unlock()

	diags = h.destroy(context.Background(), state, private)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, []string{"New", "Active", "Closed"}, svc.names())
}

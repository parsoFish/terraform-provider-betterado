//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// boardCardSettingsTestCreateAnyway applies a create and returns what the provider
// answered even when it also returned an error: the state and private state Terraform
// would save for the tainted resource.
func boardCardSettingsTestCreateAnyway(t *testing.T, h *boardCardSettingsHarness, config tftypes.Value) (tftypes.Value, []byte, []*tfprotov6.Diagnostic) {
	t.Helper()
	ctx := context.Background()
	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: boardCardSettingsTestTypeName, PriorState: h.dyn(h.null()), ProposedNewState: h.dyn(config),
		Config: h.dyn(config),
	})
	require.NoError(t, err)
	require.Empty(t, plan.Diagnostics)
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: boardCardSettingsTestTypeName, PriorState: h.dyn(h.null()), PlannedState: plan.PlannedState,
		Config: h.dyn(config), PlannedPrivate: plan.PlannedPrivate,
	})
	require.NoError(t, err)
	state := h.null()
	if applied.NewState != nil {
		state, err = applied.NewState.Unmarshal(h.objType)
		require.NoError(t, err)
	}
	return state, applied.Private, applied.Diagnostics
}

// The write is accepted but the reads never show it: Create fails, yet the
// resource is tracked and the record of the prior fields survives, so a destroy
// puts them back.
func TestBoardCardSettingsResource_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	original := boardCardSettingsTestCopy(h.fake.current)
	h.fake.staleOn = 1 << 20

	state, private, diags := boardCardSettingsTestCreateAnyway(t, h, h.config(boardCardSettingsTestFirst))
	require.NotEmpty(t, diags, "the settle must fail")
	require.False(t, state.IsNull(), "the state is saved before the settle error is returned")
	require.NotEmpty(t, private, "the record of the prior fields is kept")

	h.fake.mu.Lock()
	h.fake.staleNow = 0
	h.fake.staleOn = 0
	h.fake.mu.Unlock()
	require.Empty(t, h.destroy(state, private))
	assert.Equal(t, original, h.fake.current)
}

func TestBoardCardSettingsResource_Create_WriteRefusedKeepsNothing(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	h.fake.putErr = boardCardSettingsTestHTTPError(400)

	state, _, diags := boardCardSettingsTestCreateAnyway(t, h, h.config(boardCardSettingsTestFirst))
	require.NotEmpty(t, diags)
	assert.True(t, state.IsNull(), "a write the service refused changed nothing: nothing is tracked")
}

// A restore the service accepts but never shows is an error, not a silent pass.
func TestBoardCardSettingsResource_Delete_ReadBackThatNeverShowsTheFieldsIsAnError(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags, boardCardSettingsTestDiagText(diags))

	h.fake.mu.Lock()
	h.fake.staleOn = 1 << 20
	h.fake.mu.Unlock()
	ddiags := h.destroy(state, private)
	require.NotEmpty(t, ddiags)
	assert.Contains(t, boardCardSettingsTestDiagText(ddiags), "could not be put back")
}

func TestBoardCardSettingsResource_Delete_RefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	t.Parallel()
	h := newBoardCardSettingsHarness(t)
	state, private, diags := h.apply(h.null(), nil, h.config(boardCardSettingsTestFirst))
	require.Empty(t, diags, boardCardSettingsTestDiagText(diags))

	h.fake.mu.Lock()
	h.fake.putErr = boardCardSettingsTestHTTPError(400)
	h.fake.mu.Unlock()
	ddiags := h.destroy(state, private)
	require.NotEmpty(t, ddiags)
	assert.Contains(t, boardCardSettingsTestDiagText(ddiags), "card settings of board")
}

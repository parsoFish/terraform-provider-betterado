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

// teamSettingsAdoptionApplyKeeping applies a create like harness.apply but returns the
// state and private data the provider answered even when it also reported an error:
// Terraform saves both (the resource is tainted).
func teamSettingsAdoptionApplyKeeping(h *teamSettingsHarness, config tftypes.Value) (tftypes.Value, []byte, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	ctx := context.Background()
	prior := h.null()
	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: teamSettingsTestTypeName, PriorState: h.dyn(prior), ProposedNewState: h.dyn(h.proposedNew(prior, config)),
		Config: h.dyn(config),
	})
	require.NoError(h.t, err)
	require.Empty(h.t, plan.Diagnostics)
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: teamSettingsTestTypeName, PriorState: h.dyn(prior), PlannedState: plan.PlannedState,
		Config: h.dyn(config), PlannedPrivate: plan.PlannedPrivate,
	})
	require.NoError(h.t, err)
	if applied.NewState == nil {
		return h.null(), applied.Private, applied.Diagnostics
	}
	state, err := applied.NewState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	return state, applied.Private, applied.Diagnostics
}

// The service never shows the write. The error must not lose the record: the state is
// kept (tainted), and destroying it puts the original settings back.
func TestTeamSettingsCreate_AFailedSettleKeepsTheStateAndTheRecord(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)
	original := teamSettingsCopy(h.fake.current)
	h.fake.staleOn = 1 << 20

	cfg := h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")})
	state, private, diags := teamSettingsAdoptionApplyKeeping(h, cfg)

	require.NotEmpty(t, diags)
	assert.False(t, state.IsNull(), "the state is saved so Terraform tracks the resource")
	assert.True(t, state.IsFullyKnown())
	assert.NotEmpty(t, private, "the record of the prior settings survives the error")
	require.NotEqual(t, *original.BugsBehavior, *h.fake.current.BugsBehavior, "the write was accepted")

	h.fake.staleLeft, h.fake.staleOn = 0, 0
	require.Empty(t, h.destroy(state, private))
	assert.Equal(t, *original.BugsBehavior, *h.fake.current.BugsBehavior)
}

// The restore is confirmed by a read: a service that keeps showing the changed value is
// an error that names the setting, not a silent success.
func TestTeamSettingsDelete_ARestoreTheServiceDoesNotShowIsAnError(t *testing.T) {
	t.Parallel()
	h := newTeamSettingsHarness(t)

	state, private, diags := h.apply(h.null(), nil, h.config(map[string]tftypes.Value{"bugs_behavior": teamSettingsStrVal("off")}))
	require.Empty(t, diags, teamSettingsDiagSummaries(diags))

	h.fake.staleOn = 1 << 20 // every read after the restore still shows the changed value
	h.fake.lagging.BugsBehavior = h.fake.current.BugsBehavior
	got := h.destroy(state, private)

	require.NotEmpty(t, got)
	assert.Contains(t, got[0].Summary, "settings of team")
	assert.Contains(t, got[0].Detail, "could not be put back")
}

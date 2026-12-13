//go:build all || build

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A write the service accepted but whose confirming reads never show it must not lose the
// record of the prior settings: state is saved (tainted) with the private record.
func TestBuildSettingsResource_CreateKeepsStateAndRecordWhenTheReadBackFails(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil).AnyTimes()
	env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil)

	resp, _ := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15)))
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state must be saved once the write was accepted")
	assert.True(t, resp.State.Raw.IsFullyKnown(), "no unknown value may be saved")
	raw, diags := resp.Private.GetKey(context.Background(), buildSettingsPriorKey)
	require.False(t, diags.HasError())
	assert.NotEmpty(t, raw, "the record of the prior settings survives")
}

// A write the service refused changed nothing: nothing is tracked.
func TestBuildSettingsResource_CreateTracksNothingWhenTheWriteIsRefused(t *testing.T) {
	build04FastSettingsPolling(t)
	env := build04NewEnv(t)
	env.mock.EXPECT().GetBuildSettings(gomock.Any(), gomock.Any()).Return(build04Settings(10, 30), nil)
	env.mock.EXPECT().UpdateBuildSettings(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)

	resp, _ := build04SettingsCreate(t, env, build04SettingsPlan(t, types.StringValue("proj"), types.Int64Value(15)))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

// The same for the retention settings: a read-back that never shows the write keeps the
// resource in state with its private record.
func TestBuildRetentionSettingsResource_CreateKeepsStateAndRecordWhenTheReadBackFails(t *testing.T) {
	build03FastRetentionPolling(t)
	env := build03NewEnv(t)
	env.mock.EXPECT().GetRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil).AnyTimes()
	env.mock.EXPECT().UpdateRetentionSettings(gomock.Any(), gomock.Any()).Return(build03Settings(30, 30, 10, 3), nil)

	resp, _ := build03SettingsCreate(t, env, build03SettingsModel("proj", types.Int64Value(45)))
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state must be saved once the write was accepted")
	assert.True(t, resp.State.Raw.IsFullyKnown(), "no unknown value may be saved")
	raw, diags := resp.Private.GetKey(context.Background(), buildRetentionPriorKey)
	require.False(t, diags.HasError())
	assert.NotEmpty(t, raw, "the record of the prior values survives")
}

//go:build all || testplan

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/testflakysettings"
)

// The write was accepted but the first read after it fails, so no reading came back. The
// settings are changed all the same: the resource must be tracked, with its record.
func TestUnitTestResultRetentionSettings_Create_ReadBackFailureAfterTheWriteStillTracksTheResource(t *testing.T) {
	testResultRetentionFastSettle(t)
	r, mock := testResultRetentionTestResource(t)
	private := testResultRetentionFakePrivate{}
	gomock.InOrder(
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(30, 365), nil),
		mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(20, 365), nil),
		mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("unavailable")),
	)
	plan := testResultRetentionOpenPlan()
	plan.AutomatedResultsRetentionDuration = types.Int64Value(20)

	diags, wrote := r.createSettings(context.Background(), &plan, private)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "unavailable")
	assert.True(t, wrote, "the write was accepted: the resource must be stored, tainted")
	assert.NotEmpty(t, private[testResultRetentionOriginalKey])
}

// A write the service refused changed nothing: nothing is tracked.
func TestUnitTestResultRetentionSettings_Create_RefusedWriteTracksNothing(t *testing.T) {
	r, mock := testResultRetentionTestResource(t)
	mock.EXPECT().GetResultRetentionSettings(gomock.Any(), gomock.Any()).Return(testResultRetentionServed(30, 365), nil)
	mock.EXPECT().UpdateResultRetentionSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	plan := testResultRetentionOpenPlan()
	diags, wrote := r.createSettings(context.Background(), &plan, testResultRetentionFakePrivate{})
	require.True(t, diags.HasError())
	assert.False(t, wrote)
}

func TestUnitTestFlakySettings_Create_ReadBackFailureAfterTheWriteStillTracksTheResource(t *testing.T) {
	testFlakySettingsFastSettle(t)
	original := testFlakySettingsServed(true, false, "system")
	fake := &testFlakySettingsFake{reads: []*testflakysettings.FlakySettings{original}}
	r := testFlakySettingsTestResource(fake)
	private := testResultRetentionFakePrivate{}

	// The record read succeeds; every read after the write fails.
	failing := &testFlakySettingsFailAfter{testFlakySettingsFake: fake, failFrom: 1}
	r.client.TestFlakySettingsClient = failing

	plan := testFlakySettingsOpenPlan()
	plan.ManualMarkUnmarkFlaky = types.BoolValue(true)
	diags, wrote := r.createSettings(context.Background(), &plan, private)
	require.True(t, diags.HasError())
	assert.True(t, wrote, "the write was accepted: the resource must be stored, tainted")
	assert.NotEmpty(t, private[testFlakySettingsOriginalKey])
}

// testFlakySettingsFailAfter fails every read from the failFrom-th on.
type testFlakySettingsFailAfter struct {
	*testFlakySettingsFake
	failFrom, reads int
}

func (f *testFlakySettingsFailAfter) GetFlakySettings(ctx context.Context, project string) (*testflakysettings.FlakySettings, error) {
	f.reads++
	if f.reads > f.failFrom {
		return nil, errors.New("unavailable")
	}
	return f.testFlakySettingsFake.GetFlakySettings(ctx, project)
}

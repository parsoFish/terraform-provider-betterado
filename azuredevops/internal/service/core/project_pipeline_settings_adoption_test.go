//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The write was accepted but the very first read after it fails: no reading came back, yet the
// settings are changed. The resource must be tracked, with its record of the original settings.
func TestProjectPipelineSettings_Create_ReadBackFailureAfterTheWriteStillTracksTheResource(t *testing.T) {
	r, mock := projectPipelineSettingsTestResource(t)
	gomock.InOrder(
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(projectPipelineSettingsServed(false), nil),
		mock.EXPECT().UpdateBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, nil),
		mock.EXPECT().GetBuildGeneralSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("unavailable")),
	)
	plan := projectPipelineSettingsUnknownPlan()
	plan.BuildsEnabledForForks = types.BoolValue(true)
	private := projectPipelineSettingsFakePrivate{}

	diags, wrote := r.createSettings(context.Background(), &plan, private)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "unavailable")
	assert.True(t, wrote, "the write was accepted: the resource must be stored, tainted")
	assert.NotEmpty(t, private[projectPipelineSettingsOriginalKey], "the record of the original settings is kept")
	assert.False(t, plan.ID.IsUnknown(), "no unknown value may be stored")
}

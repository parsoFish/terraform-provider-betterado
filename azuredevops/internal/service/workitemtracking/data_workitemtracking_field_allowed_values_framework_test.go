//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func witFieldAllowedValuesConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"project_id":     witReadStrCfg(witReadTestProject),
		"work_item_type": witReadStrCfg("Bug"),
		"field_name":     witReadStrCfg("System.State"),
	}
}

func TestUnitFieldAllowedValuesDataSource_ReadsValues(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemTypeFieldWithReferences(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.GetWorkItemTypeFieldWithReferencesArgs) (*workitemtracking.WorkItemTypeFieldWithReferences, error) {
			assert.Equal(t, witReadTestProject, *args.Project)
			assert.Equal(t, "Bug", *args.Type)
			assert.Equal(t, "System.State", *args.Field)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtracking.WorkItemTypeFieldsExpandLevelValues.AllowedValues, *args.Expand)
			return &workitemtracking.WorkItemTypeFieldWithReferences{
				Name:           witReadStrPtr("State"),
				ReferenceName:  witReadStrPtr("System.State"),
				HelpText:       witReadStrPtr("the state"),
				AlwaysRequired: witReadBoolPtr(true),
				DefaultValue:   "New",
				AllowedValues:  &[]interface{}{"Active", "Closed", float64(3), "New"},
			}, nil
		},
	)
	ds := witReadConfigured(t, NewFieldAllowedValuesDataSource(), agg)

	resp, _ := witReadRun(t, ds, witFieldAllowedValuesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model witFieldAllowedValuesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, witReadTestProject+"/Bug/System.State", model.ID.ValueString())
	assert.Equal(t, "State", model.Name.ValueString())
	assert.Equal(t, "New", model.DefaultValue.ValueString())
	assert.Equal(t, "the state", model.HelpText.ValueString())
	assert.True(t, model.AlwaysRequired.ValueBool())
	assert.Equal(t, []string{"Active", "Closed", "3", "New"}, model.AllowedValues, "service order is kept, numbers become text")
}

func TestUnitFieldAllowedValuesDataSource_FreeFieldHasNoValues(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemTypeFieldWithReferences(gomock.Any(), gomock.Any()).Return(
		&workitemtracking.WorkItemTypeFieldWithReferences{ReferenceName: witReadStrPtr("System.Title")}, nil,
	)
	ds := witReadConfigured(t, NewFieldAllowedValuesDataSource(), agg)

	resp, _ := witReadRun(t, ds, witFieldAllowedValuesConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model witFieldAllowedValuesModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.AllowedValues)
	assert.Empty(t, model.AllowedValues)
	assert.Equal(t, "", model.DefaultValue.ValueString())
}

func TestUnitFieldAllowedValuesDataSource_NotFoundIsAnError(t *testing.T) {
	mock, agg := witReadMock(t)
	mock.EXPECT().GetWorkItemTypeFieldWithReferences(gomock.Any(), gomock.Any()).Return(nil, witReadNotFoundErr())
	ds := witReadConfigured(t, NewFieldAllowedValuesDataSource(), agg)

	resp, _ := witReadRun(t, ds, witFieldAllowedValuesConfig())
	require.True(t, resp.Diagnostics.HasError(), "a missing field is reported, never an empty result")
}

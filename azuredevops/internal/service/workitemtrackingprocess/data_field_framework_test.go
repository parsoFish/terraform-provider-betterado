//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func fieldDataTestSetStrings(t *testing.T, set types.Set) []string {
	t.Helper()
	require.False(t, set.IsNull(), "allowed_values must be known")
	require.False(t, set.IsUnknown(), "allowed_values must be known")
	out := []string{}
	for _, e := range set.Elements() {
		out = append(out, e.(types.String).ValueString())
	}
	return out
}

func fieldDataSourceConfig() map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        strCfg(testProcessID),
		"work_item_type_id": strCfg(fieldTestWitRefName),
		"field_id":          strCfg(fieldTestFieldRefName),
	}
}

func TestUnitFieldDataSource_ReadsAssignedField(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetWorkItemTypeFieldArgs) (*workitemtrackingprocess.ProcessWorkItemTypeField, error) {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			require.NotNil(t, args.WitRefName)
			assert.Equal(t, fieldTestWitRefName, *args.WitRefName)
			require.NotNil(t, args.FieldRefName)
			assert.Equal(t, fieldTestFieldRefName, *args.FieldRefName)
			require.NotNil(t, args.Expand)
			assert.Equal(t, workitemtrackingprocess.ProcessWorkItemTypeFieldsExpandLevelValues.All, *args.Expand)
			result := fieldAPIResult()
			allowed := []interface{}{"red", "green", float64(3)}
			result.AllowedValues = &allowed
			result.Required = boolPtr(true)
			result.DefaultValue = "red"
			return result, nil
		},
	)
	ds := configureDS(t, NewFieldDataSource(), agg)

	resp := runDataSourceRead(t, ds, fieldDataSourceConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model fieldDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testProcessID+"/"+fieldTestWitRefName+"/"+fieldTestFieldRefName, model.ID.ValueString())
	assert.Equal(t, "Test Field", model.Name.ValueString())
	assert.Equal(t, "a description", model.Description.ValueString())
	assert.Equal(t, "string", model.Type.ValueString())
	assert.Equal(t, "red", model.DefaultValue.ValueString())
	assert.True(t, model.Required.ValueBool())
	assert.False(t, model.ReadOnly.ValueBool())
	assert.Equal(t, "custom", model.Customization.ValueString())
	assert.False(t, model.IsLocked.ValueBool())
	assert.ElementsMatch(t, []string{"red", "green", "3"}, fieldDataTestSetStrings(t, model.AllowedValues))
}

func TestUnitFieldDataSource_NoAllowedValuesIsEmptySet(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(fieldAPIResult(), nil)
	ds := configureDS(t, NewFieldDataSource(), agg)

	resp := runDataSourceRead(t, ds, fieldDataSourceConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model fieldDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Empty(t, fieldDataTestSetStrings(t, model.AllowedValues))
	assert.True(t, model.DefaultValue.IsNull())
}

func TestUnitFieldDataSource_NotFoundIsAnError(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	ds := configureDS(t, NewFieldDataSource(), agg)

	resp := runDataSourceRead(t, ds, fieldDataSourceConfig())
	assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
}

func TestUnitFieldDataSource_OtherErrorIsReported(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetWorkItemTypeField(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := configureDS(t, NewFieldDataSource(), agg)

	resp := runDataSourceRead(t, ds, fieldDataSourceConfig())
	assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
}

func TestUnitFieldDataSource_InvalidProcessIDIsRejected(t *testing.T) {
	_, agg := witMock(t)
	ds := configureDS(t, NewFieldDataSource(), agg)

	cfg := fieldDataSourceConfig()
	cfg["process_id"] = strCfg("not-a-uuid")
	resp := runDataSourceRead(t, ds, cfg)
	assert.Equal(t, []string{"Invalid process id"}, errorSummaries(resp))
}

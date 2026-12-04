//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	stateDSTestProcessID = "adcc42ab-9882-485e-a3ed-7678f01f66bc"
	stateDSTestWitRef    = "Microsoft.VSTS.WorkItemTypes.Epic"
	stateDSTestStateID   = "7b7e3e8c-e500-40b6-ad56-d59b8d64d757"
)

func stateDSTestState(name string, hidden *bool) workitemtrackingprocess.WorkItemStateResultModel {
	id := uuid.MustParse(stateDSTestStateID)
	system := workitemtrackingprocess.CustomizationTypeValues.System
	return workitemtrackingprocess.WorkItemStateResultModel{
		Id: &id, Name: strPtr(name), Color: strPtr("b2b2b2"), StateCategory: strPtr("Proposed"), Order: intPtr(1),
		Hidden: hidden, CustomizationType: &system, Url: strPtr("https://example.invalid/state"),
	}
}

func stateDSTestConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"process_id":        strCfg(stateDSTestProcessID),
		"work_item_type_id": strCfg(stateDSTestWitRef),
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func stateDSTestModel(t *testing.T, resp *datasource.ReadResponse) stateDefinitionDataSourceModel {
	t.Helper()
	var model stateDefinitionDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model
}

func TestUnitStateDataSource_ReadsByID(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetStateDefinitionArgs) (*workitemtrackingprocess.WorkItemStateResultModel, error) {
			require.NotNil(t, args.StateId)
			assert.Equal(t, stateDSTestStateID, args.StateId.String())
			assert.Equal(t, stateDSTestWitRef, *args.WitRefName)
			s := stateDSTestState("New", nil)
			return &s, nil
		},
	)
	mock.EXPECT().GetStateDefinitions(gomock.Any(), gomock.Any()).Times(0)
	ds := configureDS(t, NewStateDataSource(), agg)

	resp := runDataSourceRead(t, ds, stateDSTestConfig(map[string]tftypes.Value{"id": strCfg(stateDSTestStateID)}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := stateDSTestModel(t, resp)
	assert.Equal(t, stateDSTestStateID, model.ID.ValueString())
	assert.Equal(t, "New", model.Name.ValueString())
	assert.Equal(t, "#b2b2b2", model.Color.ValueString(), "color carries the leading # like the state resource")
	assert.Equal(t, "Proposed", model.StateCategory.ValueString())
	assert.EqualValues(t, 1, model.Order.ValueInt64())
	assert.False(t, model.Hidden.ValueBool(), "an omitted hidden reads as false")
	assert.False(t, model.Hidden.IsNull())
	assert.Equal(t, "system", model.CustomizationType.ValueString())
	assert.Equal(t, "https://example.invalid/state", model.URL.ValueString())
}

func TestUnitStateDataSource_ReadsByNameCaseInsensitively(t *testing.T) {
	mock, agg := witMock(t)
	active, closed := stateDSTestState("Active", boolPtr(true)), stateDSTestState("Closed", nil)
	mock.EXPECT().GetStateDefinitions(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.WorkItemStateResultModel{closed, active}, nil)
	mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).Times(0)
	ds := configureDS(t, NewStateDataSource(), agg)

	resp := runDataSourceRead(t, ds, stateDSTestConfig(map[string]tftypes.Value{"name": strCfg("active")}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	model := stateDSTestModel(t, resp)
	assert.Equal(t, "active", model.Name.ValueString(), "the configured name is not rewritten")
	assert.True(t, model.Hidden.ValueBool())
	assert.Equal(t, stateDSTestStateID, model.ID.ValueString())
}

func TestUnitStateDataSource_Errors(t *testing.T) {
	t.Run("name not in the work item type", func(t *testing.T) {
		mock, agg := witMock(t)
		s := stateDSTestState("New", nil)
		mock.EXPECT().GetStateDefinitions(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.WorkItemStateResultModel{s}, nil)
		resp := runDataSourceRead(t, configureDS(t, NewStateDataSource(), agg), stateDSTestConfig(map[string]tftypes.Value{"name": strCfg("Nope")}))
		assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
	})
	t.Run("id gone: 404", func(t *testing.T) {
		mock, agg := witMock(t)
		mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := runDataSourceRead(t, configureDS(t, NewStateDataSource(), agg), stateDSTestConfig(map[string]tftypes.Value{"id": strCfg(stateDSTestStateID)}))
		assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
	})
	t.Run("id: other API error is a read error", func(t *testing.T) {
		mock, agg := witMock(t)
		mock.EXPECT().GetStateDefinition(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := runDataSourceRead(t, configureDS(t, NewStateDataSource(), agg), stateDSTestConfig(map[string]tftypes.Value{"id": strCfg(stateDSTestStateID)}))
		assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
	})
	t.Run("name: list error is a read error", func(t *testing.T) {
		mock, agg := witMock(t)
		mock.EXPECT().GetStateDefinitions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := runDataSourceRead(t, configureDS(t, NewStateDataSource(), agg), stateDSTestConfig(map[string]tftypes.Value{"name": strCfg("New")}))
		assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
	})
	t.Run("malformed process id", func(t *testing.T) {
		_, agg := witMock(t)
		cfg := stateDSTestConfig(map[string]tftypes.Value{"name": strCfg("New")})
		cfg["process_id"] = strCfg("nope")
		resp := runDataSourceRead(t, configureDS(t, NewStateDataSource(), agg), cfg)
		assert.Equal(t, []string{"Invalid process id"}, errorSummaries(resp))
	})
	t.Run("malformed state id", func(t *testing.T) {
		_, agg := witMock(t)
		resp := runDataSourceRead(t, configureDS(t, NewStateDataSource(), agg), stateDSTestConfig(map[string]tftypes.Value{"id": strCfg("nope")}))
		assert.Equal(t, []string{"Invalid state id"}, errorSummaries(resp))
	})
}

func TestUnitStateDataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ds := NewStateDataSource()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)

	validate := func(extra map[string]tftypes.Value) bool {
		raw := rawObject(t, objType, stateDSTestConfig(extra))
		req := datasource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}
		var resp datasource.ValidateConfigResponse
		validators := ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(ctx)
		require.Len(t, validators, 1)
		validators[0].ValidateDataSource(ctx, req, &resp)
		return resp.Diagnostics.HasError()
	}
	assert.True(t, validate(nil), "neither id nor name is an error")
	assert.True(t, validate(map[string]tftypes.Value{"id": strCfg(stateDSTestStateID), "name": strCfg("New")}), "both is an error")
	assert.False(t, validate(map[string]tftypes.Value{"id": strCfg(stateDSTestStateID)}))
	assert.False(t, validate(map[string]tftypes.Value{"name": strCfg("New")}))
}

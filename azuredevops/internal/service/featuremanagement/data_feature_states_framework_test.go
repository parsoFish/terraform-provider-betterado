//go:build all || data_feature_states

package featuremanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func featureStatesTestIDs(t *testing.T, ids ...string) types.Set {
	t.Helper()
	elems := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		elems = append(elems, types.StringValue(id))
	}
	set, diags := types.SetValue(types.StringType, elems)
	require.False(t, diags.HasError(), "%v", diags)
	return set
}

func featureStatesTestModel(t *testing.T) featureStatesDataModel {
	t.Helper()
	return featureStatesDataModel{
		FeatureIDs:    featureStatesTestIDs(t, "ms.vss-work.agile", "ms.vss-code.version-control"),
		ScopeValues:   types.MapNull(types.StringType),
		UserScope:     types.StringNull(),
		ScopeName:     types.StringNull(),
		ScopeValue:    types.StringNull(),
		FeatureStates: types.MapNull(featureStatesObjectType()),
	}
}

func featureStatesTestResponse() *featuremanagementapi.ContributedFeatureStateQuery {
	enabled := featuremanagementapi.ContributedFeatureEnabledValueValues.Enabled
	disabled := featuremanagementapi.ContributedFeatureEnabledValueValues.Disabled
	return &featuremanagementapi.ContributedFeatureStateQuery{
		FeatureStates: &map[string]featuremanagementapi.ContributedFeatureState{
			"ms.vss-work.agile": {
				FeatureId:  converter.String("ms.vss-work.agile"),
				State:      &enabled,
				Overridden: converter.Bool(true),
				Reason:     converter.String("forced by rule"),
				Scope: &featuremanagementapi.ContributedFeatureSettingScope{
					SettingScope: converter.String("project"),
					UserScoped:   converter.Bool(false),
				},
			},
			"ms.vss-code.version-control": {
				FeatureId: converter.String("ms.vss-code.version-control"),
				State:     &disabled,
			},
		},
	}
}

func TestFeatureStatesMetadata(t *testing.T) {
	resp := &datasource.MetadataResponse{}
	NewFeatureStatesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_feature_states", resp.TypeName)
}

func TestFeatureStatesSchema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewFeatureStatesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attrs := resp.Schema.Attributes
	for _, name := range []string{"feature_ids", "scope_values", "user_scope", "scope_name", "scope_value", "feature_states"} {
		assert.Contains(t, attrs, name)
	}
	assert.True(t, attrs["feature_ids"].IsRequired())
	assert.True(t, attrs["feature_states"].IsComputed())
	for _, name := range []string{"scope_values", "user_scope", "scope_name", "scope_value"} {
		assert.True(t, attrs[name].IsOptional(), name)
	}
}

func TestFeatureStatesQuery_default(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)
	scopeValues, diags := types.MapValue(types.StringType, map[string]attr.Value{"project": types.StringValue("p-1")})
	require.False(t, diags.HasError())
	model.ScopeValues = scopeValues

	mockFC.EXPECT().
		QueryFeatureStates(ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, args featuremanagementapi.QueryFeatureStatesArgs) (*featuremanagementapi.ContributedFeatureStateQuery, error) {
			require.NotNil(t, args.Query)
			assert.ElementsMatch(t, []string{"ms.vss-work.agile", "ms.vss-code.version-control"}, *args.Query.FeatureIds)
			assert.Equal(t, map[string]string{"project": "p-1"}, *args.Query.ScopeValues)
			return featureStatesTestResponse(), nil
		})

	require.False(t, readFeatureStates(ctx, mockFC, &model).HasError())

	states := model.FeatureStates.Elements()
	require.Len(t, states, 2)
	agile, ok := states["ms.vss-work.agile"].(types.Object)
	require.True(t, ok)
	got := agile.Attributes()
	assert.Equal(t, types.StringValue("ms.vss-work.agile"), got["feature_id"])
	assert.Equal(t, types.StringValue("enabled"), got["state"])
	assert.Equal(t, types.BoolValue(true), got["overridden"])
	assert.Equal(t, types.StringValue("forced by rule"), got["reason"])
	assert.Equal(t, types.StringValue("project"), got["scope_setting_scope"])
	assert.Equal(t, types.BoolValue(false), got["scope_user_scoped"])

	vc := states["ms.vss-code.version-control"].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("disabled"), vc["state"])
	assert.Equal(t, types.BoolValue(false), vc["overridden"])
	assert.Equal(t, types.StringValue(""), vc["reason"])
	assert.Equal(t, types.StringValue(""), vc["scope_setting_scope"])
	assert.Equal(t, types.BoolValue(false), vc["scope_user_scoped"])
}

func TestFeatureStatesQuery_defaultScopeRoute(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)
	model.UserScope = types.StringValue("me")

	mockFC.EXPECT().
		QueryFeatureStatesForDefaultScope(ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, args featuremanagementapi.QueryFeatureStatesForDefaultScopeArgs) (*featuremanagementapi.ContributedFeatureStateQuery, error) {
			assert.Equal(t, "me", *args.UserScope)
			return featureStatesTestResponse(), nil
		})

	require.False(t, readFeatureStates(ctx, mockFC, &model).HasError())
	assert.Len(t, model.FeatureStates.Elements(), 2)
}

func TestFeatureStatesQuery_namedScopeRoute(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)
	model.ScopeName = types.StringValue("project")
	model.ScopeValue = types.StringValue("p-1")

	mockFC.EXPECT().
		QueryFeatureStatesForNamedScope(ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, args featuremanagementapi.QueryFeatureStatesForNamedScopeArgs) (*featuremanagementapi.ContributedFeatureStateQuery, error) {
			assert.Equal(t, "host", *args.UserScope, "user_scope defaults to host")
			assert.Equal(t, "project", *args.ScopeName)
			assert.Equal(t, "p-1", *args.ScopeValue)
			return featureStatesTestResponse(), nil
		})

	require.False(t, readFeatureStates(ctx, mockFC, &model).HasError())
	assert.Len(t, model.FeatureStates.Elements(), 2)
}

func TestFeatureStatesQuery_namedScopeHonoursUserScope(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)
	model.UserScope = types.StringValue("me")
	model.ScopeName = types.StringValue("project")
	model.ScopeValue = types.StringValue("p-1")

	mockFC.EXPECT().
		QueryFeatureStatesForNamedScope(ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, args featuremanagementapi.QueryFeatureStatesForNamedScopeArgs) (*featuremanagementapi.ContributedFeatureStateQuery, error) {
			assert.Equal(t, "me", *args.UserScope)
			return featureStatesTestResponse(), nil
		})

	require.False(t, readFeatureStates(ctx, mockFC, &model).HasError())
}

func TestFeatureStatesQuery_apiErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)

	mockFC.EXPECT().QueryFeatureStates(ctx, gomock.Any()).Return(nil, errors.New("query failed"))

	diags := readFeatureStates(ctx, mockFC, &model)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Summary(), "feature states")
}

func TestFeatureStatesQuery_emptyResponseYieldsEmptyMap(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)

	mockFC.EXPECT().QueryFeatureStates(ctx, gomock.Any()).Return(&featuremanagementapi.ContributedFeatureStateQuery{}, nil)

	require.False(t, readFeatureStates(ctx, mockFC, &model).HasError())
	assert.False(t, model.FeatureStates.IsNull())
	assert.Empty(t, model.FeatureStates.Elements())
}

func TestFeatureStatesQuery_nilResponseIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockFC := NewMockClient(ctrl)
	ctx := context.Background()
	model := featureStatesTestModel(t)

	mockFC.EXPECT().QueryFeatureStates(ctx, gomock.Any()).Return(nil, nil)

	assert.True(t, readFeatureStates(ctx, mockFC, &model).HasError())
}

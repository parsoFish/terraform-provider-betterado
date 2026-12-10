//go:build all || data_feature

package featuremanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const featureDefinitionTestID = "ms.vss-work.agile"

func featureDefinitionTestConfig(featureID string, host types.String) featureDefinitionDataModel {
	return featureDefinitionDataModel{
		ID:                           types.StringNull(),
		FeatureID:                    types.StringValue(featureID),
		ServiceHost:                  host,
		Name:                         types.StringNull(),
		Description:                  types.StringNull(),
		DefaultState:                 types.BoolNull(),
		Scopes:                       types.ListNull(featureDefinitionScopeObjectType),
		Tags:                         types.ListNull(types.StringType),
		Order:                        types.Int64Null(),
		IncludeAsClaim:               types.BoolNull(),
		FeatureProperties:            types.MapNull(types.StringType),
		DefaultValueRules:            types.ListNull(featureDefinitionHandlerObjectType),
		OverrideRules:                types.ListNull(featureDefinitionHandlerObjectType),
		FeatureStateChangedListeners: types.ListNull(featureDefinitionHandlerObjectType),
		ServiceInstanceType:          types.StringNull(),
	}
}

func featureDefinitionRead(t *testing.T, agg *client.AggregatedClient, cfg featureDefinitionDataModel) (*datasource.ReadResponse, featureDefinitionDataModel) {
	t.Helper()
	d := &FeatureDataSource{client: agg}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got featureDefinitionDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func featureDefinitionFullAPI() *featuremanagementapi.ContributedFeature {
	instance := uuid.MustParse("00000030-0000-8888-8000-000000000000")
	return &featuremanagementapi.ContributedFeature{
		Id:             converter.String(featureDefinitionTestID),
		Name:           converter.String("Boards"),
		Description:    converter.String("Flexible agile planning"),
		DefaultState:   converter.Bool(true),
		IncludeAsClaim: converter.Bool(true),
		Order:          converter.Int(10),
		Tags:           &[]string{"product"},
		Scopes: &[]featuremanagementapi.ContributedFeatureSettingScope{
			{SettingScope: converter.String("project"), UserScoped: converter.Bool(false)},
			{SettingScope: nil, UserScoped: converter.Bool(true)},
		},
		FeatureProperties: &map[string]interface{}{"defaultRoute": "a-route", "weight": 2.5},
		DefaultValueRules: &[]featuremanagementapi.ContributedFeatureValueRule{
			{Name: converter.String("ABTest"), Properties: &map[string]interface{}{"percentEnabled": 0.0, "groupBy": "user"}},
		},
		OverrideRules: &[]featuremanagementapi.ContributedFeatureValueRule{
			{Name: converter.String("FeatureFlag"), Properties: &map[string]interface{}{"inverse": true, "when": "disabled"}},
		},
		FeatureStateChangedListeners: &[]featuremanagementapi.ContributedFeatureListener{
			{Name: converter.String("BuildFeatureStateChangedListener"), Properties: &map[string]interface{}{}},
		},
		ServiceInstanceType: &instance,
	}
}

func TestUnitFeatureDataSource_Schema(t *testing.T) {
	d := NewFeatureDataSource()
	meta := datasource.MetadataResponse{}
	d.Metadata(context.Background(), datasource.MetadataRequest{}, &meta)
	assert.Equal(t, "betterado_feature", meta.TypeName)

	resp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attrs := resp.Schema.Attributes

	assert.True(t, attrs["feature_id"].IsRequired())
	assert.True(t, attrs["service_host"].IsOptional())
	assert.False(t, attrs["service_host"].IsComputed())
	for _, name := range []string{
		"id", "name", "description", "default_state", "scopes", "tags", "order", "include_as_claim",
		"feature_properties", "default_value_rules", "override_rules", "feature_state_changed_listeners",
		"service_instance_type",
	} {
		require.Contains(t, attrs, name)
		assert.True(t, attrs[name].IsComputed(), "%s must be computed", name)
		assert.False(t, attrs[name].IsRequired(), "%s must not be required", name)
	}
}

func TestUnitFeatureDataSource_ServiceHostValidator(t *testing.T) {
	d := NewFeatureDataSource()
	resp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)

	validators := resp.Schema.Attributes["service_host"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	require.NotEmpty(t, validators)

	check := func(value string) bool {
		r := validator.StringResponse{}
		for _, v := range validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &r)
		}
		return !r.Diagnostics.HasError()
	}
	for _, host := range client.FeatureManagementServiceHosts {
		assert.True(t, check(host), "%s must be accepted", host)
	}
	for _, host := range []string{"", "bogus", "VSAEX", "vsaex.dev.azure.com"} {
		assert.False(t, check(host), "%q must be rejected", host)
	}
}

func TestUnitFeatureDataSource_ReadFlattensEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := NewMockClient(ctrl)
	mock.EXPECT().GetFeature(gomock.Any(), featuremanagementapi.GetFeatureArgs{FeatureId: converter.String(featureDefinitionTestID)}).
		Return(featureDefinitionFullAPI(), nil)

	resp, got := featureDefinitionRead(t, &client.AggregatedClient{FeatureManagementClient: mock},
		featureDefinitionTestConfig(featureDefinitionTestID, types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, featureDefinitionTestID, got.ID.ValueString())
	assert.Equal(t, featureDefinitionTestID, got.FeatureID.ValueString())
	assert.True(t, got.ServiceHost.IsNull(), "an unset service_host must stay unset")
	assert.Equal(t, "Boards", got.Name.ValueString())
	assert.Equal(t, "Flexible agile planning", got.Description.ValueString())
	assert.True(t, got.DefaultState.ValueBool())
	assert.True(t, got.IncludeAsClaim.ValueBool())
	assert.Equal(t, int64(10), got.Order.ValueInt64())
	assert.Equal(t, "00000030-0000-8888-8000-000000000000", got.ServiceInstanceType.ValueString())

	var tags []string
	require.False(t, got.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.Equal(t, []string{"product"}, tags)

	var props map[string]string
	require.False(t, got.FeatureProperties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"defaultRoute": `"a-route"`, "weight": "2.5"}, props)

	type scope struct {
		SettingScope types.String `tfsdk:"setting_scope"`
		UserScoped   types.Bool   `tfsdk:"user_scoped"`
	}
	var scopes []scope
	require.False(t, got.Scopes.ElementsAs(context.Background(), &scopes, false).HasError())
	require.Len(t, scopes, 2)
	assert.Equal(t, "project", scopes[0].SettingScope.ValueString())
	assert.False(t, scopes[0].UserScoped.ValueBool())
	assert.True(t, scopes[1].SettingScope.IsNull(), "a null API setting scope (the organization) must be null")
	assert.True(t, scopes[1].UserScoped.ValueBool())

	type handler struct {
		Name       types.String `tfsdk:"name"`
		Properties types.Map    `tfsdk:"properties"`
	}
	handlers := func(l types.List) []handler {
		var out []handler
		require.False(t, l.ElementsAs(context.Background(), &out, false).HasError())
		return out
	}
	props = nil
	defaults := handlers(got.DefaultValueRules)
	require.Len(t, defaults, 1)
	assert.Equal(t, "ABTest", defaults[0].Name.ValueString())
	require.False(t, defaults[0].Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"percentEnabled": "0", "groupBy": `"user"`}, props)

	overrides := handlers(got.OverrideRules)
	require.Len(t, overrides, 1)
	assert.Equal(t, "FeatureFlag", overrides[0].Name.ValueString())
	props = nil
	require.False(t, overrides[0].Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"inverse": "true", "when": `"disabled"`}, props)

	listeners := handlers(got.FeatureStateChangedListeners)
	require.Len(t, listeners, 1)
	assert.Equal(t, "BuildFeatureStateChangedListener", listeners[0].Name.ValueString())
	assert.Empty(t, listeners[0].Properties.Elements())
}

func TestUnitFeatureDataSource_ReadSparseDefinition(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := NewMockClient(ctrl)
	mock.EXPECT().GetFeature(gomock.Any(), gomock.Any()).
		Return(&featuremanagementapi.ContributedFeature{Id: converter.String("x.y")}, nil)

	resp, got := featureDefinitionRead(t, &client.AggregatedClient{FeatureManagementClient: mock},
		featureDefinitionTestConfig("x.y", types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.True(t, got.Name.IsNull())
	assert.True(t, got.Description.IsNull())
	assert.True(t, got.Order.IsNull())
	assert.True(t, got.ServiceInstanceType.IsNull())
	assert.False(t, got.DefaultState.IsNull())
	assert.False(t, got.DefaultState.ValueBool())
	assert.False(t, got.IncludeAsClaim.ValueBool())
	for name, l := range map[string]types.List{
		"tags": got.Tags, "scopes": got.Scopes, "default_value_rules": got.DefaultValueRules,
		"override_rules": got.OverrideRules, "listeners": got.FeatureStateChangedListeners,
	} {
		assert.False(t, l.IsNull(), "%s must be an empty list, not null", name)
		assert.Empty(t, l.Elements(), name)
	}
	assert.False(t, got.FeatureProperties.IsNull())
	assert.Empty(t, got.FeatureProperties.Elements())
}

func TestUnitFeatureDataSource_ReadOtherServiceHost(t *testing.T) {
	ctrl := gomock.NewController(t)
	orgMock := NewMockClient(ctrl) // any call on it fails the test
	hostMock := NewMockClient(ctrl)
	hostMock.EXPECT().GetFeature(gomock.Any(), featuremanagementapi.GetFeatureArgs{FeatureId: converter.String("ms.vss-aex-acquisition.core-combined-form-feature")}).
		Return(&featuremanagementapi.ContributedFeature{Id: converter.String("ms.vss-aex-acquisition.core-combined-form-feature")}, nil)

	var askedHost string
	agg := &client.AggregatedClient{
		FeatureManagementClient: orgMock,
		FeatureManagementHostClient: func(_ context.Context, host string) (featuremanagementapi.Client, error) {
			askedHost = host
			return hostMock, nil
		},
	}
	resp, got := featureDefinitionRead(t, agg,
		featureDefinitionTestConfig("ms.vss-aex-acquisition.core-combined-form-feature", types.StringValue("vsaex")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "vsaex", askedHost)
	assert.Equal(t, "vsaex", got.ServiceHost.ValueString())
}

func TestUnitFeatureDataSource_ReadOrgHostNamedExplicitly(t *testing.T) {
	ctrl := gomock.NewController(t)
	orgMock := NewMockClient(ctrl)
	orgMock.EXPECT().GetFeature(gomock.Any(), gomock.Any()).Return(featureDefinitionFullAPI(), nil)
	agg := &client.AggregatedClient{
		FeatureManagementClient: orgMock,
		FeatureManagementHostClient: func(context.Context, string) (featuremanagementapi.Client, error) {
			return nil, errors.New("the org host must not need a per-host client")
		},
	}
	resp, got := featureDefinitionRead(t, agg, featureDefinitionTestConfig(featureDefinitionTestID, types.StringValue("dev")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "dev", got.ServiceHost.ValueString())
}

func TestUnitFeatureDataSource_ReadHostClientError(t *testing.T) {
	agg := &client.AggregatedClient{
		FeatureManagementHostClient: func(context.Context, string) (featuremanagementapi.Client, error) {
			return nil, errors.New("host unavailable")
		},
	}
	resp, _ := featureDefinitionRead(t, agg, featureDefinitionTestConfig(featureDefinitionTestID, types.StringValue("vsrm")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "host unavailable")
}

func TestUnitFeatureDataSource_ReadNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := NewMockClient(ctrl)
	mock.EXPECT().GetFeature(gomock.Any(), gomock.Any()).Return(nil, make404Err())

	resp, _ := featureDefinitionRead(t, &client.AggregatedClient{FeatureManagementClient: mock},
		featureDefinitionTestConfig("no.such-feature", types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Feature not found", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no.such-feature")
}

func TestUnitFeatureDataSource_ReadErrorIsNotNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := NewMockClient(ctrl)
	mock.EXPECT().GetFeature(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := featureDefinitionRead(t, &client.AggregatedClient{FeatureManagementClient: mock},
		featureDefinitionTestConfig(featureDefinitionTestID, types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading feature", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitFeatureDataSource_ReadWithoutClient(t *testing.T) {
	d := &FeatureDataSource{}
	resp := &datasource.ReadResponse{}
	d.Read(context.Background(), datasource.ReadRequest{}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

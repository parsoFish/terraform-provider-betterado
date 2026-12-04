//go:build all || data_features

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

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// featuresListFakeClient answers GetFeatures only; any other call panics on
// the nil embedded interface, which fails the test loudly.
type featuresListFakeClient struct {
	featuremanagementapi.Client
	features *[]featuremanagementapi.ContributedFeature
	err      error
	gotArgs  []featuremanagementapi.GetFeaturesArgs
}

func (f *featuresListFakeClient) GetFeatures(_ context.Context, args featuremanagementapi.GetFeaturesArgs) (*[]featuremanagementapi.ContributedFeature, error) {
	f.gotArgs = append(f.gotArgs, args)
	return f.features, f.err
}

func featuresListConfig(target types.String) featuresListDataModel {
	return featuresListDataModel{
		ID:                   types.StringNull(),
		TargetContributionID: target,
		Features:             types.ListNull(featuresListItemObjectType),
	}
}

func featuresListRead(t *testing.T, agg *client.AggregatedClient, cfg featuresListDataModel) (*datasource.ReadResponse, featuresListDataModel) {
	t.Helper()
	d := &FeaturesDataSource{client: agg}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got featuresListDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func featuresListFullFeature(id string) featuremanagementapi.ContributedFeature {
	instance := uuid.MustParse("00000030-0000-8888-8000-000000000000")
	return featuremanagementapi.ContributedFeature{
		Id:             converter.String(id),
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
			{Name: converter.String("FeatureFlag"), Properties: &map[string]interface{}{"featureFlagName": "Flag.A"}},
		},
		OverrideRules: &[]featuremanagementapi.ContributedFeatureValueRule{
			{Name: converter.String("Override"), Properties: &map[string]interface{}{"inverse": true}},
		},
		FeatureStateChangedListeners: &[]featuremanagementapi.ContributedFeatureListener{
			{Name: converter.String("Listener")},
		},
		ServiceInstanceType: &instance,
	}
}

func featuresListAgg(fake *featuresListFakeClient) *client.AggregatedClient {
	return &client.AggregatedClient{FeatureManagementClient: fake}
}

func TestFeaturesDataSource_Schema(t *testing.T) {
	resp := datasource.SchemaResponse{}
	(&FeaturesDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

	attrs := resp.Schema.Attributes
	assert.True(t, attrs["target_contribution_id"].IsOptional())
	assert.True(t, attrs["features"].IsComputed())
	assert.True(t, attrs["id"].IsComputed())

	// An empty filter is rejected before the API is asked.
	strAttr, ok := attrs["target_contribution_id"].(interface {
		StringValidators() []validator.String
	})
	require.True(t, ok)
	vResp := validator.StringResponse{}
	for _, v := range strAttr.StringValidators() {
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue("")}, &vResp)
	}
	assert.True(t, vResp.Diagnostics.HasError(), "an empty target_contribution_id must be rejected")
}

func TestFeaturesDataSource_Read_flattensEveryAttribute(t *testing.T) {
	list := []featuremanagementapi.ContributedFeature{featuresListFullFeature("ms.vss-work.agile")}
	fake := &featuresListFakeClient{features: &list}

	resp, got := featuresListRead(t, featuresListAgg(fake), featuresListConfig(types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "all", got.ID.ValueString())
	require.Len(t, fake.gotArgs, 1)
	assert.Nil(t, fake.gotArgs[0].TargetContributionId, "no filter must be sent when unset")

	elems := got.Features.Elements()
	require.Len(t, elems, 1)
	attrs := elems[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("ms.vss-work.agile"), attrs["feature_id"])
	assert.Equal(t, types.StringValue("Boards"), attrs["name"])
	assert.Equal(t, types.StringValue("Flexible agile planning"), attrs["description"])
	assert.Equal(t, types.BoolValue(true), attrs["default_state"])
	assert.Equal(t, types.BoolValue(true), attrs["include_as_claim"])
	assert.Equal(t, types.Int64Value(10), attrs["order"])
	assert.Equal(t, types.StringValue("00000030-0000-8888-8000-000000000000"), attrs["service_instance_type"])
	assert.Len(t, attrs["tags"].(types.List).Elements(), 1)

	scopes := attrs["scopes"].(types.List).Elements()
	require.Len(t, scopes, 2)
	assert.Equal(t, types.StringValue("project"), scopes[0].(types.Object).Attributes()["setting_scope"])
	assert.Equal(t, types.StringNull(), scopes[1].(types.Object).Attributes()["setting_scope"])
	assert.Equal(t, types.BoolValue(true), scopes[1].(types.Object).Attributes()["user_scoped"])

	props := attrs["feature_properties"].(types.Map).Elements()
	assert.Equal(t, types.StringValue(`"a-route"`), props["defaultRoute"])
	assert.Equal(t, types.StringValue(`2.5`), props["weight"])

	override := attrs["override_rules"].(types.List).Elements()
	require.Len(t, override, 1)
	assert.Equal(t, types.StringValue("Override"), override[0].(types.Object).Attributes()["name"])
	assert.Equal(t, types.StringValue(`true`), override[0].(types.Object).Attributes()["properties"].(types.Map).Elements()["inverse"])
	assert.Len(t, attrs["default_value_rules"].(types.List).Elements(), 1)
	listeners := attrs["feature_state_changed_listeners"].(types.List).Elements()
	require.Len(t, listeners, 1)
	assert.Empty(t, listeners[0].(types.Object).Attributes()["properties"].(types.Map).Elements())
}

func TestFeaturesDataSource_Read_sparseFeature(t *testing.T) {
	list := []featuremanagementapi.ContributedFeature{{Id: converter.String("ms.sparse")}}
	fake := &featuresListFakeClient{features: &list}

	resp, got := featuresListRead(t, featuresListAgg(fake), featuresListConfig(types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	attrs := got.Features.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringNull(), attrs["name"])
	assert.Equal(t, types.StringNull(), attrs["description"])
	assert.Equal(t, types.Int64Null(), attrs["order"])
	assert.Equal(t, types.StringNull(), attrs["service_instance_type"])
	assert.Equal(t, types.BoolValue(false), attrs["default_state"])
	assert.Equal(t, types.BoolValue(false), attrs["include_as_claim"])
	assert.Empty(t, attrs["scopes"].(types.List).Elements())
	assert.Empty(t, attrs["tags"].(types.List).Elements())
	assert.Empty(t, attrs["feature_properties"].(types.Map).Elements())
	assert.Empty(t, attrs["override_rules"].(types.List).Elements())
}

func TestFeaturesDataSource_Read_ordersByFeatureID(t *testing.T) {
	list := []featuremanagementapi.ContributedFeature{
		{Id: converter.String("b.feature")},
		{Id: converter.String("a.feature")},
		{Id: converter.String("c.feature")},
	}
	fake := &featuresListFakeClient{features: &list}

	resp, got := featuresListRead(t, featuresListAgg(fake), featuresListConfig(types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var ids []string
	for _, e := range got.Features.Elements() {
		ids = append(ids, e.(types.Object).Attributes()["feature_id"].(types.String).ValueString())
	}
	assert.Equal(t, []string{"a.feature", "b.feature", "c.feature"}, ids)
	assert.Equal(t, "b.feature", featuresListString(list[0].Id), "the API result must not be reordered in place")
}

func TestFeaturesDataSource_Read_targetContributionFilter(t *testing.T) {
	list := []featuremanagementapi.ContributedFeature{{Id: converter.String("ms.vss-work.agile")}}
	fake := &featuresListFakeClient{features: &list}

	resp, got := featuresListRead(t, featuresListAgg(fake), featuresListConfig(types.StringValue("ms.vss-work-web.work-hub-group")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.gotArgs, 1)
	require.NotNil(t, fake.gotArgs[0].TargetContributionId)
	assert.Equal(t, "ms.vss-work-web.work-hub-group", *fake.gotArgs[0].TargetContributionId)
	assert.Equal(t, "ms.vss-work-web.work-hub-group", got.ID.ValueString())
	assert.Equal(t, "ms.vss-work-web.work-hub-group", got.TargetContributionID.ValueString())
}

func TestFeaturesDataSource_Read_emptyResult(t *testing.T) {
	fake := &featuresListFakeClient{features: nil}
	resp, got := featuresListRead(t, featuresListAgg(fake), featuresListConfig(types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Features.IsNull())
	assert.Empty(t, got.Features.Elements())
}

func TestFeaturesDataSource_Read_apiError(t *testing.T) {
	fake := &featuresListFakeClient{err: errors.New("boom")}
	resp, _ := featuresListRead(t, featuresListAgg(fake), featuresListConfig(types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestFeaturesDataSource_Read_clientNotConfigured(t *testing.T) {
	resp, _ := featuresListRead(t, nil, featuresListConfig(types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
}

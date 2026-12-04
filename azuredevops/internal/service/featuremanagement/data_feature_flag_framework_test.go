//go:build (all || data_feature_flag) && !exclude_data_feature_flag

package featuremanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func TestFeatureFlagDataSourceSchemaShape(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewFeatureFlagDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	attrs := resp.Schema.Attributes

	for _, name := range []string{"scope_name", "scope_value"} {
		a := attrs[name].(schema.StringAttribute)
		assert.True(t, a.Optional, "%s must be optional", name)
		assert.False(t, a.Required, "%s must not be required", name)
	}
	reason := attrs["reason"].(schema.StringAttribute)
	assert.True(t, reason.Computed)
	assert.False(t, reason.Optional, "reason is server output, never configurable")
}

func TestFeatureFlagDataSourceValidateConfig(t *testing.T) {
	ctx := context.Background()
	sch := &datasource.SchemaResponse{}
	d := NewFeatureFlagDataSource().(datasource.DataSourceWithValidateConfig)
	NewFeatureFlagDataSource().Schema(ctx, datasource.SchemaRequest{}, sch)
	objType := sch.Schema.Type().TerraformType(ctx)

	config := func(name, value *string) tfsdk.Config {
		str := func(s *string) tftypes.Value {
			if s == nil {
				return tftypes.NewValue(tftypes.String, nil)
			}
			return tftypes.NewValue(tftypes.String, *s)
		}
		return tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
			"feature_id": str(strPtr(featureFlagTestFeature)), "scope_name": str(name), "scope_value": str(value),
			"state": str(nil), "overridden": tftypes.NewValue(tftypes.Bool, nil), "reason": str(nil),
		})}
	}

	ok := &datasource.ValidateConfigResponse{}
	d.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: config(nil, nil)}, ok)
	assert.False(t, ok.Diagnostics.HasError(), "%v", ok.Diagnostics)

	project := &datasource.ValidateConfigResponse{}
	d.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: config(strPtr("project"), strPtr(featureFlagTestProject))}, project)
	assert.False(t, project.Diagnostics.HasError(), "%v", project.Diagnostics)

	half := &datasource.ValidateConfigResponse{}
	d.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: config(strPtr("project"), nil)}, half)
	assert.True(t, half.Diagnostics.HasError())

	name := &datasource.ValidateConfigResponse{}
	d.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: config(strPtr("project"), strPtr("my-project"))}, name)
	assert.True(t, name.Diagnostics.HasError())
}

func strPtr(s string) *string { return &s }

func TestFeatureFlagDataSourceReadOrganizationScope(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mockFC := NewMockClient(ctrl)
	d := &FeatureFlagDataSource{client: &client.AggregatedClient{FeatureManagementClient: mockFC}}

	sch := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, sch)
	objType := sch.Schema.Type().TerraformType(ctx)
	null := func(tt tftypes.Type) tftypes.Value { return tftypes.NewValue(tt, nil) }
	cfg := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, map[string]tftypes.Value{
		"feature_id": tftypes.NewValue(tftypes.String, "ms.vss-web.additional-preview-themes-feature"),
		"scope_name": null(tftypes.String), "scope_value": null(tftypes.String), "state": null(tftypes.String),
		"overridden": null(tftypes.Bool), "reason": null(tftypes.String),
	})}

	state := featuremanagementapi.ContributedFeatureEnabledValueValues.Disabled
	reason := "set by rule"
	mockFC.EXPECT().GetFeatureState(ctx, gomock.Any()).DoAndReturn(
		func(_ context.Context, args featuremanagementapi.GetFeatureStateArgs) (*featuremanagementapi.ContributedFeatureState, error) {
			assert.Equal(t, "host", *args.UserScope)
			return &featuremanagementapi.ContributedFeatureState{State: &state, Reason: &reason}, nil
		},
	)

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got featureFlagDataModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "disabled", got.State.ValueString())
	assert.Equal(t, "set by rule", got.Reason.ValueString())
	assert.True(t, got.ScopeName.IsNull())
}

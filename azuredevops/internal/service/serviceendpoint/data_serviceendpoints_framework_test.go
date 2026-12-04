//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	serviceEndpointsTestIDA = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	serviceEndpointsTestIDB = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

// serviceEndpointsTestConfig builds a config object: strings, sets of strings
// and a bool, every other attribute null.
func serviceEndpointsTestConfig(t *testing.T, ds datasource.DataSource, strs map[string]string, sets map[string][]string, includeFailed *bool) tfsdk.Config {
	t.Helper()
	sResp, typ := dataSourceSchemaAndType(t, ds)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range strs {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	for k, items := range sets {
		elems := make([]tftypes.Value, 0, len(items))
		for _, i := range items {
			elems = append(elems, tftypes.NewValue(tftypes.String, i))
		}
		vals[k] = tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elems)
	}
	if includeFailed != nil {
		vals["include_failed"] = tftypes.NewValue(tftypes.Bool, *includeFailed)
	}
	return tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
}

func serviceEndpointsTestRead(t *testing.T, ds datasource.DataSource, cfg tfsdk.Config) *datasource.ReadResponse {
	t.Helper()
	sResp, typ := dataSourceSchemaAndType(t, ds)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func serviceEndpointsTestDS(agg *client.AggregatedClient) datasource.DataSource {
	return &ServiceEndpointsDataSource{client: agg}
}

func serviceEndpointsTestEndpoints() *[]serviceendpoint.ServiceEndpoint {
	return &[]serviceendpoint.ServiceEndpoint{
		{
			Id: &serviceEndpointsTestIDB, Name: converter.String("zeta"), Type: converter.String("generic"),
			Url: converter.String("https://zeta.example.com"), Owner: converter.String("library"),
			IsReady: converter.Bool(true), IsShared: converter.Bool(false), Description: converter.String("zeta desc"),
		},
		{
			// Sparse: the API omits what is unset.
			Id: &serviceEndpointsTestIDA, Name: converter.String("alpha"), Type: converter.String("azurerm"),
		},
	}
}

func TestServiceEndpointsDataSource_Schema(t *testing.T) {
	ds := NewServiceEndpointsDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	attrs := sResp.Schema.Attributes

	assert.True(t, attrs["project_id"].IsRequired())
	for _, n := range []string{"type", "owner", "auth_schemes", "endpoint_ids", "include_failed", "action_filter"} {
		a, ok := attrs[n]
		require.True(t, ok, n)
		assert.True(t, a.IsOptional(), n)
		assert.False(t, a.IsComputed(), n)
	}
	assert.True(t, attrs["endpoints"].IsComputed())
	assert.False(t, attrs["endpoints"].IsOptional())

	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_serviceendpoints", meta.TypeName)
}

func TestServiceEndpointsDataSource_ValidatorsRejectBadInput(t *testing.T) {
	ds := NewServiceEndpointsDataSource()
	sResp, _ := dataSourceSchemaAndType(t, ds)
	ctx := context.Background()

	runString := func(attr, value string) bool {
		a, ok := sResp.Schema.Attributes[attr].(interface{ StringValidators() []validator.String })
		require.True(t, ok, attr)
		failed := false
		for _, v := range a.StringValidators() {
			var r validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, &r)
			failed = failed || r.Diagnostics.HasError()
		}
		return failed
	}
	for _, ok := range []string{"none", "manage", "use", "view"} {
		assert.False(t, runString("action_filter", ok), ok)
	}
	assert.True(t, runString("action_filter", "admin"))
	assert.True(t, runString("action_filter", ""))
	assert.True(t, runString("type", ""))
	assert.True(t, runString("owner", ""))
	assert.True(t, runString("project_id", ""))

	runSet := func(attr string, values ...string) bool {
		a, ok := sResp.Schema.Attributes[attr].(interface{ SetValidators() []validator.Set })
		require.True(t, ok, attr)
		elems := make([]types.String, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.StringValue(v))
		}
		set, diags := types.SetValueFrom(ctx, types.StringType, elems)
		require.False(t, diags.HasError())
		failed := false
		for _, v := range a.SetValidators() {
			var r validator.SetResponse
			v.ValidateSet(ctx, validator.SetRequest{Path: path.Root(attr), ConfigValue: set}, &r)
			failed = failed || r.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, runSet("endpoint_ids", serviceEndpointsTestIDA.String(), serviceEndpointsTestIDB.String()))
	assert.True(t, runSet("endpoint_ids", "not-a-uuid"))
	assert.False(t, runSet("auth_schemes", "UsernamePassword", "Token"))
	assert.True(t, runSet("auth_schemes", ""))
}

func TestServiceEndpointsDataSource_TypeAndOwnerConflict(t *testing.T) {
	ds := NewServiceEndpointsDataSource()
	withValidators, ok := ds.(datasource.DataSourceWithConfigValidators)
	require.True(t, ok)

	validate := func(strs map[string]string) bool {
		cfg := serviceEndpointsTestConfig(t, ds, strs, nil, nil)
		failed := false
		for _, v := range withValidators.ConfigValidators(context.Background()) {
			var r datasource.ValidateConfigResponse
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: cfg}, &r)
			failed = failed || r.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, validate(map[string]string{"project_id": "p", "type": "generic"}))
	assert.False(t, validate(map[string]string{"project_id": "p", "owner": "library"}))
	assert.True(t, validate(map[string]string{"project_id": "p", "type": "generic", "owner": "library"}),
		"the service refuses a request that sets both")
}

func TestServiceEndpointsDataSource_ReadNoFilters(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpoints(gomock.Any(), serviceendpoint.GetServiceEndpointsArgs{
		Project: converter.String("p"),
	}).Return(serviceEndpointsTestEndpoints(), nil)

	ds := serviceEndpointsTestDS(agg)
	resp := serviceEndpointsTestRead(t, ds, serviceEndpointsTestConfig(t, ds, map[string]string{"project_id": "p"}, nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got []serviceEndpointsItemModel
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("endpoints"), &got).HasError())
	require.Len(t, got, 2)

	// Sorted by name so a plan does not churn when the service reorders.
	assert.Equal(t, "alpha", got[0].Name.ValueString())
	assert.Equal(t, serviceEndpointsTestIDA.String(), got[0].ID.ValueString())
	assert.Equal(t, "azurerm", got[0].Type.ValueString())
	assert.True(t, got[0].IsReady.IsNull(), "unset booleans stay null, not false")
	assert.True(t, got[0].IsShared.IsNull())
	assert.True(t, got[0].URL.IsNull())

	assert.Equal(t, "zeta", got[1].Name.ValueString())
	assert.Equal(t, serviceEndpointsTestIDB.String(), got[1].ID.ValueString())
	assert.Equal(t, "generic", got[1].Type.ValueString())
	assert.Equal(t, "https://zeta.example.com", got[1].URL.ValueString())
	assert.Equal(t, "library", got[1].Owner.ValueString())
	assert.True(t, got[1].IsReady.ValueBool())
	assert.False(t, got[1].IsShared.ValueBool())
	assert.False(t, got[1].IsShared.IsNull())
	assert.Equal(t, "zeta desc", got[1].Description.ValueString())
}

func TestServiceEndpointsDataSource_ReadPassesEveryFilter(t *testing.T) {
	failed := true
	filter := serviceendpoint.ServiceEndpointActionFilterValues.Use
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpoints(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.GetServiceEndpointsArgs) (*[]serviceendpoint.ServiceEndpoint, error) {
			require.NotNil(t, args.Project)
			assert.Equal(t, "p", *args.Project)
			require.NotNil(t, args.Type)
			assert.Equal(t, "generic", *args.Type)
			assert.Nil(t, args.Owner)
			require.NotNil(t, args.AuthSchemes)
			assert.Equal(t, []string{"Token", "UsernamePassword"}, *args.AuthSchemes, "sorted, so the request is stable")
			require.NotNil(t, args.EndpointIds)
			assert.Equal(t, []uuid.UUID{serviceEndpointsTestIDA, serviceEndpointsTestIDB}, *args.EndpointIds)
			require.NotNil(t, args.IncludeFailed)
			assert.True(t, *args.IncludeFailed)
			require.NotNil(t, args.ActionFilter)
			assert.Equal(t, filter, *args.ActionFilter)
			return &[]serviceendpoint.ServiceEndpoint{}, nil
		},
	)

	ds := serviceEndpointsTestDS(agg)
	cfg := serviceEndpointsTestConfig(t, ds,
		map[string]string{"project_id": "p", "type": "generic", "action_filter": "use"},
		map[string][]string{
			"auth_schemes": {"UsernamePassword", "Token"},
			"endpoint_ids": {serviceEndpointsTestIDB.String(), serviceEndpointsTestIDA.String()},
		}, &failed)
	resp := serviceEndpointsTestRead(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got []serviceEndpointsItemModel
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("endpoints"), &got).HasError())
	assert.Empty(t, got, "no match is an empty list, not an error")
	var raw types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("endpoints"), &raw).HasError())
	assert.False(t, raw.IsNull(), "an empty result is a known empty list")
}

func TestServiceEndpointsDataSource_ReadNilResponseIsEmpty(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpoints(gomock.Any(), gomock.Any()).Return(nil, nil)
	ds := serviceEndpointsTestDS(agg)
	resp := serviceEndpointsTestRead(t, ds, serviceEndpointsTestConfig(t, ds, map[string]string{"project_id": "p"}, nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestServiceEndpointsDataSource_ReadSkipsEntriesWithoutID(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpoints(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{
		{Name: converter.String("no-id")},
		{Id: &serviceEndpointsTestIDA, Name: converter.String("ok")},
	}, nil)
	ds := serviceEndpointsTestDS(agg)
	resp := serviceEndpointsTestRead(t, ds, serviceEndpointsTestConfig(t, ds, map[string]string{"project_id": "p"}, nil, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got []serviceEndpointsItemModel
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("endpoints"), &got).HasError())
	require.Len(t, got, 1)
	assert.Equal(t, "ok", got[0].Name.ValueString())
}

func TestServiceEndpointsDataSource_ReadErrors(t *testing.T) {
	t.Run("api error", func(t *testing.T) {
		se, _, agg := newImportMocks(t)
		se.EXPECT().GetServiceEndpoints(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
		ds := serviceEndpointsTestDS(agg)
		resp := serviceEndpointsTestRead(t, ds, serviceEndpointsTestConfig(t, ds, map[string]string{"project_id": "p"}, nil, nil))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
	})
	t.Run("invalid endpoint id", func(t *testing.T) {
		_, _, agg := newImportMocks(t)
		ds := serviceEndpointsTestDS(agg)
		cfg := serviceEndpointsTestConfig(t, ds, map[string]string{"project_id": "p"}, map[string][]string{"endpoint_ids": {"nope"}}, nil)
		resp := serviceEndpointsTestRead(t, ds, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "nope")
	})
	t.Run("no client", func(t *testing.T) {
		ds := NewServiceEndpointsDataSource()
		resp := serviceEndpointsTestRead(t, ds, serviceEndpointsTestConfig(t, ds, map[string]string{"project_id": "p"}, nil, nil))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

//go:build all || data_resource_areas

package location

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	sdklocation "github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// resourceAreasTestRead configures the data source with a factory returning the
// given location client, reads it with the input model and decodes the state.
func resourceAreasTestRead(t *testing.T, factory client.LocationHostClientFactory, input resourceAreasDataModel, output *resourceAreasDataModel) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewResourceAreasDataSource()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	raw := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, raw.Set(ctx, &input).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: raw.Raw}

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{LocationHostClient: factory},
	}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError())

	resp := datasource.ReadResponse{
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
	}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, &resp)
	if !resp.Diagnostics.HasError() && output != nil {
		require.False(t, resp.State.Get(ctx, output).HasError())
	}
	return resp
}

func resourceAreasFixedFactory(c sdklocation.Client, wantHost string, t *testing.T) client.LocationHostClientFactory {
	return func(_ context.Context, host string) (sdklocation.Client, error) {
		assert.Equal(t, wantHost, host)
		return c, nil
	}
}

func TestResourceAreasDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewResourceAreasDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_resource_areas", resp.TypeName)
}

func TestResourceAreasDataSource_Configure(t *testing.T) {
	ds := NewResourceAreasDataSource().(datasource.DataSourceWithConfigure)
	var nilResp datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError())
	var wrongResp datasource.ConfigureResponse
	ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "nope"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError())
}

func TestResourceAreasDataSource_ReadDefaultHost(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockLocationClient(ctrl)

	zID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	aID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	mock.EXPECT().
		GetResourceAreas(gomock.Any(), sdklocation.GetResourceAreasArgs{}).
		Return(&[]sdklocation.ResourceAreaInfo{
			{Id: &zID, Name: converter.String("Zeta"), LocationUrl: converter.String("https://zeta.example/org")},
			{Id: &aID, Name: converter.String("Alpha"), LocationUrl: converter.String("https://alpha.example/org")},
			{Name: converter.String("NoId")},
		}, nil).Times(1)

	var out resourceAreasDataModel
	resp := resourceAreasTestRead(t, resourceAreasFixedFactory(mock, client.LocationOrgHost, t), resourceAreasDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "resource-areas/dev", out.ID.ValueString())
	require.Len(t, out.Areas, 3)
	assert.Equal(t, "Alpha", out.Areas[0].Name.ValueString())
	assert.Equal(t, aID.String(), out.Areas[0].ID.ValueString())
	assert.Equal(t, "https://alpha.example/org", out.Areas[0].LocationURL.ValueString())
	assert.Equal(t, "NoId", out.Areas[1].Name.ValueString())
	assert.True(t, out.Areas[1].ID.IsNull())
	assert.True(t, out.Areas[1].LocationURL.IsNull())
	assert.Equal(t, "Zeta", out.Areas[2].Name.ValueString())
	assert.Equal(t, zID.String(), out.Areas[2].ID.ValueString())
}

func TestResourceAreasDataSource_ReadChosenHostAndFilters(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockLocationClient(ctrl)

	mock.EXPECT().
		GetResourceAreas(gomock.Any(), sdklocation.GetResourceAreasArgs{
			EnterpriseName:   converter.String("fabrikam"),
			OrganizationName: converter.String("contoso"),
		}).
		Return(&[]sdklocation.ResourceAreaInfo{}, nil).Times(1)

	var out resourceAreasDataModel
	resp := resourceAreasTestRead(t, resourceAreasFixedFactory(mock, "vssps", t), resourceAreasDataModel{
		Host:             types.StringValue("vssps"),
		EnterpriseName:   types.StringValue("fabrikam"),
		OrganizationName: types.StringValue("contoso"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "resource-areas/vssps/organization_name=contoso/enterprise_name=fabrikam", out.ID.ValueString())
	assert.Empty(t, out.Areas)
	assert.NotNil(t, out.Areas)
}

func TestResourceAreasDataSource_ReadByHostID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockLocationClient(ctrl)

	hostID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	mock.EXPECT().
		GetResourceAreasByHost(gomock.Any(), sdklocation.GetResourceAreasByHostArgs{HostId: &hostID}).
		Return(&[]sdklocation.ResourceAreaInfo{{Name: converter.String("Only")}}, nil).Times(1)

	var out resourceAreasDataModel
	resp := resourceAreasTestRead(t, resourceAreasFixedFactory(mock, client.LocationOrgHost, t), resourceAreasDataModel{
		HostID: types.StringValue(hostID.String()),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.Len(t, out.Areas, 1)
	assert.Equal(t, "resource-areas/dev/host_id="+hostID.String(), out.ID.ValueString())
}

func TestResourceAreasDataSource_ReadErrors(t *testing.T) {
	t.Run("service error is a diagnostic", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := azdosdkmocks.NewMockLocationClient(ctrl)
		mock.EXPECT().GetResourceAreas(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400367: host type mismatch")).Times(1)

		resp := resourceAreasTestRead(t, resourceAreasFixedFactory(mock, client.LocationOrgHost, t), resourceAreasDataModel{
			OrganizationName: types.StringValue("contoso"),
		}, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "host type mismatch")
	})

	t.Run("host id error is a diagnostic", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mock := azdosdkmocks.NewMockLocationClient(ctrl)
		mock.EXPECT().GetResourceAreasByHost(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)

		resp := resourceAreasTestRead(t, resourceAreasFixedFactory(mock, client.LocationOrgHost, t), resourceAreasDataModel{
			HostID: types.StringValue("33333333-3333-3333-3333-333333333333"),
		}, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})

	t.Run("host factory error is a diagnostic", func(t *testing.T) {
		factory := func(context.Context, string) (sdklocation.Client, error) {
			return nil, errors.New("cannot derive host")
		}
		resp := resourceAreasTestRead(t, factory, resourceAreasDataModel{Host: types.StringValue("vssps")}, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "cannot derive host")
	})

	t.Run("an unconfigured client is a diagnostic", func(t *testing.T) {
		ds := NewResourceAreasDataSource()
		var schemaResp datasource.SchemaResponse
		ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}}
		ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: resp.State.Raw}}, &resp)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestResourceAreasDataSource_SchemaValidators(t *testing.T) {
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	NewResourceAreasDataSource().Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	validate := func(t *testing.T, attr string, input resourceAreasDataModel, value types.String) bool {
		t.Helper()
		raw := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
		require.False(t, raw.Set(ctx, &input).HasError())
		config := tfsdk.Config{Schema: schemaResp.Schema, Raw: raw.Raw}
		stringAttr, ok := schemaResp.Schema.Attributes[attr].(dsschema.StringAttribute)
		require.True(t, ok)
		var diags diag.Diagnostics
		for _, v := range stringAttr.Validators {
			resp := validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{
				Path:           path.Root(attr),
				PathExpression: path.MatchRoot(attr),
				Config:         config,
				ConfigValue:    value,
			}, &resp)
			diags.Append(resp.Diagnostics...)
		}
		return diags.HasError()
	}

	t.Run("host accepts every service host", func(t *testing.T) {
		for _, h := range client.LocationServiceHosts {
			assert.False(t, validate(t, "host", resourceAreasDataModel{Host: types.StringValue(h)}, types.StringValue(h)), h)
		}
	})
	t.Run("host rejects an unknown host", func(t *testing.T) {
		assert.True(t, validate(t, "host", resourceAreasDataModel{Host: types.StringValue("bogus")}, types.StringValue("bogus")))
	})
	t.Run("filters reject an empty string", func(t *testing.T) {
		assert.True(t, validate(t, "organization_name", resourceAreasDataModel{OrganizationName: types.StringValue("")}, types.StringValue("")))
		assert.True(t, validate(t, "enterprise_name", resourceAreasDataModel{EnterpriseName: types.StringValue("")}, types.StringValue("")))
	})
	t.Run("host_id conflicts with the name filters", func(t *testing.T) {
		id := types.StringValue("33333333-3333-3333-3333-333333333333")
		assert.False(t, validate(t, "host_id", resourceAreasDataModel{HostID: id}, id))
		both := resourceAreasDataModel{HostID: id, OrganizationName: types.StringValue("contoso")}
		assert.True(t, validate(t, "host_id", both, id))
		assert.True(t, validate(t, "organization_name", both, types.StringValue("contoso")))
	})
	t.Run("host_id rejects a non-UUID", func(t *testing.T) {
		assert.True(t, validate(t, "host_id", resourceAreasDataModel{HostID: types.StringValue("contoso")}, types.StringValue("contoso")))
	})
}

func TestResourceAreasUUIDValidator(t *testing.T) {
	cases := []struct {
		name    string
		value   types.String
		wantErr bool
	}{
		{"valid", types.StringValue("33333333-3333-3333-3333-333333333333"), false},
		{"null", types.StringNull(), false},
		{"unknown", types.StringUnknown(), false},
		{"not a uuid", types.StringValue("contoso"), true},
		{"empty uuid", types.StringValue("00000000-0000-0000-0000-000000000000"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var resp validator.StringResponse
			resourceAreasUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: tc.value}, &resp)
			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError())
		})
	}
}

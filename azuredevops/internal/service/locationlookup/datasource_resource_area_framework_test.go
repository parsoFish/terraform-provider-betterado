//go:build all || locationlookup

package locationlookup

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	sdklocation "github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/stretchr/testify/require"
)

var (
	resourceAreaLookupTestArea = uuid.MustParse("fb13a388-40dd-4a04-b530-013a739c72ef")
	resourceAreaLookupTestHost = uuid.MustParse("0d55247a-1c47-4462-9b1f-5e2125590ee6")
)

func resourceAreaLookupConfig(areaID, hostID string) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{"area_id": tftypes.NewValue(tftypes.String, areaID)}
	if hostID != "" {
		cfg["host_id"] = tftypes.NewValue(tftypes.String, hostID)
	}
	return cfg
}

func resourceAreaLookupFound() *sdklocation.ResourceAreaInfo {
	id, name, loc := resourceAreaLookupTestArea, "policy", "https://dev.azure.com/contoso/"
	return &sdklocation.ResourceAreaInfo{Id: &id, Name: &name, LocationUrl: &loc}
}

func resourceAreaLookupState(t *testing.T, resp *datasource.ReadResponse) resourceAreaLookupModel {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model resourceAreaLookupModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model
}

func TestResourceAreaDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewResourceAreaDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	require.Equal(t, "betterado_resource_area", resp.TypeName)
}

func TestResourceAreaDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewResourceAreaDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attrs := resp.Schema.Attributes
	require.True(t, attrs["area_id"].IsRequired())
	require.True(t, attrs["host_id"].IsOptional())
	for _, name := range []string{"id", "name", "location_url"} {
		require.True(t, attrs[name].IsComputed(), name)
	}
}

func TestResourceAreaDataSource_ReadByID(t *testing.T) {
	fake := &locationLookupFakeClient{area: resourceAreaLookupFound()}
	resp := locationLookupRead(t, NewResourceAreaDataSource(), fake, resourceAreaLookupConfig(resourceAreaLookupTestArea.String(), ""))
	model := resourceAreaLookupState(t, resp)

	require.NotNil(t, fake.areaArgs)
	require.Nil(t, fake.byHostArgs, "no host_id: the lookup by host must not be called")
	require.Equal(t, resourceAreaLookupTestArea, *fake.areaArgs.AreaId)
	require.Equal(t, resourceAreaLookupTestArea.String(), model.ID.ValueString())
	require.Equal(t, resourceAreaLookupTestArea.String(), model.AreaID.ValueString())
	require.Equal(t, "policy", model.Name.ValueString())
	require.Equal(t, "https://dev.azure.com/contoso/", model.LocationURL.ValueString())
	require.True(t, model.HostID.IsNull())
}

func TestResourceAreaDataSource_ReadByHost(t *testing.T) {
	fake := &locationLookupFakeClient{area: resourceAreaLookupFound()}
	resp := locationLookupRead(t, NewResourceAreaDataSource(), fake,
		resourceAreaLookupConfig(resourceAreaLookupTestArea.String(), resourceAreaLookupTestHost.String()))
	model := resourceAreaLookupState(t, resp)

	require.Nil(t, fake.areaArgs, "host_id set: the plain lookup must not be called")
	require.NotNil(t, fake.byHostArgs)
	require.Equal(t, resourceAreaLookupTestArea, *fake.byHostArgs.AreaId)
	require.Equal(t, resourceAreaLookupTestHost, *fake.byHostArgs.HostId)
	require.Equal(t, resourceAreaLookupTestHost.String(), model.HostID.ValueString())
	require.Equal(t, "policy", model.Name.ValueString())
}

func TestResourceAreaDataSource_ReadUnknownAreaIsAnError(t *testing.T) {
	// The service answers 200 with a JSON null, which the SDK decodes to an empty struct.
	for name, area := range map[string]*sdklocation.ResourceAreaInfo{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			fake := &locationLookupFakeClient{area: area}
			resp := locationLookupRead(t, NewResourceAreaDataSource(), fake, resourceAreaLookupConfig(resourceAreaLookupTestArea.String(), ""))
			require.Contains(t, locationLookupErrText(t, resp), "Resource area not found")
		})
	}
}

func TestResourceAreaDataSource_ReadSurfacesAPIError(t *testing.T) {
	fake := &locationLookupFakeClient{areaErr: errLocationLookupBoom}
	resp := locationLookupRead(t, NewResourceAreaDataSource(), fake, resourceAreaLookupConfig(resourceAreaLookupTestArea.String(), ""))
	require.Contains(t, locationLookupErrText(t, resp), "boom")
}

func TestResourceAreaDataSource_ReadRejectsMalformedIDs(t *testing.T) {
	fake := &locationLookupFakeClient{area: resourceAreaLookupFound()}
	resp := locationLookupRead(t, NewResourceAreaDataSource(), fake, resourceAreaLookupConfig("not-a-uuid", ""))
	require.Contains(t, locationLookupErrText(t, resp), "Invalid area_id")
	require.Nil(t, fake.areaArgs)

	resp = locationLookupRead(t, NewResourceAreaDataSource(), fake, resourceAreaLookupConfig(resourceAreaLookupTestArea.String(), "nope"))
	require.Contains(t, locationLookupErrText(t, resp), "Invalid host_id")
	require.Nil(t, fake.byHostArgs)
}

func TestResourceAreaDataSource_ReadWithoutClient(t *testing.T) {
	ds := NewResourceAreaDataSource()
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	resp := &datasource.ReadResponse{}
	ds.Read(context.Background(), datasource.ReadRequest{}, resp)
	require.Contains(t, locationLookupErrText(t, resp), "Client not configured")
}

func TestLocationLookupUUIDValidator(t *testing.T) {
	cases := map[string]bool{
		resourceAreaLookupTestArea.String(): true,
		"not-a-uuid":                        false,
		"":                                  false,
		uuid.Nil.String():                   false,
	}
	for value, ok := range cases {
		var resp validator.StringResponse
		locationLookupUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		require.Equal(t, ok, !resp.Diagnostics.HasError(), "value %q", value)
	}

	for _, skipped := range []types.String{types.StringNull(), types.StringUnknown()} {
		var resp validator.StringResponse
		locationLookupUUIDValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: skipped}, &resp)
		require.False(t, resp.Diagnostics.HasError())
	}
}

func TestLocationLookupConfigureClient_WrongType(t *testing.T) {
	agg, diags := locationLookupConfigureClient("nope")
	require.Nil(t, agg)
	require.True(t, diags.HasError())

	agg, diags = locationLookupConfigureClient(nil)
	require.Nil(t, agg)
	require.False(t, diags.HasError())
}

//go:build all || locationlookup

package locationlookup

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	sdklocation "github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// locationLookupFakeClient is a location.Client for the unit tests. It embeds
// the interface so only the calls the data sources make need an answer; any
// other call panics on the nil embedded client.
type locationLookupFakeClient struct {
	sdklocation.Client

	area        *sdklocation.ResourceAreaInfo
	areaErr     error
	areaArgs    *sdklocation.GetResourceAreaArgs
	byHostArgs  *sdklocation.GetResourceAreaByHostArgs
	definitions *[]sdklocation.ServiceDefinition
	listErr     error
	listArgs    *sdklocation.GetServiceDefinitionsArgs
}

func (f *locationLookupFakeClient) GetResourceArea(_ context.Context, args sdklocation.GetResourceAreaArgs) (*sdklocation.ResourceAreaInfo, error) {
	f.areaArgs = &args
	return f.area, f.areaErr
}

func (f *locationLookupFakeClient) GetResourceAreaByHost(_ context.Context, args sdklocation.GetResourceAreaByHostArgs) (*sdklocation.ResourceAreaInfo, error) {
	f.byHostArgs = &args
	return f.area, f.areaErr
}

func (f *locationLookupFakeClient) GetServiceDefinitions(_ context.Context, args sdklocation.GetServiceDefinitionsArgs) (*[]sdklocation.ServiceDefinition, error) {
	f.listArgs = &args
	return f.definitions, f.listErr
}

// locationLookupRead configures the data source with the fake, builds a config
// from the given attribute values (every other attribute null) and runs Read.
func locationLookupRead(t *testing.T, ds datasource.DataSource, fake *locationLookupFakeClient, config map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	if configurable, ok := ds.(datasource.DataSourceWithConfigure); ok {
		var cfg datasource.ConfigureResponse
		configurable.Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{LocationClient: fake}}, &cfg)
		require.False(t, cfg.Diagnostics.HasError(), "%v", cfg.Diagnostics)
	}

	var sch datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	objType, ok := sch.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		if v, set := config[name]; set {
			values[name] = v
		} else {
			values[name] = tftypes.NewValue(typ, nil)
		}
	}
	raw := tftypes.NewValue(objType, values)

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: raw}}, resp)
	return resp
}

func locationLookupErrText(t *testing.T, resp *datasource.ReadResponse) string {
	t.Helper()
	require.True(t, resp.Diagnostics.HasError(), "expected an error diagnostic")
	text := ""
	for _, d := range resp.Diagnostics.Errors() {
		text += d.Summary() + ": " + d.Detail() + "\n"
	}
	return text
}

var errLocationLookupBoom = errors.New("boom")

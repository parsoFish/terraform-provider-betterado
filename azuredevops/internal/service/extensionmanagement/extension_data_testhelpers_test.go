//go:build all || extensionmanagement

package extensionmanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// extmgmtTestAggregated wraps a mock extension data client in the aggregated client.
func extmgmtTestAggregated(ctrl *gomock.Controller) (*client.AggregatedClient, *azdosdkmocks.MockExtensionmgmtdataClient) {
	mock := azdosdkmocks.NewMockExtensionmgmtdataClient(ctrl)
	return &client.AggregatedClient{ExtensionMgmtDataClient: mock}, mock
}

func extmgmtTestStatusErr(status int) error {
	return azuredevops.WrappedError{StatusCode: &status}
}

func extmgmtTestStr(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func extmgmtTestNull(t tftypes.Type) tftypes.Value { return tftypes.NewValue(t, nil) }

// extmgmtTestObjectValue fills every attribute of obj that vals does not name with null.
func extmgmtTestObjectValue(obj tftypes.Object, vals map[string]tftypes.Value) tftypes.Value {
	all := map[string]tftypes.Value{}
	for name, typ := range obj.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range vals {
		all[name] = v
	}
	return tftypes.NewValue(obj, all)
}

type extmgmtTestResource struct {
	r      resource.Resource
	schema resource.SchemaResponse
	obj    tftypes.Object
}

func extmgmtTestNewResource(t *testing.T, agg *client.AggregatedClient) extmgmtTestResource {
	t.Helper()
	r := NewExtensionDataDocumentResource()
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())
	var cr resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)
	obj, ok := sr.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	return extmgmtTestResource{r: r, schema: sr, obj: obj}
}

func (e extmgmtTestResource) value(vals map[string]tftypes.Value) tftypes.Value {
	return extmgmtTestObjectValue(e.obj, vals)
}

func (e extmgmtTestResource) state(vals map[string]tftypes.Value) tfsdk.State {
	return tfsdk.State{Schema: e.schema.Schema, Raw: e.value(vals)}
}

func (e extmgmtTestResource) emptyState() tfsdk.State {
	return tfsdk.State{Schema: e.schema.Schema, Raw: tftypes.NewValue(e.obj, nil)}
}

func (e extmgmtTestResource) plan(vals map[string]tftypes.Value) tfsdk.Plan {
	return tfsdk.Plan{Schema: e.schema.Schema, Raw: e.value(vals)}
}

// extmgmtTestReadDataSource drives a data source's Read against its real schema.
func extmgmtTestReadDataSource(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var sr datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	require.False(t, sr.Schema.ValidateImplementation(ctx).HasError())
	var cr datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: agg}, &cr)
	require.False(t, cr.Diagnostics.HasError(), "%v", cr.Diagnostics)
	obj, ok := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sr.Schema, Raw: extmgmtTestObjectValue(obj, cfg)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(obj, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

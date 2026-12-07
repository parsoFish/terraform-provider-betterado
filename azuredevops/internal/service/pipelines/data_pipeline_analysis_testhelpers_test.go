//go:build all || pipelines

package pipelines

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// pipelineAnalysisConfigure returns the data source configured with the aggregated client.
func pipelineAnalysisConfigure(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient) datasource.DataSource {
	t.Helper()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return ds
}

// pipelineAnalysisRead drives ds.Read with the given configured attributes (every other attribute null),
// through the real schema, so config decoding and state encoding are exercised.
func pipelineAnalysisRead(t *testing.T, ds datasource.DataSource, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		values[name] = v
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// pipelineAnalysisSchema returns the schema of the data source.
func pipelineAnalysisSchema(t *testing.T, ds datasource.DataSource) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func pipelineAnalysisString(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
func pipelineAnalysisNumber(v int64) tftypes.Value  { return tftypes.NewValue(tftypes.Number, v) }
func pipelineAnalysisStringPtr(s string) *string    { return &s }
func pipelineAnalysisBoolPtr(b bool) *bool          { return &b }

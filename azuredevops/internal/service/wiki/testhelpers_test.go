//go:build all || wiki

package wiki

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// nullObject returns a tftypes object value with every attribute null except
// those in overrides.
func nullObject(t *testing.T, typ tftypes.Type, overrides map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok, "schema type must be an object")
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range overrides {
		vals[k] = v
	}
	return tftypes.NewValue(typ, vals)
}

// readDataSource runs Read on a data source with the given string config
// values and returns the response.
func readDataSource(t *testing.T, ds datasource.DataSource, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)

	typ := sResp.Schema.Type().TerraformType(ctx)
	overrides := map[string]tftypes.Value{}
	for k, v := range cfg {
		overrides[k] = tftypes.NewValue(tftypes.String, v)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: nullObject(t, typ, overrides)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// resourceSchema returns the schema of a resource.
func resourceSchema(t *testing.T, r resource.Resource) (resource.SchemaResponse, tftypes.Type) {
	t.Helper()
	ctx := context.Background()
	sResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	return sResp, sResp.Schema.Type().TerraformType(ctx)
}

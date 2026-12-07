//go:build all || build

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// buildListDSTestRead runs Read on a data source whose config is null everywhere except the
// given attributes (string-typed ones are passed as plain Go values by the callers through
// the overrides map, built with buildListDSTestOverrides) and returns the response.
func buildListDSTestRead(t *testing.T, ds datasource.DataSource, overrides map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)

	typ := sResp.Schema.Type().TerraformType(ctx)
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok, "schema type must be an object")
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range overrides {
		vals[k] = v
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// buildListDSTestString is a string config value.
func buildListDSTestString(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

// buildListDSTestInt is a number config value.
func buildListDSTestInt(v int64) tftypes.Value { return tftypes.NewValue(tftypes.Number, v) }

// buildListDSTestSet is a set config value of the given element type.
func buildListDSTestSet(elem tftypes.Type, vals ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.Set{ElementType: elem}, vals)
}

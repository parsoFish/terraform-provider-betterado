//go:build all || test_09

package testplan

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// test09DataRead runs a data source's Read against a configuration built from model
// (a struct of the data source's state model) and decodes the resulting state into out.
func test09DataRead(t *testing.T, ds datasource.DataSource, model, out interface{}) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	schemaResp := datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	s := schemaResp.Schema

	empty := tftypes.NewValue(s.Type().TerraformType(ctx), nil)
	cfgState := tfsdk.State{Schema: s, Raw: empty}
	require.False(t, cfgState.Set(ctx, model).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: empty}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, out).HasError())
	}
	return resp
}

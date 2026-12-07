//go:build all || data_test_configurations || data_test_case_suites || data_test_cases || data_test_suites_recycle_bin

package testplan

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// testDataSourceSchema returns the schema of a data source.
func testDataSourceSchema(t *testing.T, ds datasource.DataSource) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() must not emit diagnostics: %v", resp.Diagnostics)
	return resp
}

// testDataSourceRead runs ds.Read with a config holding the given top-level
// attribute values (every other attribute null) and returns the response.
func testDataSourceRead(t *testing.T, ds datasource.DataSource, config map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sch := testDataSourceSchema(t, ds).Schema
	objType, ok := sch.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok, "schema type must be an object")

	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		if v, set := config[name]; set {
			values[name] = v
		} else {
			values[name] = tftypes.NewValue(typ, nil)
		}
	}
	raw := tftypes.NewValue(objType, values)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch, Raw: raw}}, resp)
	return resp
}

// testDataSourceString reads a top-level string attribute of the response state.
func testDataSourceString(t *testing.T, resp *datasource.ReadResponse, name string) string {
	t.Helper()
	var got string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &got).HasError())
	return got
}

// mustParseTime parses an RFC 3339 timestamp or fails the test.
func mustParseTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	require.NoError(t, err)
	return parsed
}

//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/require"
)

// notFoundErr is the error the SDK returns for an HTTP 404.
func notFoundErr() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func intPtr(i int) *int       { return &i }

// rawObject builds an object value of the given type: every attribute null
// unless named in vals.
func rawObject(t *testing.T, objType tftypes.Object, vals map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range vals {
		_, ok := objType.AttributeTypes[name]
		require.True(t, ok, "test sets unknown attribute %q", name)
		all[name] = v
	}
	return tftypes.NewValue(objType, all)
}

// runDataSourceRead drives ds.Read with the given config values (everything
// else null), so tests exercise the real schema, config decoding and state
// encoding.
func runDataSourceRead(t *testing.T, ds datasource.DataSource, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: rawObject(t, objType, cfg)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// resourceSchemaType returns the object type of a resource's schema.
func resourceSchemaType(t *testing.T, r resource.Resource) (resource.SchemaResponse, tftypes.Object) {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	objType, ok := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	return schemaResp, objType
}

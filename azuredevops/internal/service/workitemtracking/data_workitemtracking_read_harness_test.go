//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	witReadTestProject = "11111111-2222-3333-4444-555555555555"
	witReadTestQueryID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

// witReadNotFoundErr is the error the SDK returns for an HTTP 404.
func witReadNotFoundErr() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func witReadMock(t *testing.T) (*azdosdkmocks.MockWorkitemtrackingClient, *client.AggregatedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	return mock, &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}
}

func witReadConfigured(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient) datasource.DataSource {
	t.Helper()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return ds
}

func witReadStrCfg(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func witReadIntCfg(i int64) tftypes.Value { return tftypes.NewValue(tftypes.Number, i) }

func witReadSetCfg(elem tftypes.Type, vals ...tftypes.Value) tftypes.Value {
	return tftypes.NewValue(tftypes.Set{ElementType: elem}, vals)
}

// witReadRun drives ds.Read with the given config values (everything else
// null), so a test exercises the real schema, config decoding and state
// encoding.
func witReadRun(t *testing.T, ds datasource.DataSource, cfg map[string]tftypes.Value) (*datasource.ReadResponse, datasource.SchemaResponse) {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		_, known := objType.AttributeTypes[name]
		require.True(t, known, "test sets unknown attribute %q", name)
		all[name] = v
	}

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, all)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp, schemaResp
}

func witReadStrPtr(s string) *string { return &s }
func witReadBoolPtr(b bool) *bool    { return &b }
func witReadIntPtr(i int) *int       { return &i }

func setOfStrings(t *testing.T, vals ...string) types.Set {
	t.Helper()
	s, diags := types.SetValueFrom(context.Background(), types.StringType, vals)
	require.False(t, diags.HasError(), "%v", diags)
	return s
}

// witReadValidate runs the config validators and the attribute validators of
// every configured top-level attribute against the given config (everything
// else null), the way the framework does before a read.
func witReadValidate(t *testing.T, ds datasource.DataSource, cfg map[string]tftypes.Value) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		require.Contains(t, objType.AttributeTypes, name)
		all[name] = v
	}
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, all)}

	var diags diag.Diagnostics
	if cv, ok := ds.(datasource.DataSourceWithConfigValidators); ok {
		for _, v := range cv.ConfigValidators(ctx) {
			var resp datasource.ValidateConfigResponse
			v.ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: config}, &resp)
			diags.Append(resp.Diagnostics...)
		}
	}
	for name := range cfg {
		p := path.Root(name)
		switch a := schemaResp.Schema.Attributes[name].(type) {
		case dsschema.StringAttribute:
			var val types.String
			diags.Append(config.GetAttribute(ctx, p, &val)...)
			for _, v := range a.Validators {
				var resp validator.StringResponse
				v.ValidateString(ctx, validator.StringRequest{Path: p, Config: config, ConfigValue: val}, &resp)
				diags.Append(resp.Diagnostics...)
			}
		case dsschema.Int64Attribute:
			var val types.Int64
			diags.Append(config.GetAttribute(ctx, p, &val)...)
			for _, v := range a.Validators {
				var resp validator.Int64Response
				v.ValidateInt64(ctx, validator.Int64Request{Path: p, Config: config, ConfigValue: val}, &resp)
				diags.Append(resp.Diagnostics...)
			}
		case dsschema.BoolAttribute:
			var val types.Bool
			diags.Append(config.GetAttribute(ctx, p, &val)...)
			for _, v := range a.Validators {
				var resp validator.BoolResponse
				v.ValidateBool(ctx, validator.BoolRequest{Path: p, Config: config, ConfigValue: val}, &resp)
				diags.Append(resp.Diagnostics...)
			}
		case dsschema.SetAttribute:
			var val types.Set
			diags.Append(config.GetAttribute(ctx, p, &val)...)
			for _, v := range a.Validators {
				var resp validator.SetResponse
				v.ValidateSet(ctx, validator.SetRequest{Path: p, Config: config, ConfigValue: val}, &resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	}
	return diags
}

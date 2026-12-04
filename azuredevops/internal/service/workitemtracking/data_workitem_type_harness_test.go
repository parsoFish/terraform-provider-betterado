//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// witTypeDSNotFoundErr is the error the SDK returns for an HTTP 404.
func witTypeDSNotFoundErr() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func witTypeDSStrPtr(s string) *string { return &s }
func witTypeDSBoolPtr(b bool) *bool    { return &b }

// witTypeDSMock returns a mock work item tracking client and the aggregated
// client holding it.
func witTypeDSMock(t *testing.T) (*azdosdkmocks.MockWorkitemtrackingClient, *client.AggregatedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
	return mock, &client.AggregatedClient{WorkItemTrackingClient: mock}
}

// witTypeDSConfigured configures ds with agg.
func witTypeDSConfigured(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient) datasource.DataSource {
	t.Helper()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return ds
}

// witTypeDSRead drives ds.Read with the given string config values (every
// other attribute null), through the real schema.
func witTypeDSRead(t *testing.T, ds datasource.DataSource, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		_, known := objType.AttributeTypes[name]
		require.True(t, known, "test sets unknown attribute %q", name)
		all[name] = tftypes.NewValue(tftypes.String, v)
	}

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, all)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// witTypeDSSummaries lists the summaries of the error diagnostics.
func witTypeDSSummaries(resp *datasource.ReadResponse) []string {
	out := []string{}
	for _, d := range resp.Diagnostics.Errors() {
		out = append(out, d.Summary())
	}
	return out
}

// witTypeDSGet reads the attribute at p of the response state into a T.
func witTypeDSGet[T any](t *testing.T, resp *datasource.ReadResponse, p path.Path) T {
	t.Helper()
	var v T
	require.False(t, resp.State.GetAttribute(context.Background(), p, &v).HasError(), "reading %s", p)
	return v
}

// witTypeDSValidators returns the validators of a string attribute of ds.
func witTypeDSValidators(t *testing.T, ds datasource.DataSource, attrName string) []validator.String {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	a, ok := schemaResp.Schema.Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok, "%s is a string attribute", attrName)
	return a.Validators
}

//go:build all || feed

package feed

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
)

// feedListDSRead runs Read of a data source whose config holds the given model.
func feedListDSRead(t *testing.T, ds datasource.DataSource, cfg any) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	typ := sResp.Schema.Type().TerraformType(ctx)
	cfgState := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, cfgState.Set(ctx, cfg).HasError())
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: cfgState.Raw}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

// feedListDSNotFound is the error the SDK returns for a 404.
func feedListDSNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

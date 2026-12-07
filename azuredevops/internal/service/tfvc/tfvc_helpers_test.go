//go:build all || tfvc

package tfvc

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	tfvcTestProject = "Contoso Web"
	tfvcTestGUID    = "11111111-2222-3333-4444-555555555555"
)

func tfvcTestMock(t *testing.T) *azdosdkmocks.MockTfvcClient {
	t.Helper()
	return azdosdkmocks.NewMockTfvcClient(gomock.NewController(t))
}

func tfvcTestIdentity(name string) *webapi.IdentityRef {
	return &webapi.IdentityRef{Id: converter.String(tfvcTestGUID), DisplayName: converter.String(name), UniqueName: converter.String(name + "@contoso.test")}
}

func tfvcTestTime() *azuredevops.Time {
	return &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

// tfvcTestRead runs the Read of a data source against the mock with the given configuration model and
// returns the response and the state model it set.
func tfvcTestRead[M any](t *testing.T, ds datasource.DataSource, tfvcMock *azdosdkmocks.MockTfvcClient, cfg M) (*datasource.ReadResponse, M) {
	t.Helper()
	ctx := context.Background()

	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{TfvcClient: tfvcMock, Ctx: ctx},
	}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError(), "%v", cfgResp.Diagnostics)

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError())
	s := schemaResp.Schema

	empty := tftypes.NewValue(s.Type().TerraformType(ctx), nil)
	cfgState := tfsdk.State{Schema: s, Raw: empty}
	require.False(t, cfgState.Set(ctx, &cfg).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: empty}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: cfgState.Raw}}, resp)

	var got M
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

// tfvcTestResourceSchema returns the schema of a resource.
func tfvcTestResourceSchema(t *testing.T, r resource.Resource) tfsdk.State {
	t.Helper()
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
	return tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)}
}
